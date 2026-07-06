//go:build integration

package signer

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
	"github.com/mfilippov/git-gpg-sendmail/internal/gpg/gpgtest"
	"github.com/mfilippov/git-gpg-sendmail/internal/micalg"
)

func TestSignIntegration(t *testing.T) {
	gpgExe := gpgtest.Executable()
	if _, err := exec.LookPath(gpgExe); err != nil {
		t.Skipf("gpg not found (%s): %v", gpgExe, err)
	}
	home, fpr := gpgtest.SetupKey(t)

	s := New(Options{Executable: gpgExe, Homedir: home, Key: fpr})
	data := []byte("Subject: [PATCH] demo\n\n+unchanged patch line\n")

	sig, err := s.Sign(data)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	if !strings.Contains(string(sig), "BEGIN PGP SIGNATURE") {
		t.Errorf("signature is not armored:\n%s", sig)
	}
	verifyGoodSignature(t, gpgExe, home, sig, data)

	// The produced signature is consumable by micalg.Detect.
	if _, err := micalg.Detect(gpgExe, home, sig); err != nil {
		t.Errorf("micalg.Detect: %v", err)
	}
}

func verifyGoodSignature(t *testing.T, gpgExe, home string, sig, data []byte) {
	t.Helper()
	dir := t.TempDir()
	sigFile := filepath.Join(dir, "sig.asc")
	dataFile := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(sigFile, sig, 0o600); err != nil {
		t.Fatalf("write sig: %v", err)
	}
	if err := os.WriteFile(dataFile, data, 0o600); err != nil {
		t.Fatalf("write data: %v", err)
	}
	cmd := exec.Command(gpgExe, "--batch", "--verify", sigFile, dataFile)
	cmd.Env = gpg.Env(home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gpg --verify failed: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("Good signature")) {
		t.Fatalf("no Good signature in output:\n%s", out)
	}
}
