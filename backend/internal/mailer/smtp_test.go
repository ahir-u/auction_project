package mailer

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSMTPConfigurationRequiresTLSAndLocalOptIn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config Config
		valid  bool
	}{
		{"default STARTTLS", Config{Host: "smtp.example.test", From: "sender@example.test"}, true},
		{"authenticated TLS", Config{Host: "smtp.example.test", TLSMode: "implicit", Username: "test", Password: "test", From: "sender@example.test"}, true},
		{"Mailpit", Config{Host: "mailpit", Port: "1025", TLSMode: "none", AllowLocal: true, From: "sender@example.test"}, true},
		{"missing opt-in", Config{Host: "mailpit", Port: "1025", TLSMode: "none", From: "sender@example.test"}, false},
		{"plain remote", Config{Host: "smtp.example.test", Port: "1025", TLSMode: "none", AllowLocal: true, From: "sender@example.test"}, false},
		{"plain credentials", Config{Host: "mailpit", Port: "1025", TLSMode: "none", AllowLocal: true, Username: "test", Password: "test", From: "sender@example.test"}, false},
		{"half credentials", Config{Host: "smtp.example.test", Username: "test", From: "sender@example.test"}, false},
		{"bad port", Config{Host: "smtp.example.test", Port: "65536", From: "sender@example.test"}, false},
		{"injected sender", Config{Host: "smtp.example.test", From: "sender@example.test\r\nBcc: other@example.test"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.config)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestSMTPStalledGreetingHasDeadlineAndCancellation(t *testing.T) {
	for _, cancelRequest := range []bool{false, true} {
		listener := loopbackSMTP(t)
		client := smtpForListener(t, listener)
		if !cancelRequest {
			client.timeout = 100 * time.Millisecond
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			conn, err := listener.Accept()
			if err == nil {
				defer conn.Close()
				if cancelRequest {
					cancel()
				}
				io.Copy(io.Discard, conn)
			}
		}()
		start := time.Now()
		err := client.Send(ctx, "buyer@example.test", "Verify email", "Example")
		cancel()
		if err == nil || time.Since(start) > time.Second {
			t.Fatalf("stalled SMTP greeting did not fail promptly: %v", err)
		}
	}
}

func TestSMTPRejectsInjectedRecipientAndSubject(t *testing.T) {
	client, err := New(Config{Host: "smtp.example.test", From: "sender@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, fields := range [][2]string{
		{"buyer@example.test\r\nBcc: other@example.test", "message"},
		{"buyer@example.test", "message\r\nBcc: other@example.test"},
	} {
		if err := client.Send(context.Background(), fields[0], fields[1], "example"); err == nil || !strings.Contains(err.Error(), "header") {
			t.Fatalf("invalid header must fail before dialing: %v", err)
		}
	}
}

func loopbackSMTP(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func smtpForListener(t *testing.T, listener net.Listener) *SMTP {
	t.Helper()
	addr := listener.Addr().(*net.TCPAddr)
	client, err := New(Config{Host: "127.0.0.1", Port: strconv.Itoa(addr.Port), From: "sender@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}
