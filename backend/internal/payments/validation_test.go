package payments

import "testing"

func TestVerifiedCapture(t *testing.T) {
	expected := Checkout{OrderID: 9, AmountCents: 2505, Currency: "USD", MerchantID: "TESTMERCHANT1"}
	const id = "PAYPALORDER01"

	for _, tc := range []struct {
		name   string
		change func(*ProviderOrder, *PurchaseUnit, *Capture)
		want   string
	}{
		{"completed", func(*ProviderOrder, *PurchaseUnit, *Capture) {}, "completed"},
		{"wrong order", func(o *ProviderOrder, _ *PurchaseUnit, _ *Capture) { o.ID = "DIFFERENT" }, ""},
		{"wrong reference", func(_ *ProviderOrder, u *PurchaseUnit, _ *Capture) { u.Reference = "other" }, ""},
		{"wrong payee", func(_ *ProviderOrder, u *PurchaseUnit, _ *Capture) { u.Payee.MerchantID = "OTHER" }, ""},
		{"wrong order amount", func(_ *ProviderOrder, u *PurchaseUnit, _ *Capture) { u.Amount.Value = "25.04" }, ""},
		{"wrong capture amount", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Amount.Value = "25.04" }, ""},
		{"wrong gross amount", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Receivable.Gross = Money{"USD", "25.08"} }, ""},
		{"wrong currency", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Amount.Currency = "EUR" }, ""},
		{"fractions of a cent", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Amount.Value = "25.050" }, ""},
		{"scientific notation", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Amount.Value = "2.505e1" }, ""},
		{"invalid capture ID", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.ID = "../AB" }, ""},
		{"multiple captures", func(_ *ProviderOrder, u *PurchaseUnit, c *Capture) {
			u.Payments.Captures = append(u.Payments.Captures, *c)
		}, ""},
		{"partial capture", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { *c.Final = false }, ""},
		{"missing final capture", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Final = nil }, ""},
		{"completed order only", func(_ *ProviderOrder, u *PurchaseUnit, _ *Capture) { u.Payments.Captures = nil }, ""},
		{"pending capture", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Status = "PENDING" }, "capture_pending"},
		{"declined capture", func(_ *ProviderOrder, _ *PurchaseUnit, c *Capture) { c.Status = "DECLINED" }, "failed"},
		{"declined but still approved", func(o *ProviderOrder, _ *PurchaseUnit, c *Capture) { o.Status, c.Status = "APPROVED", "DECLINED" }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			final := true
			money := Money{Currency: "USD", Value: "25.05"}
			unit := PurchaseUnit{Reference: Reference(9), Amount: money}
			unit.Payee.MerchantID = expected.MerchantID
			unit.Payments.Captures = []Capture{{ID: "CAPTURE01", Status: "COMPLETED", Amount: money, Final: &final}}
			order := ProviderOrder{ID: id, Intent: "CAPTURE", Status: "COMPLETED", Units: []PurchaseUnit{unit}}
			tc.change(&order, &order.Units[0], &order.Units[0].Payments.Captures[0])
			if got := observe(order, id, expected); got.status != tc.want {
				t.Fatalf("observation = %+v, want status %q", got, tc.want)
			}
		})
	}
}

func TestApprovalURL(t *testing.T) {
	const valid = "https://www.sandbox.paypal.com/checkoutnow?token=ABC123"
	if !validApprovalURL(valid, "ABC123") {
		t.Fatal("valid sandbox URL rejected")
	}
	for _, raw := range []string{
		"http://www.sandbox.paypal.com/checkoutnow?token=ABC123",
		"https://www.paypal.com/checkoutnow?token=ABC123",
		"https://www.sandbox.paypal.com.evil.test/checkoutnow?token=ABC123",
		"https://www.sandbox.paypal.com@evil.test/checkoutnow?token=ABC123",
		"https://www.sandbox.paypal.com:444/checkoutnow?token=ABC123",
		"https://www.sandbox.paypal.com/redirect?token=ABC123",
		valid + "&token=DIFFERENT",
		valid + "#fragment",
		"https://www.sandbox.paypal.com/checkoutnow?token=DIFFERENT",
	} {
		if validApprovalURL(raw, "ABC123") {
			t.Errorf("accepted %s", raw)
		}
	}
}
