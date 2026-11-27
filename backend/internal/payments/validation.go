package payments

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var usdDecimal = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,2})?$`)

func USDDecimal(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

func matchesMoney(amount Money, checkout Checkout) bool {
	if amount.Currency != checkout.Currency || !usdDecimal.MatchString(amount.Value) {
		return false
	}
	whole, fraction, _ := strings.Cut(amount.Value, ".")
	dollars, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return false
	}
	cents, err := strconv.ParseInt((fraction + "00")[:2], 10, 64)
	return err == nil && dollars*100+cents == checkout.AmountCents
}

func Reference(orderID int64) string { return "midas-order-" + strconv.FormatInt(orderID, 10) }

func validApprovalURL(value, id string) bool {
	if len(value) > 2048 || !ValidProviderID(id) || strings.Contains(value, "#") {
		return false
	}
	link, err := url.Parse(value)
	if err != nil || link.Scheme != "https" || link.Host != "www.sandbox.paypal.com" || link.User != nil ||
		link.EscapedPath() != "/checkoutnow" {
		return false
	}
	query, err := url.ParseQuery(link.RawQuery)
	return err == nil && len(query["token"]) == 1 && query.Get("token") == id
}

func approvalURL(order ProviderOrder) string {
	for _, link := range order.Links {
		if (link.Relation == "approve" || link.Relation == "payer-action") && link.Method == "GET" &&
			validApprovalURL(link.URL, order.ID) {
			return link.URL
		}
	}
	return ""
}

func verifiedPurchase(order ProviderOrder, id string, checkout Checkout) (PurchaseUnit, bool) {
	if order.ID != id || !ValidProviderID(id) || order.Intent != "CAPTURE" || len(order.Units) != 1 {
		return PurchaseUnit{}, false
	}
	unit := order.Units[0]
	ok := unit.Reference == Reference(checkout.OrderID) && unit.Payee.MerchantID == checkout.MerchantID &&
		matchesMoney(unit.Amount, checkout) && len(unit.Payments.Authorizations) == 0
	return unit, ok
}

type observation struct {
	status    string
	captureID string
}

func observe(order ProviderOrder, id string, checkout Checkout) observation {
	unit, ok := verifiedPurchase(order, id, checkout)
	if !ok {
		return observation{}
	}
	captures := unit.Payments.Captures
	if len(captures) == 0 && order.Status == "VOIDED" {
		return observation{status: "failed"}
	}
	if len(captures) != 1 {
		return observation{}
	}
	capture := captures[0]
	if !ValidProviderID(capture.ID) || !matchesMoney(capture.Amount, checkout) ||
		(capture.Receivable.Gross != (Money{}) && !matchesMoney(capture.Receivable.Gross, checkout)) {
		return observation{}
	}
	switch capture.Status {
	case "COMPLETED":
		if order.Status == "COMPLETED" && capture.Final != nil && *capture.Final {
			return observation{status: "completed", captureID: capture.ID}
		}
	case "PENDING":
		return observation{status: "capture_pending"}
	case "DECLINED", "FAILED":
		if order.Status == "COMPLETED" || order.Status == "VOIDED" {
			return observation{status: "failed"}
		}
	}
	return observation{}
}
