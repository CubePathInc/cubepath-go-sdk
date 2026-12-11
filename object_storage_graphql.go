package cubepath

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The usage report and the delivery history of Object Storage are read through the public GraphQL API.

const objectStorageUsageQuery = `query ObjectStorageUsage($period: String, $projectId: ID, $tier: String, $tag: [String!]) { objectStorageUsage(period: $period, projectId: $projectId, tier: $tier, tag: $tag) { period since until metricsAvailable totalCost projectedCost availableMonths tiers { tier { uuid slug name media } storageGibHours storageGibMonth egressBytes cdnBytes classARequests classBRequests classBCdnRequests replicationEgressBytes cost projectedCost freeTier { storageGbMonth { included used } egressGb { included used } requests { included used } } } buckets { uuid name status projectId tierUuid storageGibHours storageGibMonth egressBytes cdnBytes classARequests classBRequests classBCdnRequests replicationEgressBytes cost tags { key value } } } }`

const objectStorageDeliveriesQuery = `query ObjectStorageEventDeliveries($destinationUuid: ID!, $status: DeliveryStatus, $limit: Int!, $before: Count) { objectStorageEventDeliveries(destinationUuid: $destinationUuid, status: $status, limit: $limit, before: $before) { available deliveries { tsMs eventId deliveryId eventType bucketUuid ruleUuid objectKey attempt status httpStatus latencyMs error } } }`

// objectStorageDeliveriesDefaultLimit is the page size of the delivery history when none is asked for.
const objectStorageDeliveriesDefaultLimit = 50

func (s *objectStorageService) GetUsage(ctx context.Context, opts *ObjectStorageUsageOptions) (*ObjectStorageUsage, error) {
	vars := map[string]interface{}{"period": nil, "projectId": nil, "tier": nil, "tag": nil}
	if opts != nil {
		if opts.Period != "" {
			vars["period"] = opts.Period
		}
		if opts.ProjectID > 0 {
			vars["projectId"] = strconv.Itoa(opts.ProjectID)
		}
		if opts.Tier != "" {
			vars["tier"] = opts.Tier
		}
		if len(opts.Tags) > 0 {
			vars["tag"] = opts.Tags
		}
	}
	type freeItem struct {
		Included float64  `json:"included"`
		Used     *float64 `json:"used"`
	}
	var data struct {
		Usage struct {
			Period           string   `json:"period"`
			Since            int64    `json:"since"`
			Until            int64    `json:"until"`
			MetricsAvailable bool     `json:"metricsAvailable"`
			TotalCost        float64  `json:"totalCost"`
			ProjectedCost    float64  `json:"projectedCost"`
			AvailableMonths  []string `json:"availableMonths"`
			Tiers            []struct {
				Tier                   ObjectStorageTierSummary `json:"tier"`
				StorageGiBHours        *float64                 `json:"storageGibHours"`
				StorageGiBMonth        *float64                 `json:"storageGibMonth"`
				EgressBytes            *int64                   `json:"egressBytes"`
				CDNBytes               *int64                   `json:"cdnBytes"`
				ClassARequests         *int64                   `json:"classARequests"`
				ClassBRequests         *int64                   `json:"classBRequests"`
				ClassBCDNRequests      *int64                   `json:"classBCdnRequests"`
				ReplicationEgressBytes *int64                   `json:"replicationEgressBytes"`
				Cost                   float64                  `json:"cost"`
				ProjectedCost          float64                  `json:"projectedCost"`
				FreeTier               struct {
					StorageGbMonth freeItem `json:"storageGbMonth"`
					EgressGb       freeItem `json:"egressGb"`
					Requests       freeItem `json:"requests"`
				} `json:"freeTier"`
			} `json:"tiers"`
			Buckets []struct {
				UUID                   string   `json:"uuid"`
				Name                   string   `json:"name"`
				Status                 string   `json:"status"`
				ProjectID              *string  `json:"projectId"`
				TierUUID               string   `json:"tierUuid"`
				StorageGiBHours        *float64 `json:"storageGibHours"`
				StorageGiBMonth        *float64 `json:"storageGibMonth"`
				EgressBytes            *int64   `json:"egressBytes"`
				CDNBytes               *int64   `json:"cdnBytes"`
				ClassARequests         *int64   `json:"classARequests"`
				ClassBRequests         *int64   `json:"classBRequests"`
				ClassBCDNRequests      *int64   `json:"classBCdnRequests"`
				ReplicationEgressBytes *int64   `json:"replicationEgressBytes"`
				Cost                   float64  `json:"cost"`
				Tags                   []struct {
					Key   string `json:"key"`
					Value string `json:"value"`
				} `json:"tags"`
			} `json:"buckets"`
		} `json:"objectStorageUsage"`
	}
	if err := s.client.graphQL(ctx, objectStorageUsageQuery, vars, &data); err != nil {
		return nil, err
	}
	u := data.Usage
	const layout = "2006-01-02T15:04:05"
	out := &ObjectStorageUsage{
		Period:           u.Period,
		Since:            time.Unix(u.Since, 0).UTC().Format(layout),
		Until:            time.Unix(u.Until, 0).UTC().Format(layout),
		MetricsAvailable: u.MetricsAvailable,
		TotalCost:        u.TotalCost,
		ProjectedCost:    u.ProjectedCost,
		Tiers:            make([]ObjectStorageUsageTier, 0, len(u.Tiers)),
		Buckets:          make([]ObjectStorageUsageBucket, 0, len(u.Buckets)),
		AvailableMonths:  u.AvailableMonths,
	}
	if out.AvailableMonths == nil {
		out.AvailableMonths = []string{}
	}
	for _, t := range u.Tiers {
		out.Tiers = append(out.Tiers, ObjectStorageUsageTier{
			Tier: t.Tier, StorageGiBHours: t.StorageGiBHours, StorageGiBMonth: t.StorageGiBMonth,
			EgressBytes: t.EgressBytes, CDNBytes: t.CDNBytes, ClassARequests: t.ClassARequests,
			ClassBRequests: t.ClassBRequests, ClassBCDNRequests: t.ClassBCDNRequests,
			ReplicationEgressBytes: t.ReplicationEgressBytes, Cost: t.Cost, ProjectedCost: t.ProjectedCost,
			FreeTier: map[string]ObjectStorageFreeTierUsage{
				"storage_gb_month": {Included: t.FreeTier.StorageGbMonth.Included, Used: t.FreeTier.StorageGbMonth.Used},
				"egress_gb":        {Included: t.FreeTier.EgressGb.Included, Used: t.FreeTier.EgressGb.Used},
				"requests":         {Included: t.FreeTier.Requests.Included, Used: t.FreeTier.Requests.Used},
			},
		})
	}
	for _, b := range u.Buckets {
		var projectID *int
		if b.ProjectID != nil {
			if n, err := strconv.Atoi(*b.ProjectID); err == nil {
				projectID = &n
			}
		}
		tags := make(map[string]string, len(b.Tags))
		for _, t := range b.Tags {
			tags[t.Key] = t.Value
		}
		out.Buckets = append(out.Buckets, ObjectStorageUsageBucket{
			UUID: b.UUID, Name: b.Name, Status: b.Status, ProjectID: projectID, TierUUID: b.TierUUID,
			StorageGiBHours: b.StorageGiBHours, StorageGiBMonth: b.StorageGiBMonth, EgressBytes: b.EgressBytes,
			CDNBytes: b.CDNBytes, ClassARequests: b.ClassARequests, ClassBRequests: b.ClassBRequests,
			ClassBCDNRequests: b.ClassBCDNRequests, ReplicationEgressBytes: b.ReplicationEgressBytes,
			Cost: b.Cost, Tags: tags,
		})
	}
	return out, nil
}

