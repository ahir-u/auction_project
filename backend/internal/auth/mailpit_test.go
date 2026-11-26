package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/mailer"
)

func TestMailpitVerificationFlow(t *testing.T) {
	mailpitURL := strings.TrimRight(os.Getenv("AUTH_TEST_MAILPIT_URL"), "/")
	if mailpitURL == "" {
		t.Skip("set AUTH_TEST_MAILPIT_URL to the isolated Compose inbox")
	}
	pool := isolatedDatabase(t)
	sender, err := mailer.New(mailer.Config{
		Host: "mailpit", Port: "1025", TLSMode: "none", AllowLocal: true, From: "no-reply@auction.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, mux := verificationHandler(t, pool, sender)
	email := "mailpit-" + strings.ToLower(rand.Text()) + "@example.test"
	registered := requestStatus(t, mux, "POST", "/api/auth/register", registrationBody(email, "buyer"), nil, 201)
	if !strings.Contains(registered.Body.String(), `"verification_email_delivery":"sent"`) {
		t.Fatal("Mailpit did not accept the registration email")
	}
	cookie := responseCookie(t, registered)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := &http.Client{Timeout: time.Second}
	var inbox struct {
		Messages []struct {
			ID string
			To []struct{ Address string }
		}
	}
	readMailpitJSON(t, ctx, client, mailpitURL+"/api/v1/search?query="+url.QueryEscape("to:"+email), &inbox)
	if len(inbox.Messages) != 1 || len(inbox.Messages[0].To) != 1 || inbox.Messages[0].To[0].Address != email {
		t.Fatal("expected one SMTP message to the registered address")
	}
	var message struct {
		Subject string
		Text    string
	}
	readMailpitJSON(t, ctx, client, mailpitURL+"/api/v1/message/"+url.PathEscape(inbox.Messages[0].ID), &message)
	token := tokenFromMessage(t, message.Text)
	if message.Subject != "Verify your Midas Touch email" {
		t.Fatal("unexpected email subject")
	}

	response := requestStatus(t, mux, "POST", "/api/auth/verify-email", verifyBody(token), nil, 200)
	if len(response.Result().Cookies()) != 0 {
		t.Fatal("verification unexpectedly issued a session")
	}
	me := requestStatus(t, mux, "GET", "/api/auth/me", nil, cookie, 200)
	if !responseUser(t, me).EmailVerified {
		t.Fatal("confirmation did not verify the account")
	}
}

func readMailpitJSON(t *testing.T, ctx context.Context, client *http.Client, endpoint string, value any) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		t.Fatal("invalid Mailpit API URL")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("could not reach Mailpit API")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Mailpit API returned %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(value); err != nil {
		t.Fatal("Mailpit API returned invalid JSON")
	}
}
