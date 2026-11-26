package mailer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestSMTPTLSAndAuthentication(t *testing.T) {
	certificateServer := httptest.NewTLSServer(nil)
	certificateServer.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certificateServer.Certificate())

	for _, mode := range []string{"starttls", "implicit"} {
		t.Run(mode, func(t *testing.T) {
			listener := loopbackSMTP(t)
			client := smtpForListener(t, listener)
			client.config.TLSMode = mode
			client.config.Username = "test-user"
			client.config.Password = "test-password"
			client.tlsConfig.RootCAs = roots
			serverResult := serveSMTP(t, listener, certificateServer.TLS, mode)
			if err := client.Send(context.Background(), "buyer@example.test", "Verify email", "Example email"); err != nil {
				t.Error(err)
			}
			if err := <-serverResult; err != nil {
				t.Error(err)
			}
		})
	}

	for _, trustRoots := range []bool{true, false} {
		t.Run(fmt.Sprintf("certificate validation roots trusted=%v", trustRoots), func(t *testing.T) {
			listener := loopbackSMTP(t)
			client := smtpForListener(t, listener)
			client.config.TLSMode = "implicit"
			if trustRoots {
				client.tlsConfig.RootCAs = roots
				client.tlsConfig.ServerName = "wrong-host.example.test"
			}
			serverResult := serveSMTP(t, listener, certificateServer.TLS, "implicit")
			if err := client.Send(context.Background(), "buyer@example.test", "Verify email", "Example email"); err == nil {
				t.Error("untrusted certificate or wrong hostname must prevent delivery")
			}
			if err := <-serverResult; err == nil {
				t.Error("server unexpectedly accepted the message")
			}
		})
	}
}

func TestSMTPNeverFallsBackToUnencryptedDelivery(t *testing.T) {
	listener := loopbackSMTP(t)
	client := smtpForListener(t, listener)
	client.config.Username = "test-user"
	client.config.Password = "test-password"
	serverResult := serveSMTP(t, listener, nil, "reject-starttls")
	if err := client.Send(context.Background(), "buyer@example.test", "Verify email", "Example email"); err == nil {
		t.Error("delivery must fail when STARTTLS is unavailable")
	}
	if err := <-serverResult; err != nil {
		t.Error(err)
	}
}

func serveSMTP(t *testing.T, listener net.Listener, config *tls.Config, mode string) <-chan error {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			result <- err
			return
		}
		result <- smtpDialogue(conn, config, mode)
	}()
	return result
}

func smtpDialogue(conn net.Conn, config *tls.Config, mode string) error {
	if mode == "implicit" {
		conn = tls.Server(conn, config)
	}
	wire := textproto.NewConn(conn)
	if err := wire.PrintfLine("220 test SMTP"); err != nil {
		return err
	}
	if mode != "implicit" {
		if err := smtpReply(wire, "EHLO ", "250 STARTTLS"); err != nil {
			return err
		}
		if mode == "reject-starttls" {
			if err := smtpReply(wire, "STARTTLS", "454 TLS unavailable"); err != nil {
				return err
			}
			if _, err := wire.ReadLine(); !errors.Is(err, io.EOF) {
				return errors.New("client continued the SMTP dialogue after STARTTLS failure")
			}
			return nil
		}
		if err := smtpReply(wire, "STARTTLS", "220 Begin TLS"); err != nil {
			return err
		}
		wire = textproto.NewConn(tls.Server(conn, config))
	}
	for _, step := range [][2]string{
		{"EHLO ", "250 AUTH PLAIN"},
		{"AUTH PLAIN ", "235 Authenticated"},
		{"MAIL FROM:<sender@example.test>", "250 OK"},
		{"RCPT TO:<buyer@example.test>", "250 OK"},
		{"DATA", "354 End with dot"},
	} {
		if err := smtpReply(wire, step[0], step[1]); err != nil {
			return err
		}
	}
	data, err := wire.ReadDotBytes()
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), "Subject: Verify email") || !strings.Contains(string(data), "Example email") {
		return errors.New("server received unexpected message contents")
	}
	return wire.PrintfLine("250 Accepted")
}

func smtpReply(wire *textproto.Conn, prefix, reply string) error {
	line, err := wire.ReadLine()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, prefix) {
		return fmt.Errorf("expected SMTP command %s", strings.Fields(prefix)[0])
	}
	return wire.PrintfLine("%s", reply)
}