func (s *objectStorageService) ListEventDeliveries(ctx context.Context, uuid string, opts *ObjectStorageEventDeliveryOptions) (*ObjectStorageEventDeliveries, error) {
	limit := objectStorageDeliveriesDefaultLimit
	vars := map[string]interface{}{"destinationUuid": uuid, "status": nil, "before": nil}
	if opts != nil {
		if opts.Status != "" {
			vars["status"] = strings.ToUpper(opts.Status)
		}
		if opts.Limit > 0 {
			limit = opts.Limit
		}
		if opts.Before > 0 {
			vars["before"] = opts.Before
		}
	}
	vars["limit"] = limit
	var data struct {
		Page struct {
			Available  bool `json:"available"`
			Deliveries []struct {
				TsMs       int64  `json:"tsMs"`
				EventID    string `json:"eventId"`
				DeliveryID string `json:"deliveryId"`
				EventType  string `json:"eventType"`
				BucketUUID string `json:"bucketUuid"`
				RuleUUID   string `json:"ruleUuid"`
				ObjectKey  string `json:"objectKey"`
				Attempt    int    `json:"attempt"`
				Status     string `json:"status"`
				HTTPStatus int    `json:"httpStatus"`
				LatencyMs  int64  `json:"latencyMs"`
				Error      string `json:"error"`
			} `json:"deliveries"`
		} `json:"objectStorageEventDeliveries"`
	}
	if err := s.client.graphQL(ctx, objectStorageDeliveriesQuery, vars, &data); err != nil {
		return nil, err
	}
	if !data.Page.Available {
		// The history lives in ClickHouse; the REST route answered 503 when it did not.
		return nil, &APIError{StatusCode: http.StatusServiceUnavailable, Message: http.StatusText(http.StatusServiceUnavailable),
			Detail: "The delivery history is not available right now"}
	}
	out := &ObjectStorageEventDeliveries{Deliveries: make([]ObjectStorageEventDelivery, 0, len(data.Page.Deliveries))}
	// The bucket name is not in the delivery: it comes from the bucket list, as REST joined it.
	var names map[string]string
	if len(data.Page.Deliveries) > 0 {
		buckets, err := s.ListBuckets(ctx, nil)
		if err != nil {
			return nil, err
		}
		names = make(map[string]string, len(buckets))
		for _, b := range buckets {
			names[b.UUID] = b.Name
		}
	}
	for _, d := range data.Page.Deliveries {
		var name *string
		if n, ok := names[d.BucketUUID]; ok {
			name = &n
		}
		out.Deliveries = append(out.Deliveries, ObjectStorageEventDelivery{
			TS:      time.UnixMilli(d.TsMs).UTC().Format("2006-01-02T15:04:05.000"),
			TSMs:    d.TsMs,
			EventID: d.EventID, DeliveryID: d.DeliveryID, EventType: d.EventType, BucketUUID: d.BucketUUID,
			BucketName: name, RuleUUID: d.RuleUUID, ObjectKey: d.ObjectKey, Attempt: d.Attempt,
			Status: strings.ToLower(d.Status), HTTPStatus: d.HTTPStatus, LatencyMs: d.LatencyMs, Error: d.Error,
		})
	}
	if n := len(out.Deliveries); n > 0 && n >= limit {
		last := out.Deliveries[n-1].TSMs
		out.NextBefore = &last
	}
	return out, nil
}
