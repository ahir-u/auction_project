package auctions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/payments"
)

const (
	testMerchant      = "TESTMERCHANT1"
	testProviderOrder = "TESTPAYPALORDER1"
	testCapture       = "TESTCAPTURE1"
)

type fakePayPal struct {
	mu                                  sync.Mutex
	order                               payments.ProviderOrder
	createKeys, captureKeys             []string
	afterCapture                        payments.ProviderOrder
	createGate, captureGate, lookupGate chan struct{}
	started                             chan string
	createError                         bool
	hideCapture                         bool
	captureError                        bool
}

func (*fakePayPal) MerchantID() string { return testMerchant }

func (p *fakePayPal) CreateCheckout(ctx context.Context, checkout payments.Checkout, key string) (payments.ProviderOrder, error) {
	p.mu.Lock()
	p.createKeys = append(p.createKeys, key)
	gate, started, fail := p.createGate, p.started, p.createError
	order := p.order
	if order.ID == "" {
		id := testProviderOrder
		if len(p.createKeys) > 1 && p.createKeys[0] != key {
			id = "TESTPAYPALORDER2"
		}
		order = newProviderOrder(checkout.OrderID, checkout.AmountCents, "PAYER_ACTION_REQUIRED", "", id)
		p.order = order
	}
	p.mu.Unlock()
	if err := waitProvider(ctx, gate, started, "create"); err != nil {
		return payments.ProviderOrder{}, err
	}
	if fail {
		return payments.ProviderOrder{}, errors.New("lost create response")
	}
	return order, nil
}

func (p *fakePayPal) CapturePayment(ctx context.Context, _, key string) (payments.ProviderOrder, error) {
	p.mu.Lock()
	p.captureKeys = append(p.captureKeys, key)
	gate, started, fail := p.captureGate, p.started, p.captureError
	p.order = p.afterCapture
	order := p.order
	p.mu.Unlock()
	if err := waitProvider(ctx, gate, started, "capture"); err != nil {
		return payments.ProviderOrder{}, err
	}
	if fail {
		return payments.ProviderOrder{}, errors.New("lost capture response")
	}
	return order, nil
}

func (p *fakePayPal) GetPaymentStatus(ctx context.Context, _ string) (payments.ProviderOrder, error) {
	p.mu.Lock()
	gate, started := p.lookupGate, p.started
	fail, order := p.hideCapture && len(p.captureKeys) > 0, p.order
	p.mu.Unlock()
	if err := waitProvider(ctx, gate, started, "lookup"); err != nil {
		return payments.ProviderOrder{}, err
	}
	if fail {
		return payments.ProviderOrder{}, errors.New("lost provider lookup")
	}
	return order, nil
}

