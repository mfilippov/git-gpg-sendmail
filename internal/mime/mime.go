// Package mime assembles RFC 3156 multipart/signed messages.
//
// git send-email always produces unsigned messages, so this package is
// assembly-only: it partitions a message into its envelope headers and its
// signed content, then wraps the content in a multipart/signed envelope. The
// signed content is canonicalized to CRLF (RFC 3156); the envelope headers are
// passed through unchanged.
package mime

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/mfilippov/git-gpg-sendmail/internal/message"
)

// Split partitions m into its envelope header block and its signed content.
//
// The envelope (every header that is not a Content-* field, e.g. From, To,
// Subject) is kept verbatim on the outer message; a "MIME-Version: 1.0" header
// is appended if none is present. The signed content is the message's MIME
// content headers and body, canonicalized to CRLF (RFC 3156) — this is the
// MIME entity that must be signed and that becomes part 1.
func Split(m *message.Message) (envelope, content []byte) {
	var env, cont bytes.Buffer
	hasMIMEVersion := false
	for _, f := range m.Fields() {
		if strings.HasPrefix(f.Name, "Content-") {
			cont.Write(f.Raw)
			continue
		}
		env.Write(f.Raw)
		if strings.EqualFold(f.Name, "MIME-Version") {
			hasMIMEVersion = true
		}
	}
	if !hasMIMEVersion {
		env.WriteString("MIME-Version: 1.0\r\n")
	}
	// Terminate the content header section and append the body.
	cont.WriteString("\r\n")
	if body := m.Body(); body != nil {
		cont.Write(body)
	}
	// Canonicalize the signed content to CRLF (RFC 3156 / RFC 2049). SMTP
	// relays transmit DATA with CRLF line endings, so the content must be
	// signed in that form or the signature would not verify after transport.
	return env.Bytes(), toCRLF(cont.Bytes())
}

// AssembleSigned builds an RFC 3156 multipart/signed message.
//
// envelope is the outer header block (as returned by Split). content is used
// verbatim as part 1 and MUST be the exact bytes that were signed. signature is
// the detached signature; micalg names the hash used (e.g. "pgp-sha512").
func AssembleSigned(envelope, content, signature []byte, micalg string) ([]byte, error) {
	if micalg == "" {
		return nil, errors.New("micalg is required")
	}
	boundary, err := newBoundary(content, signature)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	// Outer envelope headers, verbatim, then the multipart/signed Content-Type.
	if len(envelope) > 0 {
		buf.Write(envelope)
		if !bytes.HasSuffix(envelope, []byte("\n")) {
			buf.WriteString("\r\n")
		}
	}
	fmt.Fprintf(&buf,
		"Content-Type: multipart/signed;\r\n protocol=%q;\r\n micalg=%q;\r\n boundary=%q\r\n",
		"application/pgp-signature", micalg, boundary)
	buf.WriteString("\r\n") // blank line ending the outer headers

	// Part 1: the signed content, verbatim.
	fmt.Fprintf(&buf, "--%s\r\n", boundary)
	buf.Write(content)
	fmt.Fprintf(&buf, "\r\n--%s\r\n", boundary)

	// Part 2: the detached signature.
	buf.WriteString("Content-Type: application/pgp-signature\r\n")
	buf.WriteString("\r\n")
	buf.Write(signature)
	fmt.Fprintf(&buf, "\r\n--%s--\r\n", boundary)

	return buf.Bytes(), nil
}

// toCRLF returns b with all line endings normalized to CRLF, as required for
// the signed content of an RFC 3156 multipart/signed message.
func toCRLF(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
}

// newBoundary returns a unique boundary string that does not occur in any of
// the given parts.
func newBoundary(parts ...[]byte) (string, error) {
	var raw [16]byte
	for i := 0; i < 5; i++ {
		if _, err := rand.Read(raw[:]); err != nil {
			return "", fmt.Errorf("generate boundary: %w", err)
		}
		cand := "----=_part_" + hex.EncodeToString(raw[:])
		ok := true
		for _, p := range parts {
			if bytes.Contains(p, []byte(cand)) {
				ok = false
				break
			}
		}
		if ok {
			return cand, nil
		}
	}
	return "", errors.New("could not generate a non-conflicting boundary")
}
