package payments

import (
	"context"
	"errors"
	"regexp"
)

var ErrFundingDeclined = errors.New("provider declined the funding source")

type Checkout struct {
	OrderID     int64
	AmountCents int64
	Currency    string
	MerchantID  string
}

type Provider interface {
	MerchantID() string
	CreateCheckout(context.Context, Checkout, string) (ProviderOrder, error)
	CapturePayment(context.Context, string, string) (ProviderOrder, error)
	GetPaymentStatus(context.Context, string) (ProviderOrder, error)
}

type Money struct {
	Currency string `json:"currency_code"`
	Value    string `json:"value"`
}

type Capture struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Amount     Money  `json:"amount"`
	Final      *bool  `json:"final_capture"`
	Receivable struct {
		Gross Money `json:"gross_amount"`
	} `json:"seller_receivable_breakdown"`
}

type PurchaseUnit struct {
	Reference string `json:"reference_id"`
	Amount    Money  `json:"amount"`
	Payee     struct {
		MerchantID string `json:"merchant_id"`
	} `json:"payee"`
	Payments struct {
		Captures       []Capture  `json:"captures"`
		Authorizations []struct{} `json:"authorizations"`
	} `json:"payments"`
}

type ProviderOrder struct {
	ID     string         `json:"id"`
	Status string         `json:"status"`
	Intent string         `json:"intent"`
	Units  []PurchaseUnit `json:"purchase_units"`
	Links  []struct {
		Relation string `json:"rel"`
		URL      string `json:"href"`
		Method   string `json:"method"`
	} `json:"links"`
}

var providerIDPattern = regexp.MustCompile(`^[A-Z0-9]{1,36}$`)

func ValidProviderID(id string) bool { return providerIDPattern.MatchString(id) }