func waitProvider(ctx context.Context, gate <-chan struct{}, started chan<- string, operation string) error {
	if gate == nil {
		return nil
	}
	started <- operation
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func newProviderOrder(orderID, amount int64, status, captureStatus, providerID string) payments.ProviderOrder {
	value := payments.Money{Currency: "USD", Value: payments.USDDecimal(amount)}
	unit := payments.PurchaseUnit{Reference: payments.Reference(orderID), Amount: value}
	unit.Payee.MerchantID = testMerchant
	if captureStatus != "" {
		final := true
		unit.Payments.Captures = []payments.Capture{{ID: testCapture, Status: captureStatus, Amount: value, Final: &final}}
	}
	order := payments.ProviderOrder{ID: providerID, Status: status, Intent: "CAPTURE", Units: []payments.PurchaseUnit{unit}}
	if status == "PAYER_ACTION_REQUIRED" {
		link := fmt.Sprintf(`[{"href":"https://www.sandbox.paypal.com/checkoutnow?token=%s","rel":"payer-action","method":"GET"}]`, providerID)
		_ = json.Unmarshal([]byte(link), &order.Links)
	}
	return order
}

func (p *fakePayPal) approve(id, amount int64, afterStatus, captureStatus string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.order = newProviderOrder(id, amount, "APPROVED", "", testProviderOrder)
	p.afterCapture = newProviderOrder(id, amount, afterStatus, captureStatus, testProviderOrder)
}

func paymentLot(t *testing.T, f *fixture, seller string, buyerID int64) (sellerAuction, int64) {
	t.Helper()
	auction := f.draft(seller, f.listing(seller, "Ivory dice set", "dice").ID, 2500)
	f.openWithRemainingTime(auction.ID, 0)
	f.addBid(auction.ID, buyerID, 2500)
	f.exec("UPDATE auctions SET current_highest_bid_id = (SELECT id FROM bids WHERE auction_id = $1) WHERE id = $1", auction.ID)
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("finalize payment fixture: changed=%v error=%v", changed, err)
	}
	var orderID int64
	if err := f.db.QueryRow(t.Context(), "SELECT id FROM orders WHERE auction_id = $1", auction.ID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	return auction, orderID
}

func orderPath(id int64) string { return "/api/orders/" + httpapi.IDString(id) }

func (f *fixture) paymentRequest(actor string, expected, id int64, action, token string) *httptest.ResponseRecorder {
	body := []byte("{}")
	if action == "capture" {
		body, _ = json.Marshal(map[string]string{"token": token})
	}
	req := httptest.NewRequest("POST", orderPath(id)+"/"+action, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Expected-Account", httpapi.IDString(expected))
	if cookie := f.cookies[actor]; cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.site.ServeHTTP(res, req)
	return res
}

func (f *fixture) clearPaymentCooldown(id int64) {
	f.exec(`UPDATE payments SET retry_after = created_at
		WHERE order_id = $1 AND status IN ('creating', 'approval_required', 'capture_uncertain', 'capture_pending')`, id)
}

func assertOrderState(t *testing.T, f *fixture, id int64, order, listing, payment string, eventCount, noticeCount int) {
	t.Helper()
	var gotOrder, gotListing, gotPayment string
	var events, notices int
	var timestamps bool
	err := f.db.QueryRow(t.Context(), `
		SELECT o.status, l.sale_state, COALESCE(p.status, 'none'),
			(SELECT count(*) FROM auction_events WHERE auction_id = a.id AND event_type = 'payment_completed'),
			(SELECT count(*) FROM notifications WHERE event_type IN ('payment_completed', 'seller_payment_received')
				AND payload->>'order_id' = o.id::text),
			CASE WHEN o.status = 'paid' THEN o.paid_at IS NOT NULL AND o.paid_at = p.completed_at
				AND p.provider_capture_id IS NOT NULL ELSE o.paid_at IS NULL END
		FROM orders o JOIN auctions a ON a.id = o.auction_id JOIN listings l ON l.id = a.listing_id
		LEFT JOIN LATERAL (SELECT * FROM payments WHERE order_id = o.id ORDER BY id DESC LIMIT 1) p ON true
		WHERE o.id = $1`, id).Scan(&gotOrder, &gotListing, &gotPayment, &events, &notices, &timestamps)
	if err != nil || gotOrder != order || gotListing != listing || gotPayment != payment ||
		events != eventCount || notices != noticeCount || !timestamps {
		t.Fatalf("order/listing/payment = %s/%s/%s, events=%d notices=%d timestamps=%v, err=%v",
			gotOrder, gotListing, gotPayment, events, notices, timestamps, err)
	}
}

func TestPrivateOrdersAndPaymentAccountChecks(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	owner := f.register("owner", "seller")
	author := f.register("author", "seller")
	colleague := f.register("colleague", "seller")
	f.register("outsider", "seller")
	f.exec("UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id IN ($2,$3)",
		owner.Seller.StorefrontID, author.ID, colleague.ID)
	winner := f.verifiedBuyer("winner")
	loser := f.verifiedBuyer("loser")
	_, orderID := paymentLot(t, f, "author", winner.ID)
	_, another := paymentLot(t, f, "owner", winner.ID)

	for _, actor := range []string{"winner", "owner", "author"} {
		res := f.request(actor, "GET", orderPath(orderID), nil, 200)
		data := decode[map[string]any](t, res)
		if res.Header().Get("Cache-Control") != "no-store" || data["listing_title"] != "Ivory dice set" ||
			data["amount_cents"] != float64(2500) || data["payment_status"] != "not_started" ||
			data["buyer_id"] != nil || data["provider_order_id"] != nil {
			t.Fatalf("invalid private order: %s", res.Body)
		}
	}
	for _, actor := range []string{"loser", "colleague", "outsider"} {
		f.request(actor, "GET", orderPath(orderID), nil, 404)
	}
	f.request("author", "GET", orderPath(another), nil, 404)
	f.request("", "GET", orderPath(orderID), nil, 401)

	type orderPage struct {
		Orders     []struct{ ID string }
		NextCursor *string `json:"next_cursor"`
	}
	first := decode[orderPage](t, f.request("winner", "GET", "/api/buyer/orders?limit=1", nil, 200))
	if len(first.Orders) != 1 || first.Orders[0].ID != httpapi.IDString(another) || first.NextCursor == nil {
		t.Fatalf("invalid first page: %+v", first)
	}
	next := decode[orderPage](t, f.request("winner", "GET", "/api/buyer/orders?limit=1&cursor="+*first.NextCursor, nil, 200))
	if len(next.Orders) != 1 || next.Orders[0].ID != httpapi.IDString(orderID) || next.NextCursor != nil {
		t.Fatalf("invalid next page: %+v", next)
	}
	seller := decode[orderPage](t, f.request("author", "GET", "/api/seller/orders", nil, 200))
	if len(seller.Orders) != 1 || seller.Orders[0].ID != httpapi.IDString(orderID) {
		t.Fatalf("invalid seller page: %+v", seller)
	}

	checkStatus(t, f.paymentRequest("loser", winner.ID, orderID, "checkout", ""), 409)
	checkStatus(t, f.paymentRequest("loser", loser.ID, orderID, "checkout", ""), 404)
	checkStatus(t, f.paymentRequest("owner", owner.ID, orderID, "checkout", ""), 403)
	checkStatus(t, f.paymentRequest("", winner.ID, orderID, "checkout", ""), 401)
	checkStatus(t, f.paymentRequest("winner", winner.ID, orderID, "capture", testProviderOrder), 409)
	f.request("winner", "GET", orderPath(orderID)+"/capture", nil, 405)

	req := httptest.NewRequest("POST", orderPath(orderID)+"/checkout", bytes.NewBufferString("{}"))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Expected-Account", httpapi.IDString(winner.ID))
	req.AddCookie(f.cookies["winner"])
	res := httptest.NewRecorder()
	f.site.ServeHTTP(res, req)
	checkStatus(t, res, 403)

	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("winner", "GET", orderPath(orderID), nil, 200)
	f.request("owner", "GET", orderPath(orderID), nil, 200)
	f.request("author", "GET", orderPath(orderID), nil, 200)
	f.exec("UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", author.ID)
	f.request("author", "GET", orderPath(orderID), nil, 404)
	assertOrderState(t, f, orderID, "awaiting_payment", "reserved", "none", 0, 0)
}

func TestCheckoutAndCaptureSerializeAcrossTabs(t *testing.T) {
	provider := &fakePayPal{createGate: make(chan struct{}), started: make(chan string, 2)}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- f.paymentRequest("buyer", buyer.ID, id, "checkout", "") }()
	waitForProviderStep(t, provider.started, "create")
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "creating", 0, 0)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 409)
	close(provider.createGate)
	initial := <-first
	checkStatus(t, initial, 200)
	approval := decode[payments.Result](t, initial).ApprovalURL
	f.clearPaymentCooldown(id)
	repeat := f.paymentRequest("buyer", buyer.ID, id, "checkout", "")
	checkStatus(t, repeat, 200)
	if approval == "" || decode[payments.Result](t, repeat).ApprovalURL != approval || len(provider.createKeys) != 1 {
		t.Fatal("resuming checkout must reuse the existing provider order")
	}

	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", "OTHERORDER"), 409)
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	provider.captureGate = make(chan struct{})
	go func() { first <- f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder) }()
	waitForProviderStep(t, provider.started, "capture")
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "capture_uncertain", 0, 0)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 409)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 409)
	close(provider.captureGate)
	checkStatus(t, <-first, 200)
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 200)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 200)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", "OTHERORDER"), 409)
	if len(provider.captureKeys) != 1 {
		t.Fatalf("provider captures = %d", len(provider.captureKeys))
	}
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
}

