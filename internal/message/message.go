// Package message reads an RFC 5322 message while preserving its bytes
// exactly. Parsing produces non-mutating views into the original buffer, so the
// message (and the patch body it carries) can be reused verbatim when building
// the multipart/signed envelope.
package message

import (
	"bytes"
	"fmt"
	"io"
	"net/mail"
	"net/textproto"
	"strings"
)

// Message is an RFC 5322 message stored as an immutable byte slice with
// non-mutating views over it.
type Message struct {
	raw []byte // entire message

	headers []byte // raw header section (lines before the blank line)
	body    []byte // raw body (slice into raw); nil if absent

	header mail.Header // parsed headers, for lookup only
}

// ReadMessage reads a complete message from r. The returned Message shares
// memory with the read buffer; none of the input bytes are re-serialized.
func ReadMessage(r io.Reader) (*Message, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read message: %w", err)
	}
	m := &Message{raw: raw}

	hdrEnd, bodyStart, ok := splitHeadersBody(raw)
	if ok {
		m.headers = raw[:hdrEnd]
		m.body = raw[bodyStart:]
	} else {
		// No blank-line separator: the whole input is headers.
		m.headers = raw
	}

	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse headers: %w", err)
	}
	m.header = msg.Header
	return m, nil
}

// Raw returns the entire original message bytes.
func (m *Message) Raw() []byte { return m.raw }

// Header returns the parsed message headers, for lookup only. The returned
// value must not be used to re-serialize the message.
func (m *Message) Header() mail.Header { return m.header }

// HeaderBytes returns the raw header section (the lines up to, but not
// including, the blank line separating headers from body).
func (m *Message) HeaderBytes() []byte { return m.headers }

// Body returns the raw body bytes as a slice into the original buffer. Returns
// nil if the message has no body.
func (m *Message) Body() []byte { return m.body }

// Field is a single header field, preserved verbatim.
type Field struct {
	// Name is the canonical (MIME) header name, e.g. "Content-Type".
	Name string
	// Raw is the field's bytes including its trailing line terminator and any
	// folded continuation lines. It is a slice into the message buffer.
	Raw []byte
}

// Fields returns the header fields in order, with line folding resolved. Each
// Field.Raw is a verbatim slice into the message buffer.
func (m *Message) Fields() []Field {
	raw := m.headers
	var fields []Field
	curStart := -1
	prevEnd := 0
	flush := func() {
		if curStart >= 0 {
			f := Field{Raw: raw[curStart:prevEnd]}
			f.Name = nameOf(f.Raw)
			fields = append(fields, f)
			curStart = -1
		}
	}

	for s, e := 0, 0; s < len(raw); s = e {
		nl := bytes.IndexByte(raw[s:], '\n')
		if nl < 0 {
			e = len(raw)
		} else {
			e = s + nl + 1
		}
		line := raw[s:e]
		content := bytes.TrimRight(line, "\r\n")
		if len(content) == 0 {
			continue // blank line; not expected inside the header section
		}
		cont := line[0] == ' ' || line[0] == '\t'
		if !cont {
			flush()
			curStart = s
		}
		prevEnd = e
	}
	flush()
	return fields
}

// nameOf extracts and canonicalizes the header field name from raw field bytes.
func nameOf(raw []byte) string {
	name := raw
	if i := bytes.IndexByte(raw, ':'); i >= 0 {
		name = raw[:i]
	}
	return textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(string(name)))
}

// splitHeadersBody locates the blank-line separator between the header section
// and the body. hdrEnd ends the last header line (the byte before the
// separator); bodyStart is the first body byte. ok is false when no separator
// is present.
func splitHeadersBody(raw []byte) (hdrEnd, bodyStart int, ok bool) {
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		return i + 2, i + 4, true // keep the last header's CRLF
	}
	if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		return i + 1, i + 2, true // keep the last header's LF
	}
	return 0, 0, false
}
