package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/payments"
)

const sandboxAPI = "https://api-m.sandbox.paypal.com"

var (
	unavailable     = errors.New("PayPal Sandbox request could not be confirmed")
	merchantPattern = regexp.MustCompile(`^[A-Z0-9]{13}$`)
)

type Client struct {
	baseURL, clientID, secret, merchantID string
	appOrigin                             *url.URL
	http                                  *http.Client
	mu                                    sync.Mutex
	token                                 string
	tokenUntil                            time.Time
}

func FromEnvironment(allowLoopback bool) (payments.Provider, error) {
	provider, environment := os.Getenv("PAYMENT_PROVIDER"), os.Getenv("PAYPAL_ENVIRONMENT")
	id, secret, merchant := os.Getenv("PAYPAL_CLIENT_ID"), os.Getenv("PAYPAL_CLIENT_SECRET"), os.Getenv("PAYPAL_MERCHANT_ID")
	if (provider != "" && provider != "paypal") || (environment != "" && environment != "sandbox") {
		return nil, errors.New("payment configuration supports only PAYMENT_PROVIDER=paypal and PAYPAL_ENVIRONMENT=sandbox")
	}
	if id == "" && secret == "" && merchant == "" {
		return nil, nil
	}
	if provider != "paypal" || environment != "sandbox" || !validCredential(id) ||
		!validCredential(secret) || strings.Contains(id, ":") || !merchantPattern.MatchString(merchant) {
		return nil, errors.New("set PAYMENT_PROVIDER=paypal, PAYPAL_ENVIRONMENT=sandbox and all three valid PayPal Sandbox credentials")
	}
	origin, err := parseOrigin(os.Getenv("APP_BASE_URL"), allowLoopback)
	if err != nil {
		return nil, err
	}
	return &Client{
		baseURL: sandboxAPI, clientID: id, secret: secret, merchantID: merchant, appOrigin: origin,
		http: &http.Client{
			Timeout:       3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func validCredential(value string) bool {
	return value != "" && len(value) <= 512 && !strings.ContainsAny(value, " \t\n\r\x00")
}

func parseOrigin(value string, allowLoopback bool) (*url.URL, error) {
	origin, err := url.Parse(value)
	invalid := errors.New("PayPal checkout requires APP_BASE_URL to be an HTTPS origin or an explicitly allowed loopback HTTP origin")
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.Opaque != "" || origin.ForceQuery ||
		origin.RawQuery != "" || strings.Contains(value, "#") ||
		(origin.EscapedPath() != "" && origin.EscapedPath() != "/") || strings.HasSuffix(origin.Host, ":") {
		return nil, invalid
	}
	if port := origin.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, invalid
		}
	}
	host := strings.ToLower(origin.Hostname())
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if origin.Scheme != "https" && !(origin.Scheme == "http" && allowLoopback && loopback) {
		return nil, invalid
	}
	return origin, nil
}

func (c *Client) MerchantID() string { return c.merchantID }

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.tokenUntil) {
		return c.token, nil
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/oauth2/token",
		strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return "", unavailable
	}
	req.SetBasicAuth(c.clientID, c.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var grant struct {
		Token   string `json:"access_token"`
		Type    string `json:"token_type"`
		Expires int64  `json:"expires_in"`
	}
	_, err = c.do(req, &grant)
	if err != nil || grant.Token == "" || !strings.EqualFold(grant.Type, "Bearer") || grant.Expires <= 0 || grant.Expires > 86400 {
		return "", unavailable
	}
	c.token = grant.Token
	c.tokenUntil = start.Add(time.Duration(grant.Expires)*time.Second - 30*time.Second)
	return grant.Token, nil
}

func (c *Client) request(ctx context.Context, method, resource, requestID string, body []byte, result any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+resource, bytes.NewReader(body))
	if err != nil {
		return unavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("PayPal-Request-Id", requestID)
		req.Header.Set("Prefer", "return=representation")
	}
	status, err := c.do(req, result)
	if status == http.StatusUnauthorized {
		c.mu.Lock()
		if c.token == token {
			c.tokenUntil = time.Time{}
		}
		c.mu.Unlock()
	}
	return err
}

func (c *Client) do(req *http.Request, result any) (int, error) {
	response, err := c.http.Do(req)
	if err != nil {
		return 0, unavailable
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || (response.StatusCode >= 300 && response.StatusCode != http.StatusUnprocessableEntity) {
		return response.StatusCode, unavailable
	}
	const maxResponse = 256 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return response.StatusCode, unavailable
	}
	if response.StatusCode == http.StatusUnprocessableEntity {
		var failure struct {
			Details []struct {
				Issue string `json:"issue"`
			} `json:"details"`
		}
		if json.Unmarshal(body, &failure) == nil && len(failure.Details) == 1 &&
			failure.Details[0].Issue == "INSTRUMENT_DECLINED" {
			return response.StatusCode, payments.ErrFundingDeclined
		}
		return response.StatusCode, unavailable
	}
	if json.Unmarshal(body, result) != nil {
		return response.StatusCode, unavailable
	}
	return response.StatusCode, nil
}