func waitForProviderStep(t *testing.T, started <-chan string, want string) {
	t.Helper()
	select {
	case step := <-started:
		if step != want {
			t.Fatalf("provider step %s, want %s", step, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("provider did not reach %s", want)
	}
}

func TestLostCreateResponseReusesKeyAndExpiresSafely(t *testing.T) {
	provider := &fakePayPal{createError: true}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 202)
	f.clearPaymentCooldown(id)
	provider.createError = false
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	if len(provider.createKeys) != 2 || provider.createKeys[0] != provider.createKeys[1] {
		t.Fatalf("provider request IDs were not reused")
	}

	_, old := paymentLot(t, f, "owner", buyer.ID)
	f.exec(`INSERT INTO payments (order_id, provider, merchant_id, create_request_id, capture_request_id,
		create_retry_until, retry_after, amount_cents, currency_code, status, created_at, updated_at)
		VALUES ($1, 'paypal', $2, gen_random_uuid(), gen_random_uuid(), now()-interval '1 hour',
			now()-interval '2 hours', 2500, 'USD', 'creating', now()-interval '7 hours', now()-interval '7 hours')`, old, testMerchant)
	errorCode(t, f.paymentRequest("buyer", buyer.ID, old, "checkout", ""), "payment_review_required")
	if len(provider.createKeys) != 2 {
		t.Fatal("expired unresolved create was reissued")
	}
}

func TestCaptureFailureAndPendingStates(t *testing.T) {
	for _, tc := range []struct {
		providerStatus, localStatus string
		httpStatus                  int
	}{
		{"PENDING", "capture_pending", 202},
		{"DECLINED", "failed", 200},
		{"FAILED", "failed", 200},
		{"REFUNDED", "capture_uncertain", 202},
		{"", "capture_uncertain", 202},
	} {
		t.Run("capture_"+tc.providerStatus, func(t *testing.T) {
			provider := &fakePayPal{}
			f := newFixtureWithPayments(t, provider)
			f.register("owner", "seller")
			buyer := f.verifiedBuyer("buyer")
			_, id := paymentLot(t, f, "owner", buyer.ID)
			checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
			f.clearPaymentCooldown(id)
			provider.approve(id, 2500, "COMPLETED", tc.providerStatus)
			checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), tc.httpStatus)
			assertOrderState(t, f, id, "awaiting_payment", "reserved", tc.localStatus, 0, 0)
			if tc.localStatus == "failed" {
				provider.order = payments.ProviderOrder{}
				checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
				if len(provider.createKeys) != 2 || provider.createKeys[0] == provider.createKeys[1] {
					t.Fatal("terminal failure did not allow a fresh request id")
				}
				return
			}
			f.clearPaymentCooldown(id)
			checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
			if len(provider.captureKeys) != 1 {
				t.Fatal("unresolved payment issued a duplicate provider capture")
			}
		})
	}
}

