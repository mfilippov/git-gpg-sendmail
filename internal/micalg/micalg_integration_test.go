//go:build integration

package micalg

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
	"github.com/mfilippov/git-gpg-sendmail/internal/gpg/gpgtest"
)

// signDetached signs data with the given key, optionally forcing a digest
// algorithm, and returns the armored detached signature.
func signDetached(t *testing.T, home, fpr, digestAlgo string, data []byte) []byte {
	t.Helper()
	gpgExe := gpgtest.Executable()
	args := []string{"--batch", "--local-user", fpr, "--armor", "--detach-sign", "-o", "-"}
	if digestAlgo != "" {
		args = append(args, "--digest-algo", digestAlgo)
	}
	cmd := exec.Command(gpgExe, args...)
	cmd.Env = gpg.Env(home)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("gpg --detach-sign (%s): %v\n%s", digestAlgo, err, ee.Stderr)
		}
		t.Fatalf("gpg --detach-sign (%s): %v", digestAlgo, err)
	}
	return out
}

func TestDetectIntegration(t *testing.T) {
	gpgExe := gpgtest.Executable()
	if _, err := exec.LookPath(gpgExe); err != nil {
		t.Skipf("gpg not found (%s): %v", gpgExe, err)
	}
	home, fpr := gpgtest.SetupKey(t)
	data := []byte("Subject: [PATCH] demo\n\n+unchanged patch line\n")

	// Forced SHA-256 -> pgp-sha256.
	if got, err := Detect(gpgExe, home, signDetached(t, home, fpr, "SHA256", data)); err != nil {
		t.Fatalf("Detect SHA256: %v", err)
	} else if got != "pgp-sha256" {
		t.Errorf("Detect SHA256 = %q; want pgp-sha256", got)
	}

	// Forced SHA-512 -> pgp-sha512.
	if got, err := Detect(gpgExe, home, signDetached(t, home, fpr, "SHA512", data)); err != nil {
		t.Fatalf("Detect SHA512: %v", err)
	} else if got != "pgp-sha512" {
		t.Errorf("Detect SHA512 = %q; want pgp-sha512", got)
	}

	// Default algorithm (chosen by gpg/key): Detect must still succeed and
	// return a non-empty micalg, whatever gpg picked.
	if got, err := Detect(gpgExe, home, signDetached(t, home, fpr, "", data)); err != nil {
		t.Fatalf("Detect default: %v", err)
	} else if got == "" {
		t.Error("Detect default returned empty micalg")
	}
}
