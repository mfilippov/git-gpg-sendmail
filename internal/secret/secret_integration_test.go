//go:build integration

package secret

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
	"github.com/mfilippov/git-gpg-sendmail/internal/gpg/gpgtest"
)

// encryptFile encrypts plaintext to outPath for the given recipient.
func encryptFile(t *testing.T, gpgExe, home, fpr, outPath string, plaintext []byte) {
	t.Helper()
	cmd := exec.Command(gpgExe, "--batch", "--armor", "--encrypt", "--recipient", fpr, "-o", outPath)
	cmd.Env = gpg.Env(home)
	cmd.Stdin = bytes.NewReader(plaintext)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gpg --encrypt: %v\n%s", err, out)
	}
}

func TestGetIntegration_RoundTrip(t *testing.T) {
	gpgExe := gpgtest.Executable()
	if _, err := exec.LookPath(gpgExe); err != nil {
		t.Skipf("gpg not found (%s): %v", gpgExe, err)
	}
	home, fpr := gpgtest.SetupKey(t)
	dir := t.TempDir()
	secretFile := filepath.Join(dir, "smtp.gpg")

	want := []byte("s3cret-p@ss")
	encryptFile(t, gpgExe, home, fpr, secretFile, want)

	store, err := New(Options{Executable: gpgExe, Homedir: home, PasswordFile: secretFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := store.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("Get = %q; want %q", got, want)
	}
}

// A secret stored with a trailing newline (e.g. created via echo) is returned
// without it.
func TestGetIntegration_TrimsTrailingNewline(t *testing.T) {
	gpgExe := gpgtest.Executable()
	if _, err := exec.LookPath(gpgExe); err != nil {
		t.Skipf("gpg not found (%s): %v", gpgExe, err)
	}
	home, fpr := gpgtest.SetupKey(t)
	dir := t.TempDir()
	secretFile := filepath.Join(dir, "smtp.gpg")

	encryptFile(t, gpgExe, home, fpr, secretFile, []byte("s3cret\n"))
	store, _ := New(Options{Executable: gpgExe, Homedir: home, PasswordFile: secretFile})
	got, err := store.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if want := []byte("s3cret"); !bytes.Equal(got, want) {
		t.Errorf("Get = %q; want %q (trailing newline not trimmed)", got, want)
	}
}
