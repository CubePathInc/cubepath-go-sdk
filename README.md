# CubePath Go SDK

Official Go client library for the [CubePath](https://cubepath.com) cloud infrastructure API.

CubePath is a cloud infrastructure provider offering virtual private servers (VPS), bare metal servers, managed Kubernetes, managed databases, load balancers, CDN, S3 compatible object storage, video transcoding, DNS hosting, private networking, cloud alerts, and DDoS protection across multiple datacenter locations.

## Installation

```bash
go get github.com/CubePathInc/cubepath-go-sdk
```

Requires Go 1.22 or later.

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/CubePathInc/cubepath-go-sdk"
)

func main() {
    client, err := cubepath.NewClient("your-api-token")
    if err != nil {
        log.Fatal(err)
    }

    ctx := context.Background()

    // List all projects
    projects, err := client.Projects.List(ctx)
    if err != nil {
        log.Fatal(err)
    }
    for _, p := range projects {
        fmt.Printf("Project: %s (ID: %d)\n", p.Project.Name, p.Project.ID)
    }
}
```

## Authentication

All API requests require a Bearer token. You can generate one from the [CubePath dashboard](https://cubepath.com).

```go
client, err := cubepath.NewClient("your-api-token")
```

The token is sent as an `Authorization: Bearer <token>` header on every request.

## Configuration

The client can be customized using functional options:

```go
client, err := cubepath.NewClient("your-api-token",
    cubepath.WithBaseURL("https://api.custom.com"),
    cubepath.WithMaxRetries(5),
    cubepath.WithRetryWaitMin(2 * time.Second),
    cubepath.WithRetryWaitMax(60 * time.Second),
    cubepath.WithHTTPClient(customHTTPClient),
    cubepath.WithUserAgent("my-app/1.0"),
    cubepath.WithRateLimiter(customRateLimiter),
)
```

### Defaults

| Setting | Default |
|---------|---------|
| Base URL | `https://api.cubepath.com` |
| HTTP timeout | 30 seconds |
| Max retries | 3 |
| Retry wait (min) | 1 second |
| Retry wait (max) | 30 seconds |
| Rate limit | 10 requests/second |

