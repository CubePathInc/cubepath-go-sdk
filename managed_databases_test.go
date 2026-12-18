package cubepath

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestManagedDatabaseCredentialsDecodeEndpoints(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"host":"k1.example","read_host":null,"port":9093,"username":"admin","password":"x","uri":"k1.example:9093","endpoints":[{"name":"bootstrap","role":"bootstrap","protocol":"kafka","host":"k1.example","port":9093,"tls":true},{"name":"broker-1","role":"broker","protocol":"kafka","host":"b1.example","port":9093,"tls":true}],"connection_options":{"security_protocol":"SASL_SSL","sasl_mechanism":"SCRAM-SHA-512"}}`, &rec)
	creds, err := c.ManagedDatabases.GetCredentials(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if creds.ReadHost != nil || len(creds.Endpoints) != 2 || creds.Endpoints[1].Role != "broker" || !creds.Endpoints[1].TLS || creds.Endpoints[0].Port != 9093 || creds.ConnectionOptions["sasl_mechanism"] != "SCRAM-SHA-512" {
		t.Fatalf("decoded %+v", creds)
	}
}

func TestManagedDatabaseEnginesDecode(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `[{"engine":"kafka","label":"Apache Kafka","versions":["4.0"],"default_version":"4.0","topology":"kraft","model":"leaderless","node_counts":[1,3],"default_port":9093,"endpoints":[{"name":"broker-<ordinal>","role":"broker","protocol":"kafka","port":9093,"tls":true}],"connection_options":{"security_protocol":"SASL_SSL"},"features":{"databases":false,"topics":true,"acls":true,"user_levels":null,"backups":true,"point_in_time":true,"point_in_time_precision":"5 minutes","restore_topics":true,"read_host":false,"failovers":false,"switchover":false,"allowed_cidrs":true,"schema_registry":true},"backup_retention":{"min":1,"max":25,"default":7},"config":{"num_partitions":{"type":"int","default":3,"min":1,"max":null,"max_from_plan":"vcpu","requires_restart":false,"description":"d"}},"object_types":["user","topic","acl"],"alert_metrics":["lag_max"]}]`, &rec)
	engines, err := c.ManagedDatabases.ListEngines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	e := engines[0]
	if e.Model != "leaderless" || len(e.NodeCounts) != 2 || !e.Features.Topics || e.Features.UserLevels != nil || *e.Features.PointInTimePrecision != "5 minutes" ||
		!e.Features.SchemaRegistry || e.BackupRetention.Max != 25 || *e.Config["num_partitions"].MaxFromPlan != "vcpu" || e.Endpoints[0].Name != "broker-<ordinal>" || e.ObjectTypes[2] != "acl" {
		t.Fatalf("decoded %+v", e)
	}
}

func TestManagedDatabaseDecodesNewFields(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"uuid":"m1","project_id":3,"name":"db","label":null,"engine":"kafka","version":"4.0","engine_version":"4.0.1","topology":"kraft","replicas":1,"status":"active","endpoint_host":"h","endpoint_port":9093,"plan":{"uuid":"p1","name":"kafka.small","engine":"kafka","cpu":2,"memory_gb":4,"storage_gb":60,"max_replicas":3,"price_per_hour":0.03,"limits":{"max_partitions":300,"producer_byte_rate":null},"versions":["4.0"]},"location":{"id":1,"location_name":"eu-bcn-1","description":"Barcelona"},"backup_enabled":true,"backup_schedule_cron":"0 3 * * *","backup_hour_utc":3,"backup_retention_days":7,"billing_type":"hourly","protected":false,"updated_at":"2026-12-01T10:00:00","allowed_cidrs":["203.0.113.0/24"],"allowed_cidr_lists":["l1"],"allowed_cidrs_effective":["198.51.100.0/24","203.0.113.0/24"],"restore_report":null,"read_host":null}`, &rec)
	db, err := c.ManagedDatabases.Get(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(db.AllowedCIDRLists) != 1 || db.AllowedCIDRLists[0] != "l1" || len(db.AllowedCIDRsEffective) != 2 {
		t.Fatalf("lists/effective not decoded: %+v %+v", db.AllowedCIDRLists, db.AllowedCIDRsEffective)
	}
	if len(db.AllowedCIDRs) != 1 || *db.EngineVersion != "4.0.1" || *db.BackupHourUTC != 3 || db.ReadHost != nil || db.RestoreReport != nil ||
		*db.Plan.Limits["max_partitions"] != 300 || db.Plan.Limits["producer_byte_rate"] != nil || db.Plan.Versions[0] != "4.0" {
		t.Fatalf("decoded %+v", db)
	}
}

