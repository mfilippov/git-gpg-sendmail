package message

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadMessage_BodyIsView(t *testing.T) {
	in := []byte("From: a@example.com\r\nContent-Type: text/plain\r\n\r\npatch body here")
	m, err := ReadMessage(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	body := m.Body()
	if want := []byte("patch body here"); !bytes.Equal(body, want) {
		t.Fatalf("body = %q; want %q", body, want)
	}
	// Body must share memory with Raw (a view, not a copy).
	raw := m.Raw()
	if len(body) == 0 {
		t.Fatal("body is empty")
	}
	offset := len(raw) - len(body)
	if offset < 0 || offset >= len(raw) || &body[0] != &raw[offset] {
		t.Errorf("Body() is not a view into Raw() (offset=%d)", offset)
	}
}

func TestReadMessage_HeaderLookup(t *testing.T) {
	in := []byte("From: a@example.com\nContent-Type: text/plain; charset=utf-8\n\nbody\n")
	m, err := ReadMessage(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q; want %q", got, "text/plain; charset=utf-8")
	}
}

func TestReadMessage_LFOnly(t *testing.T) {
	m, err := ReadMessage(bytes.NewReader([]byte("Subject: x\n\nbody")))
	if err != nil {
		t.Fatal(err)
	}
	if string(m.Body()) != "body" {
		t.Errorf("body = %q", m.Body())
	}
}

func TestReadMessage_CRLF(t *testing.T) {
	m, err := ReadMessage(bytes.NewReader([]byte("Subject: x\r\n\r\nbody\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	if string(m.Body()) != "body\r\n" {
		t.Errorf("body = %q", m.Body())
	}
}

func TestReadMessage_NoBody(t *testing.T) {
	in := []byte("Subject: just headers\nAnother: header\n")
	m, err := ReadMessage(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if m.Body() != nil {
		t.Errorf("expected nil body, got %q", m.Body())
	}
	if !bytes.Equal(m.HeaderBytes(), in) {
		t.Errorf("header bytes should be the whole input, got %q", m.HeaderBytes())
	}
}

func TestReadMessage_BinaryBody(t *testing.T) {
	// Body with NUL and high bytes must pass through unchanged.
	body := []byte{0x00, 0xFF, 0x0A, 0x0D, 'p', 'a', 't', 'c', 'h'}
	in := append([]byte("Content-Type: text/plain\r\n\r\n"), body...)
	m, err := ReadMessage(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m.Body(), body) {
		t.Errorf("binary body not preserved: %v", m.Body())
	}
}

func TestFields_OrderAndFolding(t *testing.T) {
	in := []byte(strings.Join([]string{
		"From: a@example.com",
		"Content-Type: text/plain;",
		" charset=utf-8", // folded continuation line
		"Subject: [PATCH] x",
		"",
		"body",
	}, "\r\n"))
	m, err := ReadMessage(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	fields := m.Fields()

	wantNames := []string{"From", "Content-Type", "Subject"}
	if len(fields) != len(wantNames) {
		t.Fatalf("len(fields) = %d; want %d", len(fields), len(wantNames))
	}
	for i, w := range wantNames {
		if fields[i].Name != w {
			t.Errorf("fields[%d].Name = %q; want %q", i, fields[i].Name, w)
		}
	}

	// The Content-Type field must include the folded continuation line.
	if !bytes.Contains(fields[1].Raw, []byte("charset=utf-8")) {
		t.Errorf("Content-Type field missing folded continuation: %q", fields[1].Raw)
	}

	// Field.Raw values are views into the header section: the first field
	// starts at the first byte of the header section.
	hb := m.HeaderBytes()
	if len(hb) == 0 || len(fields[0].Raw) == 0 {
		t.Fatal("missing header bytes or first field")
	}
	if &fields[0].Raw[0] != &hb[0] {
		t.Error("fields[0].Raw is not a view into HeaderBytes()")
	}
}
