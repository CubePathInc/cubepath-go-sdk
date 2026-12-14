package cubepath

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

type deployCall struct {
	key    string
	hasKey bool
	body   map[string]interface{}
}

func deployClient(t *testing.T, status int, response string, call *deployCall) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call.key = r.Header.Get("Idempotency-Key")
		_, call.hasKey = r.Header["Idempotency-Key"]
		b, _ := io.ReadAll(r.Body)
		call.body = nil
		_ = json.Unmarshal(b, &call.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	c, err := NewClient("token", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBaremetalListModelsParsesPrices(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"locations":[{"location_name":"us-mia-1","models":[{"model_name":"c1.metal","price":100,"setup":10,"discount_value":0,"discount_type":"fixed","prices":[{"period":"monthly","months":1,"price":100,"setup_fee":10,"monthly_equivalent":100,"discount_percent":0},{"period":"yearly","months":12,"price":1080,"setup_fee":10,"monthly_equivalent":90,"discount_percent":10}]}]}]}`, &rec)
	locs, err := c.Baremetal.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := locs[0].Models[0].Prices
	if len(p) != 2 || p[1].Period != BaremetalPeriodYearly || p[1].Months != 12 || p[1].Price != 1080 || p[1].MonthlyEquivalent != 90 || p[1].DiscountPercent != 10 || p[0].SetupFee != 10 {
		t.Fatalf("prices %+v", p)
	}
}

func TestPricingParsesBaremetalPrices(t *testing.T) {
	var rec recorded
	c := newTestClient(t, 200, `{"baremetal":{"locations":[{"location_name":"x","baremetal_models":[{"model_name":"m","prices":[{"period":"quarterly","months":3,"price":285,"setup_fee":0,"monthly_equivalent":95,"discount_percent":5}]}]}]}}`, &rec)
	p, err := c.Pricing.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := p.Baremetal.Locations[0].BaremetalModels[0].Prices
	if len(got) != 1 || got[0].Period != "quarterly" || got[0].DiscountPercent != 5 {
		t.Fatalf("prices %+v", got)
	}
}

func TestBaremetalDeployCardBody(t *testing.T) {
	var call deployCall
	c := deployClient(t, 200, `{"task_id":"77","message":"ok"}`, &call)
	task, err := c.Baremetal.Deploy(context.Background(), 5, &CreateBaremetalRequest{ModelName: "m", LocationName: "l", Hostname: "h", Password: "p", BillingPeriod: BaremetalPeriodYearly})
	if err != nil {
		t.Fatal(err)
	}
	if call.body["billing_period"] != "yearly" {
		t.Fatalf("body %v", call.body)
	}
	if _, ok := call.body["payment_method"]; ok || call.hasKey {
		t.Fatalf("card order must not send payment_method or key: %v %v", call.body, call.hasKey)
	}
	if _, ok := call.body["IdempotencyKey"]; ok {
		t.Fatal("key leaked into body")
	}
	if task.TaskID != "77" {
		t.Fatalf("task %+v", task)
	}
}

const bankAnswer = `{"detail":"Order received","status":"awaiting_payment","payment_method":"bank_transfer","task_id":1234,"hostname":"h","model":"m","location":"l","billing_period":"quarterly","period_months":3,"setup_fee":10,"period_price":285,"monthly_price":100,"addons_period":0,"addons_setup":0,"total":295,"currency":"USD","invoice_number":"INV-1","due_date":"2026-12-17","bank_info":{"iban":"ES00"}}`

func TestBaremetalDeployBankTransferGivenKey(t *testing.T) {
	var call deployCall
	c := deployClient(t, 200, bankAnswer, &call)
	task, err := c.Baremetal.Deploy(context.Background(), 5, &CreateBaremetalRequest{ModelName: "m", LocationName: "l", Hostname: "h", Password: "p",
		BillingPeriod: BaremetalPeriodQuarterly, PaymentMethod: BaremetalPaymentBankTransfer, IdempotencyKey: "my-key"})
	if err != nil {
		t.Fatal(err)
	}
	if call.key != "my-key" || call.body["payment_method"] != "bank_transfer" || call.body["billing_period"] != "quarterly" {
		t.Fatalf("call %+v", call)
	}
	if task.Status != "awaiting_payment" || task.TaskID != "1234" || task.InvoiceNumber != "INV-1" || task.DueDate != "2026-12-17" ||
		task.Total != 295 || task.Currency != "USD" || task.PeriodMonths != 3 || task.PeriodPrice != 285 || task.MonthlyPrice != 100 ||
		task.SetupFee != 10 || task.Hostname != "h" || task.Model != "m" || task.Location != "l" || task.BankInfo["iban"] != "ES00" {
		t.Fatalf("answer %+v", task)
	}
}

func TestBaremetalDeployBankTransferGeneratedKey(t *testing.T) {
	var call deployCall
	c := deployClient(t, 200, bankAnswer, &call)
	req := &CreateBaremetalRequest{ModelName: "m", LocationName: "l", Hostname: "h", Password: "p", PaymentMethod: BaremetalPaymentBankTransfer}
	if _, err := c.Baremetal.Deploy(context.Background(), 5, req); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(call.key) {
		t.Fatalf("generated key %q", call.key)
	}
	first := call.key
	if _, err := c.Baremetal.Deploy(context.Background(), 5, req); err != nil {
		t.Fatal(err)
	}
	if call.key == first {
		t.Fatal("each call must generate its own key")
	}
}

func TestBaremetalDeployCardWithGivenKey(t *testing.T) {
	var call deployCall
	c := deployClient(t, 200, `{"task_id":"1"}`, &call)
	if _, err := c.Baremetal.Deploy(context.Background(), 5, &CreateBaremetalRequest{ModelName: "m", IdempotencyKey: "k1"}); err != nil {
		t.Fatal(err)
	}
	if call.key != "k1" {
		t.Fatalf("key %q", call.key)
	}
}
