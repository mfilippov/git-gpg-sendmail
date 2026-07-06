// Package smtp submits assembled messages to an SMTP relay using the standard
// library's net/smtp.
//
// TLS certificates are always verified (InsecureSkipVerify is never set). SMTP
// AUTH uses PLAIN over smtp.PlainAuth, which refuses to send credentials except
// over TLS (or to localhost). The deprecated status of net/smtp (Go 1.21) is
// accepted for v1; the client sits behind the Transport interface so it can be
// swapped later without affecting callers.
package smtp

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
)

// Message is an outbound message: envelope sender/recipients and the full RFC
// 5322 bytes to transmit as DATA.
type Message struct {
	From string   // envelope sender (MAIL FROM)
	To   []string // envelope recipients (RCPT TO)
	Data []byte   // full RFC 5322 message
}

// Transport delivers messages.
type Transport interface {
	Send(msg *Message) error
}

// Options configures an SMTPTransport.
type Options struct {
	Host      string
	Port      int
	HelloName string // EHLO name; defaults to "localhost"
	Username  string // empty disables SMTP AUTH
	Password  []byte // required when Username is set
	StartTLS  bool
	TLSConfig *tls.Config // optional; nil verifies against system roots with ServerName=Host
}

// SMTPTransport delivers messages via net/smtp.
type SMTPTransport struct {
	opts Options
}

// New returns an SMTPTransport with the given options.
func New(opts Options) *SMTPTransport {
	if opts.HelloName == "" {
		opts.HelloName = "localhost"
	}
	return &SMTPTransport{opts: opts}
}

// Send delivers msg to the configured relay.
func (t *SMTPTransport) Send(msg *Message) error {
	if len(msg.To) == 0 {
		return errors.New("smtp: no recipients")
	}

	addr := net.JoinHostPort(t.opts.Host, strconv.Itoa(t.opts.Port))
	c, err := smtp.Dial(addr)
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	defer c.Close()

	if err := c.Hello(t.opts.HelloName); err != nil {
		return fmt.Errorf("smtp hello: %w", err)
	}

	if t.opts.StartTLS {
		if err := c.StartTLS(t.tlsConfig()); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}

	if t.opts.Username != "" {
		auth := smtp.PlainAuth("", t.opts.Username, string(t.opts.Password), t.opts.Host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := c.Mail(msg.From); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}
	for _, rcpt := range msg.To {
		if err := c.Rcpt(rcpt); err != nil {
			return fmt.Errorf("RCPT TO %s: %w", rcpt, err)
		}
	}

	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write(msg.Data); err != nil {
		return fmt.Errorf("write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("finish DATA: %w", err)
	}

	if err := c.Quit(); err != nil {
		// Already delivered; a failed QUIT is not fatal to the message.
		return nil
	}
	return nil
}

// tlsConfig returns the config for STARTTLS, ensuring ServerName is set so the
// certificate is verified against the relay host.
func (t *SMTPTransport) tlsConfig() *tls.Config {
	if t.opts.TLSConfig != nil {
		cfg := t.opts.TLSConfig.Clone()
		if cfg.ServerName == "" {
			cfg.ServerName = t.opts.Host
		}
		return cfg
	}
	return &tls.Config{ServerName: t.opts.Host}
}
