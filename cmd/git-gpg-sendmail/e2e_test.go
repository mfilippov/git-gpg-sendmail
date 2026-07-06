//go:build integration

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/config"
	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
	"github.com/mfilippov/git-gpg-sendmail/internal/gpg/gpgtest"
	"github.com/mfilippov/git-gpg-sendmail/internal/message"
	"github.com/mfilippov/git-gpg-sendmail/internal/mime"
	"github.com/mfilippov/git-gpg-sendmail/internal/smtp/smtptest"
)

// A git send-email style message carrying a patch (hand-crafted, used for the
// always-run delivery test that must not depend on git being installed).
const gitPatch = "From: dev@example.org\r\n" +
	"To: list@example.org\r\n" +
	"Subject: [PATCH] fix\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"\r\n" +
	"diff --git a/foo b/foo\r\n" +
	"--- a/foo\r\n" +
	"+++ b/foo\r\n" +
	"@@ -0,0 +1 @@\r\n" +
	"+patch line\r\n"

// requireGPG skips if gpg is unavailable, returning the executable path.
func requireGPG(t *testing.T) string {
	t.Helper()
	gpgExe := gpgtest.Executable()
	if _, err := exec.LookPath(gpgExe); err != nil {
		t.Skipf("gpg not found (%s): %v", gpgExe, err)
	}
	return gpgExe
}

