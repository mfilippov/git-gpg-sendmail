package smtp

import (
	"strings"
	"testing"

	"crypto/tls"

	"github.com/mfilippov/git-gpg-sendmail/internal/smtp/smtptest"
)

func TestNew_DefaultHelloName(t *testing.T) {
	if tr := New(Options{Host: "h", Port: 25}); tr.opts.HelloName != "localhost" {
		t.Errorf("HelloName = %q; want localhost", tr.opts.HelloName)
	}
}

func TestSend_RequiresRecipients(t *testing.T) {
	tr := New(Options{Host: "127.0.0.1", Port: 1})
	if err := tr.Send(&Message{From: "a@b", To: nil, Data: []byte("x")}); err == nil {
		t.Fatal("expected error for no recipients")
	}
}

func TestSend_PlainWithAuth(t *testing.T) {
	stub := smtptest.New(t, false)
	defer stub.Close()

	tr := New(Options{
		Host:     "127.0.0.1",
		Port:     stub.Port(),
		Username: "alice",
		Password: []byte("secret"),
	})
	msg := &Message{
		From: "alice@example.org",
		To:   []string{"list@example.org", "bob@example.org"},
		Data: []byte("From: alice@example.org\r\nSubject: hi\r\n\r\npatch\r\n"),
	}
	if err := tr.Send(msg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if stub.From() != "MAIL FROM:<alice@example.org>" {
		t.Errorf("from = %q", stub.From())
	}
	if len(stub.Rcpts()) != 2 {
		t.Errorf("rcpts = %v", stub.Rcpts())
	}
	if stub.Auth() == "" {
		t.Error("AUTH PLAIN not received")
	}
	if !strings.Contains(string(stub.Data()), "patch") {
		t.Errorf("DATA not captured: %q", stub.Data())
	}
}

func TestSend_STARTTLS(t *testing.T) {
	stub := smtptest.New(t, true)
	defer stub.Close()

	tr := New(Options{
		Host:      "127.0.0.1",
		Port:      stub.Port(),
		Username:  "alice",
		Password:  []byte("secret"),
		StartTLS:  true,
		TLSConfig: &tls.Config{RootCAs: stub.CertPool()},
	})
	msg := &Message{
		From: "alice@example.org",
		To:   []string{"list@example.org"},
		Data: []byte("From: alice@example.org\r\nSubject: signed\r\n\r\npatch\r\n"),
	}
	if err := tr.Send(msg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if !strings.Contains(string(stub.Data()), "signed") {
		t.Errorf("DATA not captured over TLS: %q", stub.Data())
	}
	if stub.Auth() == "" {
		t.Error("AUTH PLAIN not received over TLS")
	}
}