func TestCaptureResponseLostAndWorkerRecoversAfterRestart(t *testing.T) {
	provider := &fakePayPal{captureError: true, hideCapture: true}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "capture_uncertain", 0, 0)

	f.exec("UPDATE payments SET next_check_at = created_at, retry_after = created_at WHERE order_id = $1", id)
	provider.hideCapture = false
	worker := payments.New(f.db, provider)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		worker.RunReconciliation(ctx)
	}()
	deadline := time.Now().Add(4 * time.Second)
	for {
		var paid bool
		if err := f.db.QueryRow(t.Context(), "SELECT status = 'paid' FROM orders WHERE id = $1", id).Scan(&paid); err != nil {
			t.Fatal(err)
		}
		if paid || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("reconciliation worker did not stop")
	}
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 200)
	if len(provider.captureKeys) != 1 {
		t.Fatal("the worker issued a capture")
	}
}

func TestCaptureConfirmationRollsBackAndReconciles(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	f.exec("ALTER TABLE notifications ADD CONSTRAINT reject_payment CHECK (event_type <> 'payment_completed')")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 500)
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "capture_uncertain", 0, 0)
	f.exec("ALTER TABLE notifications DROP CONSTRAINT reject_payment")
	f.clearPaymentCooldown(id)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 200)
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
	var result int64
	if err := f.db.QueryRow(t.Context(), "SELECT final_price_cents FROM auction_results WHERE auction_id = $1", auction.ID).Scan(&result); err != nil || result != 2500 {
		t.Fatalf("auction result changed: price=%d err=%v", result, err)
	}
	if len(provider.captureKeys) != 1 {
		t.Fatal("reconciliation must retrieve the prior capture")
	}
}

func TestCaptureIntentDoesNotStartWindowUntilApproval(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	f.clearPaymentCooldown(id)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
	var untouched bool
	err := f.db.QueryRow(t.Context(), `SELECT capture_started_at IS NOT NULL AND capture_retry_until IS NULL
		FROM payments WHERE order_id = $1`, id).Scan(&untouched)
	if err != nil || !untouched || len(provider.captureKeys) != 0 {
		t.Fatalf("unapproved capture consumed the POST window: %v", err)
	}
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 200)
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
}

func TestCaptureRetriesUseStableRequestID(t *testing.T) {
	provider := &fakePayPal{captureError: true}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "APPROVED", "")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "capture_uncertain", 0, 0)

	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 200)
	if len(provider.captureKeys) != 2 || provider.captureKeys[0] != provider.captureKeys[1] {
		t.Fatalf("recovered capture did not reuse the original key")
	}
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
}