// TestEndToEnd_Signing produces a signed multipart/signed message and verifies
// that (a) stock gpg accepts the signature and (b) the patch body survives
// signing byte-for-byte.
func TestEndToEnd_Signing(t *testing.T) {
	gpgExe := requireGPG(t)
	home, fpr := gpgtest.SetupKey(t)

	cfg := &config.Config{OpenPGP: config.OpenPGP{Executable: gpgExe, Homedir: home, Key: fpr}}
	msg, err := message.ReadMessage(bytes.NewReader([]byte(gitPatch)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := assembleSigned(cfg, msg)
	if err != nil {
		t.Fatalf("assembleSigned: %v", err)
	}

	boundary, part1, sig := splitSigned(signed)
	if !bytes.Contains(part1, []byte("+patch line\r\n")) {
		t.Errorf("patch body not preserved in part 1:\n%s", part1)
	}
	if bytes.Contains(part1, []byte("Subject:")) {
		t.Errorf("envelope header leaked into part 1:\n%s", part1)
	}
	verifyWithGPG(t, gpgExe, home, sig, part1, boundary)
}

// TestEndToEnd_Delivery runs the full command on a hand-crafted message:
// config -> sign -> decrypt password -> SMTP. Always runs (no git needed).
func TestEndToEnd_Delivery(t *testing.T) {
	gpgExe := requireGPG(t)
	home, fpr := gpgtest.SetupKey(t)
	dir := t.TempDir()

	pwFile := filepath.Join(dir, "smtp.gpg")
	encryptToFile(t, gpgExe, home, fpr, pwFile, []byte("s3cret"))

	stub := smtptest.New(t, false)
	defer stub.Close()
	t.Setenv("GGS_CONFIG", writeConfig(t, dir, stub.Port(), pwFile, gpgExe, home, fpr))

	var stdout, stderr bytes.Buffer
	if err := run([]string{"list@example.org"}, bytes.NewReader([]byte(gitPatch)), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}

	boundary, part1, sig := splitSigned(stub.Data())
	if !bytes.Contains(part1, []byte("+patch line\r\n")) {
		t.Errorf("patch body not preserved in delivered message:\n%s", part1)
	}
	verifyWithGPG(t, gpgExe, home, sig, part1, boundary)
}

// TestEndToEnd_RealGitPatch generates a patch with real git (git format-patch)
// and runs it through the FULL pipeline (config -> sign -> password -> SMTP).
// This validates that the parser/signer handle git's actual output, not a
// hand-crafted approximation.
func TestEndToEnd_RealGitPatch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	gpgExe := requireGPG(t)

	// Build a real patch with git.
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	runGit(t, repo, "config", "user.name", "Dev")
	runGit(t, repo, "config", "user.email", "dev@example.org")
	runGit(t, repo, "config", "commit.gpgsign", "false") // don't GPG-sign test commits
	mustWrite(t, filepath.Join(repo, "foo.txt"), []byte("original\n"))
	runGit(t, repo, "add", "foo.txt")
	runGit(t, repo, "commit", "-q", "-m", "add foo")
	mustWrite(t, filepath.Join(repo, "foo.txt"), []byte("modified\n"))
	runGit(t, repo, "add", "foo.txt")
	runGit(t, repo, "commit", "-q", "-m", "modify foo")

	patch := runGitOut(t, repo, "format-patch", "-1", "HEAD", "--stdout")
	// git send-email strips the mbox "From " envelope line; mimic that.
	msg := stripMboxEnvelope(patch)
	if !bytes.Contains(msg, []byte("Subject: [PATCH")) {
		t.Fatalf("unexpected format-patch output:\n%s", msg)
	}
	// Note: ASCII patches have no Content-Type (git adds it only for non-ASCII
	// and when sending via send-email); this case exercises part 1 with implied
	// text/plain, which the tool must handle.

	// Full pipeline with real git input.
	home, fpr := gpgtest.SetupKey(t)
	dir := t.TempDir()
	pwFile := filepath.Join(dir, "smtp.gpg")
	encryptToFile(t, gpgExe, home, fpr, pwFile, []byte("s3cret"))

	stub := smtptest.New(t, false)
	defer stub.Close()
	t.Setenv("GGS_CONFIG", writeConfig(t, dir, stub.Port(), pwFile, gpgExe, home, fpr))

	var stdout, stderr bytes.Buffer
	if err := run([]string{"rcpt@example.org"}, bytes.NewReader(msg), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}

	delivered := stub.Data()
	if !bytes.Contains(delivered, []byte("multipart/signed")) {
		t.Fatalf("delivered message is not multipart/signed:\n%s", delivered)
	}
	boundary, part1, sig := splitSigned(delivered)

	// The transmitted part 1 must equal exactly what was signed.
	dbgMsg, _ := message.ReadMessage(bytes.NewReader(msg))
	_, signedContent := mime.Split(dbgMsg)
	if !bytes.Equal(part1, signedContent) {
		t.Errorf("transmitted part 1 != signed content\npart1: %q\ncontent: %q", part1, signedContent)
	}

	// The real diff body must survive the whole pipeline (content intact).
	if !bytes.Contains(part1, []byte("-original")) || !bytes.Contains(part1, []byte("+modified")) {
		t.Errorf("real diff body not preserved in part 1:\n%s", part1)
	}
	// Envelope headers must stay on the outer message, out of the signed part.
	if bytes.Contains(part1, []byte("Subject:")) {
		t.Errorf("envelope header leaked into part 1:\n%s", part1)
	}
	verifyWithGPG(t, gpgExe, home, sig, part1, boundary)
}

// --- helpers ---

func mustWrite(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func encryptToFile(t *testing.T, gpgExe, home, fpr, outPath string, plaintext []byte) {
	t.Helper()
	enc := exec.Command(gpgExe, "--batch", "--armor", "--encrypt", "--recipient", fpr, "-o", outPath)
	enc.Env = gpg.Env(home)
	enc.Stdin = bytes.NewReader(plaintext)
	if out, err := enc.CombinedOutput(); err != nil {
		t.Fatalf("gpg --encrypt: %v\n%s", err, out)
	}
}

func writeConfig(t *testing.T, dir string, port int, pwFile, gpgExe, home, fpr string) string {
	t.Helper()
	cfgPath := filepath.Join(dir, "config.json")
	cfgJSON := fmt.Sprintf(`{
  "smtp": {"host": "127.0.0.1", "port": %d, "username": "alice", "password_file": %q},
  "openpgp": {"executable": %q, "homedir": %q, "key": %q}
}`, port, pwFile, gpgExe, home, fpr)
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return cfgPath
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func runGitOut(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("git %v: %v\n%s", args, err, ee.Stderr)
		}
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// stripMboxEnvelope removes a leading mbox "From " envelope line (which
// git send-email also strips before handing the message to the sendmail
// program). A "From:" header (with colon) is left untouched.
func stripMboxEnvelope(b []byte) []byte {
	nl := bytes.IndexByte(b, '\n')
	if nl < 0 {
		return b
	}
	if bytes.HasPrefix(b, []byte("From ")) {
		return b[nl+1:]
	}
	return b
}

func verifyWithGPG(t *testing.T, gpgExe, home string, sig, part1 []byte, boundary string) {
	t.Helper()
	dir := t.TempDir()
	sigFile := filepath.Join(dir, "sig.asc")
	dataFile := filepath.Join(dir, "content")
	if err := os.WriteFile(sigFile, sig, 0o600); err != nil {
		t.Fatalf("write sig: %v", err)
	}
	if err := os.WriteFile(dataFile, part1, 0o600); err != nil {
		t.Fatalf("write content: %v", err)
	}
	cmd := exec.Command(gpgExe, "--batch", "--verify", sigFile, dataFile)
	cmd.Env = gpg.Env(home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gpg --verify failed: %v\n%s\nboundary=%s", err, out, boundary)
	}
	if !bytes.Contains(out, []byte("Good signature")) {
		t.Fatalf("no Good signature:\n%s", out)
	}
}

// splitSigned extracts the boundary, the verbatim part 1 (signed content), and
// the signature body from an assembled multipart/signed message.
func splitSigned(out []byte) (boundary string, part1, sig []byte) {
	boundary = extractBoundary(out)
	open := []byte("--" + boundary + "\r\n")
	sep := []byte("\r\n--" + boundary + "\r\n")

	s := bytes.Index(out, open) + len(open)
	e := bytes.Index(out[s:], sep) + s
	part1 = out[s:e]

	s2 := e + len(sep)
	closeSep := []byte("\r\n--" + boundary + "--")
	e2 := bytes.Index(out[s2:], closeSep) + s2
	sig = stripPartHeaders(out[s2:e2])
	return boundary, part1, sig
}

func extractBoundary(out []byte) string {
	s := string(out)
	const marker = `boundary="`
	i := strings.Index(s, marker)
	if i < 0 {
		return ""
	}
	rest := s[i+len(marker):]
	if j := strings.Index(rest, `"`); j >= 0 {
		return rest[:j]
	}
	return ""
}

// stripPartHeaders returns the body of a MIME part (after the header block).
func stripPartHeaders(part []byte) []byte {
	if i := bytes.Index(part, []byte("\r\n\r\n")); i >= 0 {
		return part[i+4:]
	}
	if i := bytes.Index(part, []byte("\n\n")); i >= 0 {
		return part[i+2:]
	}
	return part
}
