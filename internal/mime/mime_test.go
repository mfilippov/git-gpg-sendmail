package mime

import (
	"bytes"
	"io"
	mi "mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/message"
)

func mustMessage(t *testing.T, raw []byte) *message.Message {
	t.Helper()
	m, err := message.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	return m
}

const gitLikeMsg = "From: a@example.com\r\n" +
	"To: list@example.com\r\n" +
	"Subject: [PATCH] fix\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"\r\n" +
	"diff --git a/foo b/foo\r\n" +
	"+patch line\r\n"

func TestSplit_EnvelopeVsContent(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	envelope, content := Split(m)

	if bytes.Contains(envelope, []byte("Content-Type:")) {
		t.Errorf("envelope must not contain Content-Type: %q", envelope)
	}
	for _, want := range []string{"From:", "To:", "Subject:"} {
		if !bytes.Contains(envelope, []byte(want)) {
			t.Errorf("envelope missing %s: %q", want, envelope)
		}
	}
	if !bytes.Contains(content, []byte("Content-Type: text/plain")) {
		t.Errorf("content missing Content-Type: %q", content)
	}
	if !bytes.HasSuffix(content, []byte("+patch line\r\n")) {
		t.Errorf("content must end with the verbatim body: %q", content)
	}
}

func TestSplit_AddsMIMEVersion(t *testing.T) {
	raw := []byte("From: a@example.com\r\nContent-Type: text/plain\r\n\r\nbody\r\n")
	m := mustMessage(t, raw)
	envelope, _ := Split(m)
	if !bytes.Contains(envelope, []byte("MIME-Version: 1.0")) {
		t.Errorf("expected MIME-Version to be added: %q", envelope)
	}
}

func TestSplit_NoDuplicateMIMEVersion(t *testing.T) {
	raw := []byte("From: a@example.com\r\nMIME-Version: 1.0\r\nContent-Type: text/plain\r\n\r\nbody\r\n")
	m := mustMessage(t, raw)
	envelope, _ := Split(m)
	if n := bytes.Count(envelope, []byte("MIME-Version")); n != 1 {
		t.Errorf("MIME-Version count = %d; want 1: %q", n, envelope)
	}
}

func TestAssembleSigned_RequiresMicalg(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	env, content := Split(m)
	if _, err := AssembleSigned(env, content, []byte("sig"), ""); err == nil {
		t.Error("expected error for empty micalg")
	}
}

func TestAssembleSigned_Structure(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	env, content := Split(m)
	sig := []byte("-----BEGIN PGP SIGNATURE-----\nfake\n-----END PGP SIGNATURE-----\n")
	out, err := AssembleSigned(env, content, sig, "pgp-sha512")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"Content-Type: multipart/signed;",
		`protocol="application/pgp-signature"`,
		`micalg="pgp-sha512"`,
		"boundary=",
		"Content-Type: application/pgp-signature",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("output missing %q\n--- output ---\n%s", want, s)
		}
	}
}

// Part 1 embedded in the output must be byte-identical to the signed content.
// This is the core invariant: what was signed == what is transmitted.
func TestAssembleSigned_Part1IsSignedContent(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	env, content := Split(m)
	sig := []byte("-----BEGIN PGP SIGNATURE-----\nfake\n-----END PGP SIGNATURE-----\n")
	out, err := AssembleSigned(env, content, sig, "pgp-sha512")
	if err != nil {
		t.Fatal(err)
	}
	boundary := extractBoundary(t, out)
	part1 := extractPart(t, out, boundary, 1)
	if !bytes.Equal(part1, content) {
		t.Errorf("part 1 != signed content\npart1:  %q\ncontent:%q", part1, content)
	}
}

func TestAssembleSigned_UniqueBoundaries(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	env, content := Split(m)
	sig := []byte("sig\n")
	o1, _ := AssembleSigned(env, content, sig, "pgp-sha512")
	o2, _ := AssembleSigned(env, content, sig, "pgp-sha512")
	b1 := extractBoundary(t, o1)
	b2 := extractBoundary(t, o2)
	if b1 == "" || b1 == b2 {
		t.Errorf("boundaries should differ and be non-empty: %q vs %q", b1, b2)
	}
}

// Sanity-check against the standard library's MIME parser.
func TestAssembleSigned_ParsesAsMultipart(t *testing.T) {
	m := mustMessage(t, []byte(gitLikeMsg))
	env, content := Split(m)
	sig := []byte("-----BEGIN PGP SIGNATURE-----\nfake\n-----END PGP SIGNATURE-----\n")
	out, err := AssembleSigned(env, content, sig, "pgp-sha512")
	if err != nil {
		t.Fatal(err)
	}

	msg, err := mail.ReadMessage(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	media, params, err := mi.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("ParseMediaType: %v", err)
	}
	if media != "multipart/signed" {
		t.Errorf("media = %q; want multipart/signed", media)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])

	p1, err := mr.NextPart()
	if err != nil {
		t.Fatalf("NextPart: %v", err)
	}
	if ct := p1.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("part 1 Content-Type = %q; want text/plain", ct)
	}
	p1body, err := io.ReadAll(p1)
	if err != nil {
		t.Fatalf("read part 1: %v", err)
	}
	if !bytes.HasSuffix(p1body, []byte("+patch line\r\n")) {
		t.Errorf("part 1 body not preserved: %q", p1body)
	}

	p2, err := mr.NextPart()
	if err != nil {
		t.Fatalf("NextPart (2): %v", err)
	}
	if ct := p2.Header.Get("Content-Type"); ct != "application/pgp-signature" {
		t.Errorf("part 2 Content-Type = %q; want application/pgp-signature", ct)
	}
}

func extractBoundary(t *testing.T, out []byte) string {
	t.Helper()
	s := string(out)
	marker := `boundary="`
	i := strings.Index(s, marker)
	if i < 0 {
		t.Fatalf("boundary not found in output:\n%s", s)
	}
	rest := s[i+len(marker):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		t.Fatalf("boundary not terminated:\n%s", s)
	}
	return rest[:j]
}

// extractPart returns the raw bytes of the nth (1-based) part delimited by
// boundary, without re-serializing anything.
func extractPart(t *testing.T, out []byte, boundary string, n int) []byte {
	t.Helper()
	open := []byte("--" + boundary + "\r\n")
	sep := []byte("\r\n--" + boundary + "\r\n")
	start := 0
	for k := 0; k < n; k++ {
		idx := bytes.Index(out[start:], open)
		if idx < 0 {
			t.Fatalf("part %d opening delimiter not found", n)
		}
		start += idx + len(open)
	}
	end := bytes.Index(out[start:], sep)
	if end < 0 {
		t.Fatalf("part %d closing delimiter not found", n)
	}
	return out[start : start+end]
}
