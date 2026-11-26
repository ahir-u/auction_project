package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Host, Port         string
	Username, Password string
	TLSMode, From      string
	AllowLocal         bool
}

type SMTP struct {
	config    Config
	tlsConfig *tls.Config
	timeout   time.Duration
}

func FromEnvironment(allowLocal bool) (*SMTP, error) {
	config := Config{
		Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"),
		Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"),
		TLSMode: os.Getenv("SMTP_TLS_MODE"), From: os.Getenv("MAIL_FROM"),
		AllowLocal: allowLocal,
	}
	if config.Host == "" && config.Port == "" && config.Username == "" &&
		config.Password == "" && config.TLSMode == "" && config.From == "" {
		return nil, nil
	}
	return New(config)
}

func New(config Config) (*SMTP, error) {
	if !validHost(config.Host) {
		return nil, errors.New("SMTP_HOST must be a DNS name or IP address")
	}
	if !validMailbox(config.From) {
		return nil, errors.New("MAIL_FROM must be a plain email address")
	}
	if (config.Username == "") != (config.Password == "") || strings.ContainsRune(config.Username, 0) ||
		strings.ContainsRune(config.Password, 0) {
		return nil, errors.New("SMTP_USERNAME and SMTP_PASSWORD must be configured together and contain no NUL bytes")
	}
	if config.TLSMode == "" {
		config.TLSMode = "starttls"
	}
	switch config.TLSMode {
	case "none":
		if !config.AllowLocal || config.Host != "mailpit" || config.Port != "1025" || config.Username != "" {
			return nil, errors.New("plaintext SMTP requires local opt-in and mailpit:1025 without credentials")
		}
	case "starttls":
		if config.Port == "" {
			config.Port = "587"
		}
	case "implicit":
		if config.Port == "" {
			config.Port = "465"
		}
	default:
		return nil, errors.New("SMTP_TLS_MODE must be starttls, implicit, or none")
	}
	port, err := strconv.Atoi(config.Port)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("SMTP_PORT must be between 1 and 65535")
	}
	config.Port = strconv.Itoa(port)
	return &SMTP{
		config: config, timeout: 3 * time.Second,
		tlsConfig: &tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12},
	}, nil
}

func (s *SMTP) Send(ctx context.Context, recipient, subject, body string) error {
	if !validMailbox(recipient) || subject == "" || len(subject) > 200 || strings.ContainsFunc(subject, isHeaderControl) {
		return errors.New("invalid SMTP message header")
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.config.Host, s.config.Port))
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.New("SMTP deadline setup failed")
	}

	var wire net.Conn = conn
	if s.config.TLSMode == "implicit" {
		encrypted := tls.Client(conn, s.tlsConfig)
		if err := encrypted.HandshakeContext(ctx); err != nil {
			return errors.New("SMTP TLS handshake failed")
		}
		wire = encrypted
	}
	client, err := smtp.NewClient(wire, s.config.Host)
	if err != nil {
		return errors.New("SMTP greeting failed")
	}
	defer client.Close()

	if s.config.TLSMode == "starttls" {
		if err := client.StartTLS(s.tlsConfig); err != nil {
			return errors.New("SMTP STARTTLS failed")
		}
	}
	if s.config.Username != "" {
		auth := smtp.PlainAuth("", s.config.Username, s.config.Password, s.config.Host)
		if err := client.Auth(auth); err != nil {
			return errors.New("SMTP authentication failed")
		}
	}
	if err := client.Mail(s.config.From); err != nil {
		return errors.New("SMTP sender rejected")
	}
	if err := client.Rcpt(recipient); err != nil {
		return errors.New("SMTP recipient rejected")
	}
	message, err := client.Data()
	if err != nil {
		return errors.New("SMTP message could not be started")
	}
	if err := writeMessage(message, s.config.From, recipient, subject, body); err != nil {
		return errors.New("SMTP message write failed")
	}
	if err := message.Close(); err != nil {
		return errors.New("SMTP message was not accepted")
	}
	return nil
}

func writeMessage(w io.Writer, from, to, subject, body string) error {
	_, err := fmt.Fprintf(w, "From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		from, to, mime.QEncoding.Encode("UTF-8", subject))
	if err != nil {
		return err
	}
	encoded := quotedprintable.NewWriter(w)
	if _, err := io.WriteString(encoded, body); err != nil {
		return err
	}
	return encoded.Close()
}

func isHeaderControl(r rune) bool {
	return r < ' ' || r == 127
}

func validMailbox(value string) bool {
	if len(value) > 320 || strings.ContainsFunc(value, func(r rune) bool { return r < '!' || r > '~' }) {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Name == "" && address.Address == value
}

func validHost(host string) bool {
	return net.ParseIP(host) != nil || (host != "" && !strings.ContainsFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.')
	}))
}
