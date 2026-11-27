package paypal

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/ahir-u/auction_project/backend/internal/payments"
)

type localTransport func(*http.Request) (*http.Response, error)

func (f localTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func configEnvironment(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{
		"PAYMENT_PROVIDER": "paypal", "PAYPAL_ENVIRONMENT": "sandbox", "PAYPAL_CLIENT_ID": "test-client",
		"PAYPAL_CLIENT_SECRET": "test-secret", "PAYPAL_MERCHANT_ID": "TESTMERCHANT1",
		"APP_BASE_URL": "http://localhost:5173",
	} {
		t.Setenv(name, value)
	}
}

func TestConfiguration(t *testing.T) {
	configEnvironment(t)
	if _, err := FromEnvironment(false); err == nil {
		t.Fatal("accepted insecure origin without loopback opt-in")
	}
	if p, err := FromEnvironment(true); p == nil || err != nil {
		t.Fatalf("sandbox config: provider=%t err=%v", p != nil, err)
	}
	t.Setenv("PAYPAL_CLIENT_SECRET", "")
	if _, err := FromEnvironment(true); err == nil {
		t.Fatal("accepted partial config")
	}
	t.Setenv("PAYPAL_CLIENT_ID", "")
	t.Setenv("PAYPAL_MERCHANT_ID", "")
	if p, err := FromEnvironment(true); p != nil || err != nil {
		t.Fatalf("empty config should disable checkout: provider=%t err=%v", p != nil, err)
	}
	t.Setenv("PAYPAL_ENVIRONMENT", "live")
	if _, err := FromEnvironment(true); err == nil {
		t.Fatal("accepted a live configuration")
	}
}

func TestOrdersAndPaymentsV2Requests(t *testing.T) {
	configEnvironment(t)
	p, err := FromEnvironment(true)
	if err != nil {
		t.Fatal(err)
	}
	client := p.(*Client)
	tokenCalls, requestCalls := 0, 0
	client.http.Transport = localTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api-m.sandbox.paypal.com" || req.URL.Scheme != "https" {
			t.Fatalf("unexpected destination %s", req.URL)
		}
		body := ""
		switch req.URL.Path {
		case "/v1/oauth2/token":
			tokenCalls++
			id, secret, ok := req.BasicAuth()
			if req.Method != "POST" || id != "test-client" || secret != "test-secret" || !ok {
				t.Fatal("invalid OAuth request")
			}
			body = `{"access_token":"transient-test-token","token_type":"Bearer","expires_in":3600}`
		case "/v2/checkout/orders":
			requestCalls++
			if req.Method != "POST" || req.Header.Get("PayPal-Request-Id") != "create-uuid" {
				t.Fatal("create request omitted idempotency")
			}
			var input struct {
				Intent string
				Units  []payments.PurchaseUnit `json:"purchase_units"`
				Source struct {
					PayPal struct {
						Context map[string]string `json:"experience_context"`
					}
				} `json:"payment_source"`
			}
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			experience := input.Source.PayPal.Context
			if input.Intent != "CAPTURE" || len(input.Units) != 1 || input.Units[0].Amount.Value != "25.05" ||
				input.Units[0].Reference != "midas-order-42" || input.Units[0].Payee.MerchantID != "TESTMERCHANT1" ||
				experience["return_url"] != "http://localhost:5173/buyer/orders/42/checkout" ||
				experience["cancel_url"] != "http://localhost:5173/buyer/orders/42/checkout?cancelled=1" {
				t.Fatalf("invalid checkout payload: %+v", input)
			}
			body = `{"id":"TESTORDER01","status":"PAYER_ACTION_REQUIRED"}`
		case "/v2/checkout/orders/TESTORDER01/capture":
			requestCalls++
			if req.Method != "POST" || req.Header.Get("PayPal-Request-Id") != "capture-uuid" {
				t.Fatal("capture request omitted idempotency")
			}
			body = `{"id":"TESTORDER01","status":"COMPLETED"}`
		case "/v2/checkout/orders/TESTORDER01":
			requestCalls++
			body = `{"id":"TESTORDER01","intent":"CAPTURE","status":"COMPLETED",
				"purchase_units":[{"payments":{"captures":[{"id":"TESTCAPTURE01","status":"COMPLETED"}]}}]}`
		case "/v2/payments/captures/TESTCAPTURE01":
			requestCalls++
			body = `{"id":"TESTCAPTURE01","status":"COMPLETED","final_capture":true,"amount":{"currency_code":"USD","value":"25.05"},
				"supplementary_data":{"related_ids":{"order_id":"TESTORDER01"}}}`
		default:
			t.Fatalf("unexpected resource %s", req.URL.Path)
		}
		if req.URL.Path != "/v1/oauth2/token" && req.Header.Get("Authorization") != "Bearer transient-test-token" {
			t.Fatal("provider request missing bearer authentication")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})

	order, err := client.CreateCheckout(t.Context(), payments.Checkout{
		OrderID: 42, AmountCents: 2505, Currency: "USD", MerchantID: "TESTMERCHANT1",
	}, "create-uuid")
	if err != nil || order.ID != "TESTORDER01" {
		t.Fatalf("create order status: %s %v", order.ID, err)
	}
	if _, err := client.CapturePayment(t.Context(), order.ID, "capture-uuid"); err != nil {
		t.Fatal(err)
	}
	result, err := client.GetPaymentStatus(t.Context(), order.ID)
	if err != nil || result.Units[0].Payments.Captures[0].Amount.Value != "25.05" {
		t.Fatalf("capture detail fallback failed: %v", err)
	}
	if tokenCalls != 1 || requestCalls != 4 {
		t.Fatalf("OAuth requests=%d API requests=%d", tokenCalls, requestCalls)
	}
}

func TestFundingFailureIsSanitized(t *testing.T) {
	client := Client{http: &http.Client{Transport: localTransport(func(*http.Request) (*http.Response, error) {
		body := `{"message":"provider private response","details":[{"issue":"INSTRUMENT_DECLINED"}]}`
		return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}}
	request, err := http.NewRequestWithContext(t.Context(), "POST", sandboxAPI+"/v2/checkout/orders/ORDER1/capture", nil)
	if err != nil {
		t.Fatal(err)
	}
	var output payments.ProviderOrder
	if status, err := client.do(request, &output); status != 422 || !errors.Is(err, payments.ErrFundingDeclined) {
		t.Fatalf("payment funding failure was not normalized: %d %v", status, err)
	}
}
