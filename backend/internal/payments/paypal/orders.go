package paypal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/ahir-u/auction_project/backend/internal/payments"
)

const ordersResource = "/v2/checkout/orders"

func (c *Client) checkoutURL(orderID int64, cancelled bool) string {
	link := *c.appOrigin
	link.Path = "/buyer/orders/" + strconv.FormatInt(orderID, 10) + "/checkout"
	if cancelled {
		link.RawQuery = url.Values{"cancelled": {"1"}}.Encode()
	}
	return link.String()
}

func (c *Client) CreateCheckout(ctx context.Context, checkout payments.Checkout, requestID string) (payments.ProviderOrder, error) {
	var order payments.ProviderOrder
	if checkout.MerchantID != c.merchantID || checkout.Currency != "USD" || checkout.OrderID < 1 || checkout.AmountCents < 1 {
		return order, unavailable
	}
	body, err := json.Marshal(map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []any{map[string]any{
			"reference_id": payments.Reference(checkout.OrderID),
			"amount":       payments.Money{Currency: checkout.Currency, Value: payments.USDDecimal(checkout.AmountCents)},
			"payee":        map[string]string{"merchant_id": checkout.MerchantID},
		}},
		"payment_source": map[string]any{"paypal": map[string]any{"experience_context": map[string]string{
			"shipping_preference": "NO_SHIPPING",
			"user_action":         "PAY_NOW",
			"return_url":          c.checkoutURL(checkout.OrderID, false),
			"cancel_url":          c.checkoutURL(checkout.OrderID, true),
		}}},
	})
	if err != nil {
		return order, unavailable
	}
	err = c.request(ctx, http.MethodPost, ordersResource, requestID, body, &order)
	return order, err
}

func (c *Client) CapturePayment(ctx context.Context, id, requestID string) (payments.ProviderOrder, error) {
	var order payments.ProviderOrder
	if !payments.ValidProviderID(id) {
		return order, unavailable
	}
	err := c.request(ctx, http.MethodPost, ordersResource+"/"+id+"/capture", requestID, []byte("{}"), &order)
	return order, err
}

func (c *Client) GetPaymentStatus(ctx context.Context, id string) (payments.ProviderOrder, error) {
	var order payments.ProviderOrder
	if !payments.ValidProviderID(id) {
		return order, unavailable
	}
	if err := c.request(ctx, http.MethodGet, ordersResource+"/"+id, "", nil, &order); err != nil {
		return order, err
	}
	if order.ID == id && len(order.Units) == 1 && len(order.Units[0].Payments.Captures) == 1 {
		capture := &order.Units[0].Payments.Captures[0]
		if payments.ValidProviderID(capture.ID) && (capture.Final == nil || capture.Amount == (payments.Money{}) || capture.Status == "") {
			if err := c.completeCaptureDetails(ctx, id, capture); err != nil {
				return order, err
			}
		}
	}
	return order, nil
}

func (c *Client) completeCaptureDetails(ctx context.Context, orderID string, capture *payments.Capture) error {
	var details struct {
		payments.Capture
		Supplementary struct {
			Related struct {
				OrderID string `json:"order_id"`
			} `json:"related_ids"`
		} `json:"supplementary_data"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/payments/captures/"+capture.ID, "", nil, &details); err != nil {
		return err
	}
	related := details.Supplementary.Related.OrderID
	if details.ID != capture.ID || (related != "" && related != orderID) ||
		(capture.Amount != (payments.Money{}) && details.Amount != capture.Amount) ||
		(capture.Final != nil && (details.Final == nil || *capture.Final != *details.Final)) ||
		(capture.Receivable.Gross != (payments.Money{}) && details.Receivable.Gross != capture.Receivable.Gross) {
		return unavailable
	}
	*capture = details.Capture
	return nil
}