func TestManagedDatabaseRestoreReportDecode(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"uuid":"m1","project_id":3,"name":"db","engine":"kafka","status":"active","restore_report":{"summary":"2 topics restored","topics":[{"name":"orders","records":120,"retention_ms_original":3600000,"retention_ms_final":86400000,"retention_extended":true,"gaps":[{"partition":0,"from_offset":10,"to_offset":19}]},{"name":"empty","records":null,"retention_ms_original":null,"retention_ms_final":null,"gaps":[]}],"warnings":["one topic had no data"]}}`, &rec)
	db, err := c.ManagedDatabases.Get(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	r := db.RestoreReport
	if r == nil || r.Summary != "2 topics restored" || len(r.Topics) != 2 || len(r.Warnings) != 1 {
		t.Fatalf("decoded %+v", r)
	}
	o := r.Topics[0]
	if o.Name != "orders" || *o.Records != 120 || *o.RetentionMsOriginal != 3600000 || *o.RetentionMsFinal != 86400000 || !o.RetentionExtended ||
		len(o.Gaps) != 1 || o.Gaps[0].Partition != 0 || o.Gaps[0].FromOffset != 10 || o.Gaps[0].ToOffset != 19 {
		t.Fatalf("decoded topic %+v", o)
	}
	if e := r.Topics[1]; e.Records != nil || e.RetentionMsFinal != nil || e.RetentionExtended {
		t.Fatalf("decoded empty topic %+v", e)
	}
}

func TestManagedDatabaseTopicsAndACLsDecode(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `[{"uuid":"t1","name":"orders","partitions":3,"replication_factor":1,"retention_ms":null,"retention_bytes":1048576,"cleanup_policy":"delete","max_message_bytes":null,"source":"external","status":"active","created_at":"2026-12-01T10:00:00","updated_at":null}]`, &rec)
	topics, err := c.ManagedDatabases.ListTopics(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if topics[0].RetentionMs != nil || *topics[0].RetentionBytes != 1048576 || topics[0].Source != "external" || topics[0].UpdatedAt != nil {
		t.Fatalf("decoded %+v", topics[0])
	}
	c = newTestClient(t, 200, `[{"uuid":"a1","user_uuid":"u1","role":"producer","topic_pattern_type":"literal","topic_pattern":"*","group_pattern_type":null,"group_pattern":null,"status":"pending","created_at":null,"updated_at":null}]`, &rec)
	acls, err := c.ManagedDatabases.ListACLs(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if acls[0].TopicPattern != "*" || acls[0].GroupPattern != nil || acls[0].Status != "pending" {
		t.Fatalf("decoded %+v", acls[0])
	}
}

func TestManagedDatabaseUserDecodesAccess(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `[{"uuid":"u1","username":"app","status":"active","access_level":"read","database_scope":["a","b"],"password_managed":false,"created_at":null}]`, &rec)
	users, err := c.ManagedDatabases.ListUsers(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if users[0].AccessLevel != "read" || len(users[0].DatabaseScope) != 2 || users[0].PasswordManaged {
		t.Fatalf("decoded %+v", users[0])
	}
}

func TestManagedDatabaseRequestValidation(t *testing.T) {
	ctx := context.Background()
	var rec recorded
	c := newTestClient(t, 200, `{}`, &rec)
	if _, err := c.ManagedDatabases.UpdateUser(ctx, "m1", "u1", &UpdateManagedDatabaseUserRequest{}); err == nil {
		t.Fatal("empty user update accepted")
	}
	if _, err := c.ManagedDatabases.UpdateTopic(ctx, "m1", "t1", &UpdateManagedDatabaseTopicRequest{ResetToDefault: []string{"partitions"}}); err == nil {
		t.Fatal("partitions reset accepted")
	}
	if _, err := c.ManagedDatabases.Restore(ctx, "m1", &RestoreManagedDatabaseRequest{}); err == nil {
		t.Fatal("restore without name accepted")
	}
	if rec.Method != "" {
		t.Fatalf("a request was sent: %+v", rec)
	}
}

func TestManagedDatabaseCredentialsSchemaRegistryURL(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"host":"k1.example","read_host":null,"port":9092,"username":"admin","password":"x","uri":"k1.example:9092","endpoints":[{"name":"bootstrap","role":"bootstrap","protocol":"kafka","host":"k1.example","port":9092,"tls":true},{"name":"schema-registry","role":"schema_registry","protocol":"https","host":"k1.example","port":8081,"tls":true}],"connection_options":{}}`, &rec)
	creds, err := c.ManagedDatabases.GetCredentials(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got := creds.SchemaRegistryURL(); got != "https://k1.example:8081" {
		t.Fatalf("schema registry url %q", got)
	}
	creds.Endpoints = creds.Endpoints[:1]
	if got := creds.SchemaRegistryURL(); got != "" {
		t.Fatalf("expected no schema registry url, got %q", got)
	}
}

func TestREADMEManagedDatabasesNamesEveryEngineAndKafkaCalls(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	for _, want := range []string{"Managed MySQL, PostgreSQL, Valkey, ClickHouse and Kafka", "ListTopics", "CreateTopic", "UpdateTopic", "DeleteTopic", "ListACLs", "CreateACL", "DeleteACL"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not mention %q", want)
		}
	}
}