func TestExpiredCaptureCanOnlyReconcile(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	f.exec(`INSERT INTO payments (order_id, provider, merchant_id, provider_order_id, create_request_id, capture_request_id,
		create_retry_until, capture_started_at, capture_retry_until, retry_after, next_check_at, amount_cents,
		currency_code, status, created_at, updated_at)
		VALUES ($1, 'paypal', $2, $3, gen_random_uuid(), gen_random_uuid(), now()-interval '2 hours',
			now()-interval '7 hours', now()-interval '1 hour', now()-interval '1 hour', now()-interval '1 hour',
			2500, 'USD', 'capture_uncertain', now()-interval '8 hours', now()-interval '7 hours')`, id, testMerchant, testProviderOrder)
	provider.approve(id, 2500, "APPROVED", "")
	order := decode[map[string]any](t, f.request("buyer", "GET", orderPath(id), nil, 200))
	if order["payment_availability"] != "manual_review" {
		t.Fatalf("expired capture availability = %v", order["payment_availability"])
	}
	resp := f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder)
	checkStatus(t, resp, 409)
	errorCode(t, resp, "payment_review_required")
	if len(provider.captureKeys) != 0 {
		t.Fatal("expired attempt issued another capture")
	}

	f.clearPaymentCooldown(id)
	provider.order = newProviderOrder(id, 2500, "COMPLETED", "COMPLETED", testProviderOrder)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 200)
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
}

func TestReconciliationWorkerCancelsInFlightLookup(t *testing.T) {
	provider := &fakePayPal{captureError: true, hideCapture: true}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	f.clearPaymentCooldown(id)
	provider.approve(id, 2500, "COMPLETED", "COMPLETED")
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
	f.exec("UPDATE payments SET next_check_at = created_at, retry_after = created_at WHERE order_id = $1", id)
	provider.lookupGate, provider.started = make(chan struct{}), make(chan string, 1)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		payments.New(f.db, provider).RunReconciliation(ctx)
	}()
	waitForProviderStep(t, provider.started, "lookup")
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not cancel and release its advisory lock")
	}
	f.clearPaymentCooldown(id)
	provider.lookupGate, provider.hideCapture = nil, false
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "reconcile", ""), 200)
	assertOrderState(t, f, id, "paid", "sold", "completed", 1, 2)
}

func TestLegacyOrdersKeepPriceWithCheckoutDisabled(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.shortAuction(0)
	const amount = 1_005_000
	f.addBid(auction.ID, buyer.ID, amount)
	f.exec("UPDATE auctions SET current_highest_bid_id = (SELECT id FROM bids WHERE auction_id = $1) WHERE id = $1", auction.ID)
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("legacy finalization: changed=%t, err=%v", changed, err)
	}
	var id int64
	if err := f.db.QueryRow(t.Context(), "SELECT id FROM orders WHERE auction_id = $1", auction.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	order := decode[map[string]any](t, f.request("buyer", "GET", orderPath(id), nil, 200))
	if order["amount_cents"] != float64(amount) || order["payment_availability"] != "over_limit" {
		t.Fatalf("legacy order changed: %+v", order)
	}
	res := f.paymentRequest("buyer", buyer.ID, id, "checkout", "")
	checkStatus(t, res, 409)
	errorCode(t, res, "payment_limit_exceeded")
	assertOrderState(t, f, id, "awaiting_payment", "reserved", "none", 0, 0)
}

func TestCaptureRejectsUnexpectedProviderPurchaseBeforePosting(t *testing.T) {
	provider := &fakePayPal{}
	f := newFixtureWithPayments(t, provider)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	_, id := paymentLot(t, f, "owner", buyer.ID)
	checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "checkout", ""), 200)
	for _, mismatch := range []func(*payments.ProviderOrder){
		func(order *payments.ProviderOrder) { order.Units[0].Payee.MerchantID = "WRONGMERCHANT" },
		func(order *payments.ProviderOrder) { order.Units[0].Amount.Value = "25.01" },
		func(order *payments.ProviderOrder) { order.Units[0].Amount.Currency = "CAD" },
		func(order *payments.ProviderOrder) { order.Units[0].Reference = "midas-order-999" },
		func(order *payments.ProviderOrder) { order.ID = "OTHERPROVIDERORDER" },
	} {
		f.clearPaymentCooldown(id)
		provider.approve(id, 2500, "COMPLETED", "COMPLETED")
		mismatch(&provider.order)
		checkStatus(t, f.paymentRequest("buyer", buyer.ID, id, "capture", testProviderOrder), 202)
		assertOrderState(t, f, id, "awaiting_payment", "reserved", "capture_uncertain", 0, 0)
	}
	if len(provider.captureKeys) != 0 {
		t.Fatal("an unverified provider purchase reached the capture POST")
	}
}