Retries use exponential backoff with jitter and are triggered on 429 (rate limited) and 5xx (server error) responses. A 429 waits its `Retry-After` instead of the backoff, and is returned without a retry when that wait is over 30 seconds (a daily limit, say). A GraphQL error comes in an HTTP 200 and is retried as the status of its code (see [Error Handling](#error-handling)): `RATE_LIMITED` as a 429, waiting its `retryAfterMs`, and `INTERNAL_ERROR` and `METRICS_UNAVAILABLE` as a 5xx, after the backoff. Any other GraphQL error is returned on the first answer.

Every request, REST or GraphQL, carries `X-CubePath-Client: cubepath-go-sdk/<version>` next to the `User-Agent`, so CubePath can tell which clients call which routes. `WithUserAgent` does not change that header.

### GraphQL

Metrics are read through the public GraphQL API (`POST /graphql`, same token, same HTTP client, same retries): the CDN analytics (`CDN.GetMetrics`, `CDN.TopJa4`, `CDN.SecurityAnalytics`, `CDN.SecurityTimeline`), the DDoS traffic capture and statistics (`DDoSMitigation.QueryTrafficCapture`, `GetTrafficStats`), the Kubernetes cluster and node metrics, the managed database metrics (`ManagedDatabases.GetMetrics`), the Object Storage usage report (`ObjectStorage.GetUsage`) and the event delivery history (`ObjectStorage.ListEventDeliveries`), next to the VPS, baremetal, NAT gateway and bucket metrics that already used it. The methods keep their names, parameters and return values: the output is the one the REST routes gave. There is no fallback to REST.

What GraphQL does not return is left out of the answer. `CDN.GetMetrics` has no `domain` and, except for the summary, no `from` and `to`; the country name of `top-countries` is the country code (as before); `origin-servers` has `null` in the fields REST took from the zone settings; `CDN.TopJa4` and `CDN.SecurityAnalytics` have no `Domain` either (empty, where REST gave the domain of the zone). `SecurityAnalytics` cannot tell whether you hold `cdn_visitors:view` (`VisitorDataVisible` is true only for the visitor rankings, which need it). Its labels are the ones REST gave, resolved by the server (`displayLabel`): by `rule` the name of the rule of the zone or of the protection of the platform (`bf_js` is `Bot protection: browser signals`), the key when it has none (`allow_methods`, a deleted rule); by `reason` the readable name of `rep_firehol`, `bot_js_score`, `bot_ja4_mismatch` and `bot_no_score`; by `asn` the organization. It is one GraphQL request: the SDK reads no rule list for them. So a `RuleUUID` filter of `SecurityAnalytics` or `SecurityTimeline` that is not a rule of the zone gives no rows, where REST answered 404. As in REST, `Limit` above 100 and a `BucketSeconds` outside 60 to 86400 are a 400 (without a request; GraphQL itself takes a limit up to 200 and buckets from 10 seconds). `ListEventDeliveries` reads the bucket list to give the bucket name. `GetMetrics` takes the report names of the `CDNMetric*` constants (`requests`, `bandwidth`, `cache`, `status-codes`, `status-series`, `top-urls`, `top-countries`, `top-asn`, `top-user-agents`, `top-ips`, `top-referers`, `top-cached-urls`, `top-uncached-urls`, `top-ja4`, `blocked`, `pops`, `file-extensions`, `summary`, `latency`, `latency-timeseries`, `origin`, `origin-servers`, `origin-timeseries`, `waf`, `waf/events`); any other name is a 400. `ManagedDatabases.GetMetrics` takes the `TimeRange` presets `1h 3h 6h 12h 24h 3d 7d 30d` (another value is a 400 without a request; REST took any `<n>h` or `<n>d`) and the series names of the engine of the database (an unknown name is a 400 from the server); with the metrics store down it is a 503 (`METRICS_UNAVAILABLE`), where REST answered empty series; the result carries `Step`. `Kubernetes.GetMetrics` and `GetNodeMetrics` take the same eight presets, and with the metrics store down they are a 503 (`METRICS_UNAVAILABLE`) too, where REST answered 200 with empty series. `waf/events` takes `Limit` and `MinScore`, and its `client_ip` is null without `cdn_visitors:view`. Like the REST routes, a report that is the breakdown of a filter ignores that filter (`status-codes` and `status-series` the status filters, `top-countries` the country, `top-asn` the ASN, `top-cached-urls` and `top-uncached-urls` the cache status, `blocked` the status and cache status). `cache`, `top-cached-urls` and `top-uncached-urls` do not refuse a window longer than the cache analytics days of the zone (`CacheLimits.AnalyticsDays`, set by the CubePath team): REST answered it with a 400 (`cdn_cache_limit:analytics_days`), but GraphQL does not check it and the SDK does not read the zone to check it, so the whole window comes back. The origin reports give `null` latencies when no attempt was answered, `share_pct` with one decimal and `last_seen` without milliseconds. `latency` and `latency-timeseries` give the percentiles in ms with two decimals, `null` with no sample; `requests`, `bandwidth` and `status-series` have no `period_minutes`, and `summary` has `previous` and `delta` as `null` (the SDK does not ask for the period before), as the REST routes answered. The DDoS capture and statistics round the end of the window up to the next second in the query, and the capture keeps only the packets inside the exact window.

## Services

The client exposes the following services:

### Compute

#### VPS

```go
// Create a VPS
task, err := client.VPS.Create(ctx, projectID, &cubepath.CreateVPSRequest{
    Name:         "web-server",
    PlanName:     "gp.nano",
    TemplateName: "debian-12",
    LocationName: "us-mia-1",
    SSHKeyIDs:    []int{12},
})

// List all VPS instances (grouped by project)
projects, err := client.VPS.List(ctx)

// Get a specific VPS
vps, err := client.VPS.Get(ctx, 12345)

// Power operations (start_vps, stop_vps, restart_vps, reset_vps)
err = client.VPS.Power(ctx, 12345, "restart_vps")

// Resize
err = client.VPS.Resize(ctx, 12345, "gp.pro")

// Destroy
err = client.VPS.Destroy(ctx, 12345, true) // true = release floating IPs

// Plans per location (Status 2 = orderable, 1 = out of stock)
plans, err := client.VPS.Plans(ctx)

// Destruction protection and moving between projects
err = client.VPS.SetProtection(ctx, 12345, true)
err = client.VPS.MoveToProject(ctx, 12345, otherProjectID)

// SSH keys (installed on the next reinstall) and private network
err = client.VPS.AddSSHKeys(ctx, 12345, []int{12, 47})
err = client.VPS.RemoveSSHKey(ctx, 12345, 47)
err = client.VPS.AttachNetwork(ctx, 12345, networkID) // restart the VPS to apply
err = client.VPS.DetachNetwork(ctx, 12345)

// Console session; use the console from the CubePath panel (my.cubepath.com)
session, err := client.VPS.VNCURL(ctx, 12345)
```

#### Availability Groups

The VPS of a group are placed on different physical nodes.

```go
groups := client.VPS.AvailabilityGroups()
group, err := groups.Create(ctx, &cubepath.CreateAvailabilityGroupRequest{
    ProjectID:    projectID,
    Name:         "web",
    LocationName: "us-mia-1",
})
err = groups.AddVPS(ctx, group.UUID, vpsID)
list, err := groups.ListByProject(ctx, projectID)
err = groups.RemoveVPS(ctx, group.UUID, vpsID)
err = groups.Delete(ctx, group.UUID) // the group must be empty
```

#### VPS Backups

```go
// List backups
backups, err := client.VPS.Backups().List(ctx, vpsID)

// Create a backup
err = client.VPS.Backups().Create(ctx, vpsID, &cubepath.CreateVPSBackupRequest{
    Notes: "before upgrade",
})

// Restore from backup
err = client.VPS.Backups().Restore(ctx, vpsID, backupID)

// Configure automatic backups
err = client.VPS.Backups().UpdateSettings(ctx, vpsID, &cubepath.UpdateVPSBackupSettingsRequest{
    Enabled:       true,
    ScheduleHour:  3,
    RetentionDays: 7,
    MaxBackups:    5,
})
```

#### VPS ISOs

```go
// List available ISOs
isos, err := client.VPS.ISOs().List(ctx, vpsID)

// Mount an ISO
err = client.VPS.ISOs().Mount(ctx, vpsID, "iso-uuid")

// Unmount
err = client.VPS.ISOs().Unmount(ctx, vpsID)
```

#### Bare Metal

A bare metal server is named by its **uuid**: `Baremetal.ID` is the uuid (a `string`) and
`Baremetal.UUID` carries the same value. Every method that acts on a server takes it, in any
case (it is sent in lower case). Anything else, a server number included, is rejected with
`baremetal reference must be a uuid` before a request is made, and a server missing from the
listing gives an `*APIError` with status 404 (`cubepath.IsNotFound`).

The fields that name a server in other resources take its uuid too: route `NextHopTarget`,
`CreateBGPPeerRequest.PeerTarget`, `AddTargetRequest.TargetUUID` and
`CreateCloudAlertRequest.TargetID` when their type is `baremetal`, and the API returns the uuid
in them.

**Breaking change (unreleased):** the API no longer knows server numbers. `Baremetal.ID` is
now the uuid `string` (it was the number), `Baremetal.Ref()` is gone (use `bm.ID`), and a number
passed to any baremetal method, to `FloatingIPs.Assign(ctx, "baremetal", ...)` or to a
baremetal target is refused locally. Replace stored numbers with the uuid shown in the panel or
in `Baremetal.List`.

```go
// Deploy a bare metal server
task, err := client.Baremetal.Deploy(ctx, projectID, &cubepath.CreateBaremetalRequest{
    ModelName:    "c1.metal.plus",
    LocationName: "us-mia-1",
    Hostname:     "db-server",
    Password:     "secure-password",
    OSName:       "debian-12",
})

// Prices per billing period: every model of ListModels (and of Pricing.Get) has Prices,
// one row per period sold (monthly, quarterly, semiannually, yearly). Price is the USD total
// of the whole period, DiscountPercent the saving against monthly. DiscountValue and
// DiscountType are deprecated (always 0 / "fixed"): do not compute prices from them.
locations, err := client.Baremetal.ListModels(ctx)
for _, p := range locations[0].Models[0].Prices {
    fmt.Printf("%s: %.2f USD for %d months (%.2f/month, -%.0f%%)\n", p.Period, p.Price, p.Months, p.MonthlyEquivalent, p.DiscountPercent)
}

// Pay a whole period up front, by bank transfer. Nothing is charged: the API creates an
// invoice due in 3 days and the server is delivered when the transfer arrives. An
// Idempotency-Key header is mandatory for bank transfer: IdempotencyKey is sent, or a random
// UUID when empty (set it yourself to retry safely). Up to 5 unpaid orders per organization.
order, err := client.Baremetal.Deploy(ctx, projectID, &cubepath.CreateBaremetalRequest{
    ModelName:      "c1.metal.plus",
    LocationName:   "us-mia-1",
    Hostname:       "db-server",
    Password:       "secure-password",
    BillingPeriod:  cubepath.BaremetalPeriodQuarterly,
    PaymentMethod:  cubepath.BaremetalPaymentBankTransfer,
    IdempotencyKey: "order-2026-12-14-db-server",
})
// order.Status == "awaiting_payment"; also InvoiceNumber, DueDate, Total, Currency,
// BankInfo (may be nil), PeriodMonths, SetupFee, PeriodPrice, MonthlyPrice, ...
fmt.Printf("Pay %.2f %s before %s, invoice %s\n", order.Total, order.Currency, order.DueDate, order.InvoiceNumber)

// Power operations (start_metal, stop_metal, restart_metal)
// bmID is the server uuid, for example "3f2a8c10-5b6d-4e7f-8a9b-0c1d2e3f4a5b"
err = client.Baremetal.Power(ctx, bmID, "restart_metal")

// Activate rescue mode
rescue, err := client.Baremetal.Rescue(ctx, bmID)
fmt.Printf("Username: %s, Password: %s\n", rescue.Username, rescue.Password)

// Read BMC sensors (temperatures in CELSIUS, fans in RPM; LastSeen is the last BMC poll)
sensors, err := client.Baremetal.BMCSensors(ctx, bmID)

// Reinstall progress (the server status is "deploying" while it runs) and cancel
status, err := client.Baremetal.ReinstallStatus(ctx, bmID)
err = client.Baremetal.CancelReinstall(ctx, bmID)

// Open the remote console (IPMI or KVM) with a temporary username and password
session, err := client.Baremetal.IPMISession(ctx, bmID)
fmt.Printf("IPMI URL: %s\n", session.ProxyURL)

// Enable/disable monitoring
err = client.Baremetal.MonitoringEnable(ctx, bmID)
err = client.Baremetal.MonitoringDisable(ctx, bmID)

// Reinstall OS
err = client.Baremetal.Reinstall(ctx, bmID, &cubepath.ReinstallBaremetalRequest{
    OSName:   "debian-12",
    Password: "new-password",
})

// Catalog: models with stock per location, and the systems a server can install
models, err := client.Baremetal.ListModels(ctx)
systems, err := client.Baremetal.ListOS(ctx, bmID)

// Protection, projects, SSH keys and private network
err = client.Baremetal.SetProtection(ctx, bmID, true)
err = client.Baremetal.MoveToProject(ctx, bmID, otherProjectID)
err = client.Baremetal.AddSSHKeys(ctx, bmID, []int{12})
err = client.Baremetal.RemoveSSHKey(ctx, bmID, 12)
err = client.Baremetal.AttachNetwork(ctx, bmID, networkID)
err = client.Baremetal.DetachNetwork(ctx, bmID)
```

### Kubernetes

```go
// List available versions
versions, err := client.Kubernetes.ListVersions(ctx)

// List compatible plans
plans, err := client.Kubernetes.ListPlans(ctx, "1.31")

// Create a cluster
cluster, err := client.Kubernetes.Create(ctx, &cubepath.CreateKubernetesClusterRequest{
    ProjectID:      1,
    Name:           "production",
    LocationName:   "us-mia-1",
    Version:        "1.31",
    HAControlPlane: true,
    NodePools: []cubepath.CreateNodePoolConfig{
        {Name: "workers", Plan: "gp.small", Count: 3},
    },
})

// Get cluster details
cluster, err := client.Kubernetes.Get(ctx, "cluster-uuid")

// Download kubeconfig
kubeconfig, err := client.Kubernetes.GetKubeconfig(ctx, "cluster-uuid")

// Regenerate the kubeconfig. WARNING: this issues a new client certificate and revokes the
// previous one within seconds, so every tool using the old kubeconfig stops working, and a
// security email is sent. Re-download the file afterwards.
regen, err := client.Kubernetes.RegenerateKubeconfig(ctx, "cluster-uuid")
// Runs in the background (202). Done when cluster.Credential.Regenerating is false and
// cluster.Credential.Generation > regen.BaseGeneration; failed when Regenerating is false and
// Generation == regen.BaseGeneration. WaitKubeconfigRegenerated applies that rule for you.
cluster, err = client.Kubernetes.WaitKubeconfigRegenerated(ctx, "cluster-uuid", regen.BaseGeneration, 0)
kubeconfig, err = client.Kubernetes.GetKubeconfig(ctx, "cluster-uuid")
// A 429 (10-minute cooldown) is returned as *cubepath.APIError with RetryAfter set;
// the request is never retried automatically.

// Move cluster to another project
err = client.Kubernetes.Move(ctx, "cluster-uuid", newProjectID)

// Destruction protection
err = client.Kubernetes.SetProtection(ctx, "cluster-uuid", true)

// Metrics: [timestamp, value] series (time range "1h" to "30d")
metrics, err := client.Kubernetes.GetMetrics(ctx, "cluster-uuid", "24h")
nodeMetrics, err := client.Kubernetes.GetNodeMetrics(ctx, "cluster-uuid", "node-name", "1h")

// Node pool management
pool, err := client.Kubernetes.CreateNodePool(ctx, "cluster-uuid", &cubepath.CreateNodePoolRequest{
    Name:      "gpu-pool",
    Plan:      "gp.pro",
    Count:     2,
    AutoScale: true,
    Labels:    map[string]string{"workload": "ml"},
    Taints: []cubepath.NodeTaint{
        {Key: "gpu", Value: "true", Effect: "NoSchedule"},
    },
})

// Scale nodes
err = client.Kubernetes.AddNodes(ctx, "cluster-uuid", "pool-uuid", 2)
err = client.Kubernetes.RemoveNode(ctx, "cluster-uuid", "pool-uuid", "vps-id")

// Addon management
addons, err := client.Kubernetes.ListAvailableAddons(ctx)
err = client.Kubernetes.InstallAddon(ctx, "cluster-uuid", "cert-manager", nil)
err = client.Kubernetes.UninstallAddon(ctx, "cluster-uuid", "addon-uuid")
```

### Networking

#### Private Networks

```go
network, err := client.Networks.Create(ctx, &cubepath.CreateNetworkRequest{
    Name:         "internal",
    LocationName: "us-mia-1",
    IPRange:      "10.0.0.0",
    Prefix:       24,
    ProjectID:    1,
})

err = client.Networks.MoveToProject(ctx, network.ID, otherProjectID)

// Dynamic Routes: eBGP sessions between the network gateway (ASN 64512) and a server of the
// network. The network needs at least one attached server.
peer, err := client.Networks.CreateBGPPeer(ctx, network.ID, &cubepath.CreateBGPPeerRequest{
    PeerType:   cubepath.BGPPeerTypeVPS,
    PeerTarget: "12345", // VPS id, or an IP of the network with PeerTypeIP
    RemoteASN:  65010,
})
peers, err := client.Networks.ListBGPPeers(ctx, network.ID) // with session state and received prefixes
err = client.Networks.DeleteBGPPeer(ctx, network.ID, peer.PeerID)
```

#### Floating IPs

```go
// Acquire a new IP
ip, err := client.FloatingIPs.Acquire(ctx, "IPv4", "us-mia-1")

// Assign to a VPS
err = client.FloatingIPs.Assign(ctx, "vps", strconv.Itoa(vpsID), ip.Address)

// Assign to a bare metal server (its uuid)
err = client.FloatingIPs.Assign(ctx, "baremetal", bmID, ip.Address)

// Configure reverse DNS
err = client.FloatingIPs.ConfigureReverseDNS(ctx, "203.0.113.10", "mail.example.com")

// Release
err = client.FloatingIPs.Release(ctx, "203.0.113.10")
```

#### Firewall

```go
group, err := client.Firewall.Create(ctx, &cubepath.CreateFirewallGroupRequest{
    ProjectID: projectID,
    Name:    "web-servers",
    Enabled: true,
    Rules: []cubepath.FirewallRule{
        {Direction: "in", Protocol: "tcp", Port: strPtr("80")},
        {Direction: "in", Protocol: "tcp", Port: strPtr("443")},
    },
})

// Copy it, with its rules, into another project of the organization. Both fields are optional:
// without ProjectID the copy stays in the same project, without Name it keeps the source name
// in another project when it is free there and otherwise gets " (copy)" added.
staging, err := client.Firewall.Clone(ctx, group.ID, &cubepath.CloneFirewallGroupRequest{
    ProjectID: stagingProjectID,
})

// Replace the groups of a VPS (at most 10, in priority order; an empty list removes them)
res, err := client.Firewall.AssignToVPS(ctx, vpsID, &cubepath.VPSFirewallGroupsRequest{
    FirewallGroupIDs: []int{group.ID},
})
```

### DNS

```go
// Create a zone
zone, err := client.DNS.CreateZone(ctx, &cubepath.CreateDNSZoneRequest{
    Domain: "example.com",
})

// Verify zone setup
verify, err := client.DNS.VerifyZone(ctx, zone.UUID)

// Scan and auto-import records
scan, err := client.DNS.ScanZone(ctx, zone.UUID, true)

// Create a record
record, err := client.DNS.CreateRecord(ctx, zone.UUID, &cubepath.CreateDNSRecordRequest{
    Name:    "www",
    Type:    "A",
    Content: "203.0.113.10",
    TTL:     3600,
})

// Manage SOA record
soa, err := client.DNS.GetSOA(ctx, zone.UUID)
soa, err = client.DNS.UpdateSOA(ctx, zone.UUID, &cubepath.UpdateSOARequest{
    Refresh: intPtr(7200),
})

// Import a BIND zone file into a zone, or create a zone from one
result, err := client.DNS.ImportZoneFile(ctx, zone.UUID, zoneFile)
fmt.Println(result.Imported, result.Skipped, result.Errors)
result, err = client.DNS.CreateZoneFromFile(ctx, "example.org", projectID, zoneFile)

// Create a zone with the records found in public DNS
result, err = client.DNS.CreateZoneFromScan(ctx, "example.net", projectID)

// GeoDNS regions (Pro and Business plans) and moving a zone
regions, err := client.DNS.ListRegions(ctx)
err = client.DNS.MoveZoneToProject(ctx, zone.UUID, otherProjectID)

// Health checks on A/AAAA records (Pro and Business plans): an unhealthy target is left out
// of the answers until it recovers
check, err := client.DNS.SetHealthCheck(ctx, zone.UUID, record.UUID, &cubepath.DNSHealthCheckRequest{
    Name:      "web",
    CheckType: cubepath.DNSHealthCheckHTTPS,
    Path:      "/health",
})
checks, err := client.DNS.ListHealthChecks(ctx, zone.UUID)
err = client.DNS.DeleteHealthCheck(ctx, zone.UUID, record.UUID)
```

### Load Balancers

```go
// Create a load balancer
lb, err := client.LoadBalancer.Create(ctx, &cubepath.CreateLoadBalancerRequest{
    Name:         "web-lb",
    PlanName:     "lb.small",
    LocationName: "us-mia-1",
})

// Add a listener
listener, err := client.LoadBalancer.CreateListener(ctx, lb.UUID, &cubepath.CreateListenerRequest{
    Name:       "http",
    Protocol:   "tcp",
    SourcePort: 80,
    TargetPort: 8080,
    Algorithm:  "round_robin",
})

// Add targets
target, err := client.LoadBalancer.AddTarget(ctx, lb.UUID, listener.UUID, &cubepath.AddTargetRequest{
    TargetType: "vps",
    TargetUUID: "vps-uuid",
    Weight:     100,
})

// Configure health check
err = client.LoadBalancer.ConfigureHealthCheck(ctx, lb.UUID, listener.UUID, &cubepath.HealthCheckConfig{
    Protocol:           "http",
    Path:               "/health",
    IntervalSeconds:    10,
    TimeoutSeconds:     5,
    HealthyThreshold:   3,
    UnhealthyThreshold: 3,
    ExpectedCodes:      "200",
})

// Drain a target before removal
err = client.LoadBalancer.DrainTarget(ctx, lb.UUID, listener.UUID, target.UUID)

// Add up to 50 targets at once
targets, err := client.LoadBalancer.AddTargets(ctx, lb.UUID, listener.UUID, []cubepath.AddTargetRequest{
    {TargetType: "vps", TargetUUID: "123", Weight: 100},
    {TargetType: "vps", TargetUUID: "124", Weight: 100},
})

// Protection and moving between projects
err = client.LoadBalancer.SetProtection(ctx, lb.UUID, true)
err = client.LoadBalancer.MoveToProject(ctx, lb.UUID, otherProjectID)
```

### CDN

```go
// Create a CDN zone
zone, err := client.CDN.CreateZone(ctx, &cubepath.CreateCDNZoneRequest{
    Name:     "my-cdn",
    PlanName: "cdn.starter",
})

// Add an origin
origin, err := client.CDN.CreateOrigin(ctx, zone.UUID, &cubepath.CreateCDNOriginRequest{
    Name:               "primary",
    Address:            "origin.example.com",
    Port:               intPtr(443),
    Protocol:           "https",
    Weight:             100,
    Priority:           1,
    HealthCheckEnabled: true,
    HealthCheckPath:    "/health",
    VerifySSL:          true,
    Enabled:            true,
})

// HTTP health check: GET /healthz every 15 s, down after 2 failures unless it answers 200 or 204.
// Omitted fields keep the API defaults (tcp, GET, "2xx 3xx", 10 s, 3). health_status "unknown"
// means no data yet, or "not checked" when no origin of the zone has its check on; origin.HealthDetail and origin.HealthChangedAt say why and since when.
origin, err = client.CDN.CreateOrigin(ctx, zone.UUID, &cubepath.CreateCDNOriginRequest{
    Name:                      "api",
    Address:                   "api.example.com",
    Weight:                    100,
    Priority:                  1,
    HealthCheckEnabled:        true,
    HealthCheckType:           "http",
    HealthCheckPath:           "/healthz",
    HealthCheckExpectedStatus: "200 204",
    HealthCheckInterval:       15,
    HealthCheckThreshold:      2,
    Enabled:                   true,
})

// Create edge rules
rule, err := client.CDN.CreateRule(ctx, zone.UUID, &cubepath.CreateCDNRuleRequest{
    Name:     "cache-static",
    RuleType: "cache",
    Priority: 1,
    Enabled:  true,
    ActionConfig: json.RawMessage(`{"cache_ttl": 86400}`),
})

// WAF rules
waf, err := client.CDN.CreateWAFRule(ctx, zone.UUID, &cubepath.CreateCDNRuleRequest{
    Name:     "block-bots",
    RuleType: "block",
    Priority: 1,
    Enabled:  true,
    ActionConfig: json.RawMessage(`{"action": "block"}`),
})

// Query metrics, optionally filtered
metrics, err := client.CDN.GetMetrics(ctx, zone.UUID, cubepath.CDNMetricSummary, &cubepath.CDNMetricsParams{
    Minutes:     60,
    StatusRange: "5xx",
    Country:     "ES,FR",
})

// Purge the cache: some paths (a trailing * purges a prefix) or everything
purge, err := client.CDN.PurgeCache(ctx, zone.UUID, &cubepath.CDNPurgeRequest{
    Paths: []string{"/assets/app.css", "/images/*"},
})
purges, err := client.CDN.ListPurges(ctx, zone.UUID) // progress per location

// Cache limits: set by the CubePath team, read only for you (nil means no limit).
// The zone detail carries them in zone.CacheLimits; GetCacheLimits adds how much you use.
limits, err := client.CDN.GetCacheLimits(ctx, zone.UUID)
// limits.MaxObjectBytes, limits.CacheRules.Max / .Used, limits.Purge.PerHour / .UsedLastHour ...

// Bot protection and security level (zone.BotProtection and zone.Security say what the platform allows)
mode, level := "challenge", "medium"
zone, err = client.CDN.UpdateZone(ctx, zone.UUID, &cubepath.UpdateCDNZoneRequest{
    BotProtection: &cubepath.CDNBotProtectionUpdate{Mode: &mode}, // off, log, challenge or block
    Security:      &cubepath.CDNSecurityUpdate{Level: &level},    // off, low, medium or high
})

// Firewall rules take an action: block (default), challenge or allow (not for firewall_ua)
fw, err := client.CDN.CreateWAFRule(ctx, zone.UUID, &cubepath.CreateCDNRuleRequest{
    Name:         "challenge-hosting",
    RuleType:     "firewall_asn",
    Priority:     10,
    Enabled:      true,
    ActionConfig: json.RawMessage(`{"action": "challenge", "block_asns": [14061]}`),
})
// A bypass rule can skip "bot_protection" and "reputation" (cubepath.CDNBypassSkipBotProtection...).
// Rate limits count by ip, ip_path, net, asn, country, ja4, header, cookie or query, and match_conditions
// accept {"ja4": ["t13d1516h2_8daaf6152771_02713d6af862"]}.

// Security analytics: rank the security events by reason, rule, ip, asn, country, path, user_agent, pop or ja4
top, err := client.CDN.SecurityAnalytics(ctx, zone.UUID, cubepath.CDNSecurityByReason, &cubepath.CDNSecurityAnalyticsParams{
    Minutes: 1440,
    Action:  cubepath.CDNSecurityActionMonitored,
})
timeline, err := client.CDN.SecurityTimeline(ctx, zone.UUID, &cubepath.CDNSecurityTimelineParams{Minutes: 60})
ja4, err := client.CDN.TopJa4(ctx, zone.UUID, &cubepath.CDNMetricsParams{Minutes: 60, Limit: 10})

// Token Auth: enable it (the secret is returned once), then sign URLs
enabled := true
updated, err := client.CDN.UpdateZone(ctx, zone.UUID, &cubepath.UpdateCDNZoneRequest{TokenAuthEnabled: &enabled})
signed, err := client.CDN.SignURL(ctx, zone.UUID, &cubepath.CDNSignURLRequest{
    Path:      "/videos/clip.mp4",
    ExpiresIn: 3600,
})
fmt.Println(signed.SignedURL)
secret, err := client.CDN.RotateTokenSecret(ctx, zone.UUID) // invalidates every signed URL
```

Available metric types (`CDNMetric*` constants): `summary`, `requests`, `bandwidth`, `cache`, `status-codes`, `top-urls`, `top-countries`, `top-asn`, `top-user-agents`, `blocked`, `pops`, `file-extensions`.

### Object Storage

S3 compatible buckets. Buckets and access keys are created asynchronously: they start as
`pending` and are `active` a few seconds later.

```go
// Tiers, with endpoint, prices and free tier
tiers, err := client.ObjectStorage.ListTiers(ctx)

// Create a bucket
bucket, err := client.ObjectStorage.CreateBucket(ctx, &cubepath.CreateObjectStorageBucketRequest{
    Name: "my-backups",
    Tier: "infrequent_access",
    Tags: map[string]string{"env": "prod", "team": "data"}, // optional labels
})
detail, err := client.ObjectStorage.GetBucket(ctx, bucket.UUID) // poll until Status == "active"

// Create an access key for S3 clients (the secret is only returned here)
key, err := client.ObjectStorage.CreateKey(ctx, &cubepath.CreateObjectStorageKeyRequest{
    Name:        "backup-job",
    Tier:        "infrequent_access",
    Permission:  "read_write", // or "read_only"
    BucketUUIDs: []string{bucket.UUID}, // omit for every bucket of the project
})
fmt.Println(key.AccessKeyID, key.SecretAccessKey, key.Endpoint, key.Region)

// Edit a key in place (the access key id and the secret do not change). Only the fields set
// are sent; AllBuckets gives access to every bucket of the project, BucketUUIDs limits it
name, readOnly, noBypass := "backup-job-2", "read_only", false
err = client.ObjectStorage.UpdateKey(ctx, key.UUID, &cubepath.UpdateObjectStorageKeyRequest{
    Name:             &name,
    Permission:       &readOnly,
    BypassGovernance: &noBypass,
    BucketUUIDs:      []string{bucket.UUID}, // or AllBuckets: true (not both)
})

// Versioning and deletion protection
enabled := "enabled"
err = client.ObjectStorage.UpdateBucket(ctx, bucket.UUID, &cubepath.UpdateObjectStorageBucketRequest{Versioning: &enabled})

// Tags: a non nil Tags replaces every label (a pointer to an empty map removes them all)
tags := map[string]string{"env": "staging"}
err = client.ObjectStorage.UpdateBucket(ctx, bucket.UUID, &cubepath.UpdateObjectStorageBucketRequest{Tags: &tags})

// Filter by tag: "key" (has the label) or "key=value", all must match
prod, err := client.ObjectStorage.ListBuckets(ctx, &cubepath.ObjectStorageListOptions{Tags: []string{"env=prod", "team"}})

// Month usage and cost
usage, err := client.ObjectStorage.GetUsage(ctx, &cubepath.ObjectStorageUsageOptions{Period: "2026-09"})

// Charts of one bucket (GraphQL): stored size and objects, traffic and responses per step
// over H1, H3, H6, H12, H24, D3, D7 or D30. Raw JSON: {"storage", "traffic", "responses", ...}
metrics, err := client.ObjectStorage.GetBucketMetrics(ctx, bucket.UUID, "D7")

// Delete (force purges the bucket content first)
err = client.ObjectStorage.DeleteKey(ctx, key.UUID)
err = client.ObjectStorage.DeleteBucket(ctx, bucket.UUID, true)
```

Lifecycle rules delete objects in the background, permanently. `PutBucketLifecycle` replaces
every rule; the change is applied asynchronously (seconds, up to about 12 minutes after a previous
change of the same bucket) and objects go within 48 hours of their due date. In a versioned
bucket an expiration only adds a delete marker: add a noncurrent version rule to free space.

```go
days, prefix := 30, "logs/"
change, err := client.ObjectStorage.PutBucketLifecycle(ctx, bucket.UUID, []cubepath.ObjectStorageLifecycleRule{{
    ID:         "logs-30d",
    Enabled:    true,
    Filter:     &cubepath.ObjectStorageLifecycleFilter{Prefix: &prefix},
    Expiration: &cubepath.ObjectStorageLifecycleExpiration{Days: &days},
}})
lifecycle, err := client.ObjectStorage.GetBucketLifecycle(ctx, bucket.UUID) // poll until lifecycle.Applied()
_, err = client.ObjectStorage.DeleteBucketLifecycle(ctx, bucket.UUID)
```

#### Replication

A bucket can replicate its new objects to one destination: another CubePath bucket of the same
tier, or an external S3 compatible bucket (AWS S3, Wasabi or another provider with versioning)
over HTTPS on port 443. Versioning must be enabled on the source (and on a CubePath destination),
and a bucket with Object Lock cannot be a source. Both CubePath buckets live in the same storage
cluster, so for an off site copy use an external destination. Data sent to an external
destination is billed as egress of the source bucket.

```go
// To a CubePath bucket of the same organization (add GrantToken for another organization's bucket)
rep, err := client.ObjectStorage.CreateReplication(ctx, &cubepath.CreateObjectStorageReplicationRequest{
    SourceBucketUUID: bucket.UUID,
    Destination:      cubepath.ObjectStorageReplicationDestinationRequest{Type: "cubepath", BucketUUID: backup.UUID},
})

// To an external provider (the secret is never returned)
prefix := "img/"
rep, err = client.ObjectStorage.CreateReplication(ctx, &cubepath.CreateObjectStorageReplicationRequest{
    SourceBucketUUID: bucket.UUID,
    Destination: cubepath.ObjectStorageReplicationDestinationRequest{
        Type: "external", Provider: "aws", Endpoint: "s3.eu-west-1.amazonaws.com", Region: "eu-west-1",
        Bucket: "acme-backup", AccessKeyID: awsKey, SecretAccessKey: awsSecret,
    },
    Prefix: &prefix,
})
detail, err := client.ObjectStorage.GetReplication(ctx, rep.UUID) // poll until Status == "active"; Health, Backfill, Metrics

// Pause, remove the prefix filter, rotate external credentials, resend existing objects, remove
off := false
err = client.ObjectStorage.UpdateReplication(ctx, rep.UUID, &cubepath.UpdateObjectStorageReplicationRequest{Enabled: &off, RemovePrefix: true})
err = client.ObjectStorage.UpdateReplication(ctx, rep.UUID, &cubepath.UpdateObjectStorageReplicationRequest{
    Destination: &cubepath.ObjectStorageReplicationCredentials{AccessKeyID: newKey, SecretAccessKey: newSecret},
})
err = client.ObjectStorage.ResyncReplication(ctx, rep.UUID, nil) // or &days: only objects older than that
err = client.ObjectStorage.DeleteReplication(ctx, rep.UUID)      // replicated data stays in the destination

// Outgoing and incoming replications
reps, err := client.ObjectStorage.ListReplications(ctx, &cubepath.ObjectStorageReplicationListOptions{Direction: "incoming"})
err = client.ObjectStorage.RevokeReplication(ctx, reps[0].UUID) // destination owner stops an incoming replication
```

To let another organization replicate into one of your buckets, create a grant and give it the
token (shown once, one use, expires in 1 to 30 days, 7 by default):

```go
grant, err := client.ObjectStorage.CreateReplicationGrant(ctx, backup.UUID, &cubepath.CreateObjectStorageReplicationGrantRequest{ExpiresInDays: 7})
fmt.Println(grant.Token)
grants, err := client.ObjectStorage.ListReplicationGrants(ctx, backup.UUID)
err = client.ObjectStorage.DeleteReplicationGrant(ctx, grant.UUID) // revoke it while it is unused
```

#### Object Lock

Object Lock (WORM) keeps object versions from being deleted or overwritten until their
retention date. It can only be enabled when the bucket is created, never later; the bucket
always keeps versioning enabled and is created with deletion protection on.

- `governance`: keys created with `BypassGovernance` can still delete a version early (sending
  `x-amz-bypass-governance-retention: true`).
- `compliance`: nobody can delete a version or shorten its retention before the date, CubePath
  included. Only organizations that support enabled for it can use it.

```go
days := 30
bucket, err := client.ObjectStorage.CreateBucket(ctx, &cubepath.CreateObjectStorageBucketRequest{
    Name:       "veeam-repo",
    Tier:       "infrequent_access",
    ObjectLock: true, // versioning is implied: do not set Versioning to false
    ObjectLockDefault: &cubepath.ObjectStorageLockRetention{Mode: "governance", Days: &days}, // or Years
    AcceptObjectLockTerms: true,
})
fmt.Println(bucket.ObjectLock.Enabled)

// Change the default retention (a compliance rule can only be kept or lengthened)
years := 1
err = client.ObjectStorage.SetObjectStorageBucketObjectLock(ctx, bucket.UUID, &cubepath.SetObjectStorageBucketObjectLockRequest{
    DefaultRetention:      &cubepath.ObjectStorageLockRetention{Mode: "governance", Years: &years},
    AcceptObjectLockTerms: true, // needed when the rule turns compliance on or gets longer
})
// Remove it: DefaultRetention nil
err = client.ObjectStorage.SetObjectStorageBucketObjectLock(ctx, bucket.UUID, &cubepath.SetObjectStorageBucketObjectLockRequest{})

// A key that may delete governance versions early (read_write only)
key, err := client.ObjectStorage.CreateKey(ctx, &cubepath.CreateObjectStorageKeyRequest{
    Name: "veeam", Tier: "infrequent_access", Permission: "read_write", BypassGovernance: true,
})

// Delete: disable protection first; BypassGovernance (with Force) also purges governance versions.
// Versions under compliance or a legal hold are kept: the bucket stays with LockedContentKept
// set and keeps being billed until their retention ends, then delete it again.
err = client.ObjectStorage.DeleteBucketWithOptions(ctx, bucket.UUID, &cubepath.DeleteObjectStorageBucketOptions{
    Force: true, BypassGovernance: true,
})
```

#### Encryption at rest

Every bucket stores its objects encrypted with AES-256 (SSE-S3), at no charge; there is nothing
to configure and it cannot be turned off. `Encryption` on a bucket is `nil` until the bucket
default is applied, then `Algorithm` is `AES256` and `Scope` is `all_objects`, or `new_objects`
while objects uploaded before the default may still be stored unencrypted (they are re-encrypted
in the background). SSE-KMS is not available; SSE-C (your own key in each request) works through
any S3 client.

```go
detail, err := client.ObjectStorage.GetBucket(ctx, bucket.UUID)
if detail.Encryption == nil {
    fmt.Println("not applied yet")
} else {
    fmt.Println(detail.Encryption.Algorithm, detail.Encryption.Scope) // AES256 all_objects
}
```

Serve a bucket publicly through the CDN by adding it as an origin of a CDN zone:

```go
origin, err := client.CDN.CreateOrigin(ctx, zone.UUID, &cubepath.CreateCDNOriginRequest{
    Name:                    "assets",
    ObjectStorageBucketUUID: bucket.UUID,
})
```

Deleting that origin stops serving the bucket.

#### Event Notifications

Send bucket events (`object.created`, `object.removed`, `object.tagging`) to a signed webhook
or to a Cloud Alerts channel. A destination belongs to the organization; a rule on a bucket picks
the events, an optional key prefix and suffix, and the destination. The signing secret of a
webhook is only returned by `CreateEventDestination` and `RotateEventDestinationSecret`: store it
then. After a rotation the previous secret keeps signing for 24 hours.

```go
hook := "https://example.com/hooks/storage"
created, err := client.ObjectStorage.CreateEventDestination(ctx, &cubepath.CreateObjectStorageEventDestinationRequest{
    Name: "uploads-hook", Type: "webhook", URL: &hook, // or Type: "notificator", NotificatorID: &channelID
})
secret := *created.SigningSecret // whsec_..., shown only now

rule, err := client.ObjectStorage.CreateEventRule(ctx, bucket.UUID, &cubepath.CreateObjectStorageEventRuleRequest{
    Name:            "new-uploads",
    DestinationUUID: created.Destination.UUID,
    Events:          []string{cubepath.ObjectStorageEventCreated},
    Prefix:          "incoming/",
})
// rule.Status is "pending" until the rule is applied to the bucket, then "active".

err = client.ObjectStorage.TestEventDestination(ctx, created.Destination.UUID) // sends a cubepath.ping
page, err := client.ObjectStorage.ListEventDeliveries(ctx, created.Destination.UUID,
    &cubepath.ObjectStorageEventDeliveryOptions{Status: "failed", Limit: 20})
// Older page: Before: *page.NextBefore (unix milliseconds) while NextBefore is not nil.
```

Verify every webhook delivery before trusting it. `CubePath-Signature` holds one or more
`v1=<hex>` values (`v1=<new>, v1=<previous>` for 24 hours after a rotation), each the HMAC-SHA256 of `CubePath-Timestamp + "." + raw body`;
`VerifyStorageEventSignature` checks them in constant time and rejects timestamps more than
5 minutes away (pass 0 for that default):

```go
func handler(w http.ResponseWriter, r *http.Request) {
    body, _ := io.ReadAll(r.Body)
    err := cubepath.VerifyStorageEventSignature(secret, r.Header.Get("CubePath-Timestamp"), body,
        r.Header.Get("CubePath-Signature"), 0)
    if err != nil {
        http.Error(w, "bad signature", http.StatusUnauthorized)
        return
    }
    // Deliveries are at least once: deduplicate by the CubePath-Event-Id header.
    w.WriteHeader(http.StatusNoContent)
}
```

#### Presigned URLs

This SDK talks to the CubePath API, not to S3. To share one object for a while, sign a
presigned GET URL with the official S3 SDK and one of your access keys: endpoint
`https://eu.cubestorage.io`, region `eu`, path style, SigV4. A URL lasts at most 24 hours
(86400 seconds), the file is always downloaded as an attachment (do not set
`ResponseContentDisposition` or any other `response-*` override: they are refused) and every
download counts as egress of the bucket. Deleting the access key that signed a URL cuts it
before it expires. From a terminal, `cubecli s3 presign <bucket>/<key> --expires 6h` does the
same.

```go
import (
    "github.com/aws/aws-sdk-go-v2/aws"
    "github.com/aws/aws-sdk-go-v2/credentials"
    "github.com/aws/aws-sdk-go-v2/service/s3"
)

s3c := s3.New(s3.Options{
    Region:       "eu",
    BaseEndpoint: aws.String("https://eu.cubestorage.io"),
    UsePathStyle: true,
    Credentials:  credentials.NewStaticCredentialsProvider(key.AccessKeyID, key.SecretAccessKey, ""),
})
signed, err := s3.NewPresignClient(s3c).PresignGetObject(ctx, &s3.GetObjectInput{
    Bucket: aws.String("my-backups"),
    Key:    aws.String("reports/2026-09.pdf"),
}, s3.WithPresignExpires(24*time.Hour))
fmt.Println(signed.URL)
```

### Managed Databases

Managed MySQL, PostgreSQL, Valkey, ClickHouse and Kafka. Operations run in the background: poll `Get` until the
status is `active` again (the API answers 409 while another operation is running).

```go
plans, err := client.ManagedDatabases.ListPlans(ctx, "postgresql") // per location, price per node

created, err := client.ManagedDatabases.Create(ctx, &cubepath.CreateManagedDatabaseRequest{
    ProjectID: projectID,
    Name:      "app-db",
    Engine:    "postgresql",
    Version:   "17.5.0",
    PlanUUID:  plans[0].Plans[0].UUID,
    Replicas:  2,
})
db, err := client.ManagedDatabases.Get(ctx, created.UUID) // poll until Status == "active"

creds, err := client.ManagedDatabases.GetCredentials(ctx, created.UUID)
fmt.Println(creds.URI)

// Logical databases and users (the user password is only returned here)
_, err = client.ManagedDatabases.CreateDatabase(ctx, created.UUID, "app")
user, err := client.ManagedDatabases.CreateUser(ctx, created.UUID, &cubepath.CreateManagedDatabaseUserRequest{Username: "app"})

// Allowed networks: typed CIDRs and/or up to 10 of your Managed Lists of kind ip (uuids).
// db.AllowedCIDRs and db.AllowedCIDRLists are what you set; db.AllowedCIDRsEffective is
// what the firewall applies (nil = any address). Editing a list updates the databases that use it.
err = client.ManagedDatabases.Update(ctx, created.UUID, &cubepath.UpdateManagedDatabaseRequest{
    AllowedCIDRs:     []string{"203.0.113.0/24"},
    AllowedCIDRLists: []string{officeListUUID},
})
// ClearAllowedCIDRs / ClearAllowedCIDRLists drop one part; OpenToAnyAddress drops both.
err = client.ManagedDatabases.Update(ctx, created.UUID, &cubepath.UpdateManagedDatabaseRequest{OpenToAnyAddress: true})

// Scaling, configuration and credential rotation
replicas := 3
_, err = client.ManagedDatabases.Scale(ctx, created.UUID, &cubepath.ScaleManagedDatabaseRequest{Replicas: &replicas})
cfg, err := client.ManagedDatabases.GetConfig(ctx, created.UUID)
_, err = client.ManagedDatabases.UpdateConfig(ctx, created.UUID, map[string]interface{}{"work_mem": 8192})
err = client.ManagedDatabases.RotateCredentials(ctx, created.UUID)

// Kafka: topics and ACL rules (ListTopics, CreateTopic, UpdateTopic, DeleteTopic,
// ListACLs, CreateACL, DeleteACL)
_, err = client.ManagedDatabases.CreateTopic(ctx, created.UUID, &cubepath.CreateManagedDatabaseTopicRequest{Name: "orders", Partitions: 3})
_, err = client.ManagedDatabases.CreateACL(ctx, created.UUID, &cubepath.CreateManagedDatabaseACLRequest{
    UserUUID:         user.UUID,
    Role:             "producer",
    TopicPatternType: "literal",
    TopicPattern:     "orders",
})

err = client.ManagedDatabases.Delete(ctx, created.UUID)
```

### DDoS Mitigation

Protection profiles, country/ASN/prefix list filters and traffic capture apply to IPs with
Premium protection; firewall rules on the scrubbing platform work on any IP of the organization.

```go
ips, err := client.DDoSMitigation.ListIPs(ctx, nil)

// Firewall rules (a subnet creates one rule per IP)
err = client.DDoSMitigation.CreateFirewallRule(ctx, &cubepath.CreateDDoSFirewallRuleRequest{
    Network:  "203.0.113.10",
    Protocol: cubepath.DDoSProtocolUDP,
    DstPort:  27015,
    Action:   cubepath.DDoSActionDrop,
})
rules, err := client.DDoSMitigation.ListFirewallRules(ctx, "203.0.113.10")
err = client.DDoSMitigation.DeleteFirewallRule(ctx, rules[0].ID)

// Protection profile: start from the current one and change what you need
profile := cubepath.DefaultDDoSProtectionProfile()
profile.CountryMode = 1 // block the listed countries
// UDP validation: 1 limits each source IP, only while the IP is under a UDP attack;
// 2 is strict and needs Always-On. Both need UDPThresholdPPS > 0.
profile.UDPValidationLevel = 1
srcPPS := 500 // 100-65534, not above UDPThresholdPPS; nil keeps the stored value, 0 = default
profile.UDPSrcPPS = &srcPPS
err = client.DDoSMitigation.UpsertProfile(ctx, "203.0.113.10", profile)
err = client.DDoSMitigation.SetProfileCountries(ctx, "203.0.113.10", []string{"BR"})

// Prefix lists
list, err := client.DDoSMitigation.CreatePrefixList(ctx, "partners", "")
err = client.DDoSMitigation.AddPrefixListEntry(ctx, list.UUID, "198.51.100.0/24")

// Sampled traffic and pass/drop statistics
stats, err := client.DDoSMitigation.GetTrafficStats(ctx, &cubepath.DDoSTrafficStatsRequest{
    StartTime: time.Now().Add(-time.Hour),
    EndTime:   time.Now(),
    Interval:  "5m",
})
```

### Cloud Alerts

Alerts watch a signal of a resource and notify a channel (or create/destroy a VPS) when a
threshold is crossed or, for the signals that are a state of the resource, when it gets into
a bad state. `AlertCatalog` lists what can be watched: the targets, their signals, units,
threshold ranges and defaults. Operator and Threshold are optional on a `state` signal.

Upgrading to v0.17.0 breaks code that builds or mocks these types: `CreateCloudAlertRequest.Threshold`
is now a `*float64` (it can be nil on a `state` signal), `CloudAlert.Threshold` and the list
items keep their type, and `CloudAlertService` has a new method, `AlertCatalog`, so a type that
implements the interface must add it. `DurationSeconds` and `CooldownSeconds` left at 0 are
not sent and the API uses 300 and 600 seconds.

```go
channel, err := client.CloudAlerts.CreateNotificationChannel(ctx, &cubepath.CreateNotificationChannelRequest{
    Name:   "ops",
    Type:   cubepath.NotificationChannelSlack,
    Config: map[string]interface{}{"webhook_url": "https://hooks.slack.com/services/..."},
})

// Other types: NotificationChannelPagerDuty ("routing_key", "region"), Squadcast
// ("webhook_url"), SignedWebhook ("webhook_url"; the response carries the
// signing secret once), Teams ("webhook_url") and Telegram ("bot_token", "chat_id").
// The secret settings come back masked. The types and their settings:
types, err := client.CloudAlerts.ListNotificationChannelTypes(ctx)

// A new signing secret for a signed webhook; the previous one works for 24 hours.
rotation, err := client.CloudAlerts.RotateNotificationChannelSecret(ctx, channel.ID)

alert, err := client.CloudAlerts.Create(ctx, &cubepath.CreateCloudAlertRequest{
    ProjectID:  projectID,
    Name:       "high cpu",
    TargetType: cubepath.CloudAlertTargetVPS,
    TargetID:   "12345",
    MetricType: cubepath.CloudAlertMetricCPU,
    Operator:   cubepath.CloudAlertOperatorGreaterThan,
    Threshold:  &threshold, // threshold := 90.0
    Actions: []cubepath.CloudAlertActionRequest{
        {ActionType: cubepath.CloudAlertActionNotify, NotificationChannelID: channel.ID},
    },
})

catalog, err := client.CloudAlerts.AlertCatalog(ctx)

disabled := "disabled"
_, err = client.CloudAlerts.Update(ctx, alert.ID, &cubepath.UpdateCloudAlertRequest{Status: &disabled})
events, err := client.CloudAlerts.History(ctx, alert.ID, 50)
```

### Spot instances

Servers of a spot plan (`plan.Spot`, names ending in `.spot`) can be interrupted when CubePath needs the capacity back. The
spot block of a server tells you in advance: `vps.Spot.Interruption` is set during the notice
(the server is deleted at `ActionAt`, at the latest at `HardStopAt`) and `InterruptionRisk` is
`elevated` when an interruption is more likely soon.

```go
spot, err := client.VPS.Spot(ctx, vpsID) // 404 when the server is not a spot instance
if err == nil && spot.Interruption != nil {
    log.Println("this server will be deleted at", spot.Interruption.ActionAt)
}

page, err := client.Spot().ListInterruptions(ctx, &cubepath.SpotInterruptionOptions{State: cubepath.SpotStateNotified})
capacity, err := client.Spot().Capacity(ctx, &cubepath.SpotCapacityOptions{Location: "us-mia-1"})

// Interruption history of one server, newest first (even after it was deleted)
history, err := client.VPS.SpotInterruptions(ctx, vpsID, &cubepath.SpotInterruptionOptions{Limit: 20})
```

The state of an interruption is one of the `cubepath.SpotStateNotified`, `SpotStateCompleted`,
`SpotStateCompletedByCustomer` and `SpotStateCancelled` constants; the risk is `SpotRiskNormal` or
`SpotRiskElevated`.

To receive the events as a webhook, create a destination with the Object Storage event
destination calls and subscribe it with a rule:

```go
rule, err := client.Spot().CreateEventRule(ctx, &cubepath.CreateSpotEventRuleRequest{
    Name:            "failover",
    DestinationUUID: destination.UUID,
    Events:          []string{cubepath.SpotEventInterruptionNotice, cubepath.SpotEventInterrupted},
})

rules, err := client.Spot().ListEventRules(ctx)
disabled := false
rule, err = client.Spot().UpdateEventRule(ctx, rule.UUID, &cubepath.UpdateSpotEventRuleRequest{Enabled: &disabled})
err = client.Spot().DeleteEventRule(ctx, rule.UUID)
```

A destination counts the bucket rules in `RulesCount` and the spot rules in `VPSRulesCount`; it
cannot be deleted while it has live rules of either kind.

Deliveries are signed like the Object Storage events: check them with
`VerifyStorageEventSignature` on the raw body, then decode a `cubepath.SpotEvent`. They are at
least once and may arrive out of order, so trust `Data.Interruption.State` and `CreatedAt`
rather than the arrival order.

### Video Transcoder

Jobs read a video from a URL or an S3 compatible bucket and write the outputs to your S3
compatible bucket (for example a CubePath Object Storage bucket).

```go
job, err := client.Transcoder.CreateJob(ctx, &cubepath.CreateTranscodeJobRequest{
    Input: cubepath.TranscodeInput{Source: "url", URL: "https://example.com/video.mp4"},
    Output: cubepath.TranscodeDestination{S3: cubepath.TranscodeS3{
        Endpoint:  key.Endpoint,
        Region:    key.Region,
        Bucket:    "videos",
        Path:      "encoded/",
        AccessKey: key.AccessKeyID,
        SecretKey: key.SecretAccessKey,
    }},
    Outputs: []cubepath.TranscodeOutputSpec{
        {Type: "file", Params: map[string]interface{}{"codec": "h264", "height": 720, "container": "mp4"}},
        {Type: "hls"},
    },
})
job, err = client.Transcoder.GetJob(ctx, job.UUID) // poll until completed, failed or canceled
outputs, err := client.Transcoder.GetJobOutputs(ctx, job.UUID)
page, err := client.Transcoder.ListJobs(ctx, &cubepath.TranscodeJobListOptions{Limit: 100})
```

### Other Services

#### Projects

```go
project, err := client.Projects.Create(ctx, &cubepath.CreateProjectRequest{
    Name:        "production",
    Description: "Production environment",
})
projects, err := client.Projects.List(ctx)
err = client.Projects.Update(ctx, project.ID, "prod")
```

#### SSH Keys

```go
key, err := client.SSHKeys.Create(ctx, &cubepath.CreateSSHKeyRequest{
    Name:   "deploy-key",
    SSHKey: "ssh-ed25519 AAAA...",
})
keys, err := client.SSHKeys.List(ctx)
key, err = client.SSHKeys.Update(ctx, key.ID, "deploy-key-2") // rename
```

#### Pricing

```go
pricing, err := client.Pricing.Get(ctx)
```

#### DDoS Attacks

```go
attacks, err := client.DDoS.ListAttacks(ctx) // empty when there are none
details, err := client.DDoS.GetAttackDetails(ctx, attacks[0].AttackID)
graph, err := client.DDoS.GetAttackTrafficGraph(ctx, attacks[0].AttackID)
```

## Error Handling

API errors are returned as `*cubepath.APIError` with classification helpers:

```go
vps, err := client.VPS.Get(ctx, 99999)
if err != nil {
    if cubepath.IsNotFound(err) {
        fmt.Println("VPS not found")
    } else if cubepath.IsRateLimited(err) {
        fmt.Println("Rate limited, try again later")
    } else if cubepath.IsBadRequest(err) {
        fmt.Println("Invalid request:", err)
    } else {
        fmt.Println("Error:", err)
    }
}
```

You can also inspect the error directly:

```go
var apiErr *cubepath.APIError
if errors.As(err, &apiErr) {
    fmt.Printf("HTTP %d: %s\n", apiErr.StatusCode, apiErr.Detail)
}
```

A GraphQL error is an `*APIError` too: its `StatusCode` follows `extensions.code` (`NOT_FOUND` 404, `FORBIDDEN` 403, `UNAUTHENTICATED` 401, `BAD_USER_INPUT` and `QUERY_TOO_COMPLEX` 400, `RATE_LIMITED` 429 with `RetryAfter` (once the retries above are spent, or at once when the wait is over 30 seconds), `METRICS_UNAVAILABLE` 503 and `INTERNAL_ERROR` 500 (once the retries above are spent)), so the helpers above work, and `Code` and `Reason` hold the code and the `extensions.reason` (for example `BAD_USER_INPUT` and `range`).

### Tokens limited to projects

An API token can be limited to some projects of the organization (a project collaborator's token always is). With such a token:

- `IsNotFound` also means "outside the projects of the token": a resource of another project gets the same 404 as one that does not exist. `VPS.Get` and `Projects.Get` look the resource up in `GET /projects/` and return a 404 `*APIError` when it is not there.
- A route of the organization (floating IPs, alert channels, creating or deleting projects...) answers 403: use `cubepath.IsForbidden(err)`.
- A call that creates a resource needs an explicit `ProjectID`. Without one the API does not pick a "default project": it answers 400 `project.id_required`.
- `client.Limited()` is true once any answer carried the `X-CubePath-Limited: projects` header (success or error). It stays true for the life of the client, and it is false before the first answer.
- `client.Account.Me(ctx)` (token scope `account:read`) returns `ProjectAccess`: `Mode` (`all` or `selected`), the `Projects` the token reaches (`ID`, `Name`, `Role`) and `TokenLimited`.

```go
if _, err := client.VPS.Get(ctx, id); cubepath.IsNotFound(err) && client.Limited() {
    // not found, or outside the projects of this token: do not treat it as "already deleted"
}
```

## Related Projects

| Project | Description |
|---------|-------------|
| [cubecli](https://github.com/CubePathInc/cubecli) | Official CLI tool for CubePath |
| [terraform-provider-cubepath](https://github.com/CubePathInc/terraform-provider-cubepath) | Terraform provider for CubePath |
| [cubepath.ansible](https://github.com/CubePathInc/cubepath.ansible) | Ansible collection for CubePath |

## License

MIT
