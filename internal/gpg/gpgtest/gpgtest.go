// Package gpgtest provides shared test helpers for code that exercises GnuPG.
package gpgtest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
)

// Executable returns the gpg binary to use in tests, honoring the GGS_GPG
// environment variable (defaults to "gpg"). On Windows, set GGS_GPG to a native
// gpg.exe when the "gpg" on PATH is the MSYS build.
func Executable() string {
	if e := os.Getenv("GGS_GPG"); e != "" {
		return e
	}
	return "gpg"
}

// SetupKey creates a disposable GNUPGHOME holding a no-passphrase RSA key and
// returns the directory and the key fingerprint. It calls t.Fatal on failure.
func SetupKey(t testing.TB) (home, fpr string) {
	t.Helper()
	home = t.TempDir()
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatalf("chmod home: %v", err)
	}
	keygen := []byte("%no-protection\n" +
		"Key-Type: RSA\n" +
		"Key-Length: 2048\n" +
		"Subkey-Type: RSA\n" +
		"Subkey-Length: 2048\n" +
		"Name-Real: Test\n" +
		"Name-Email: test@git-gpg-sendmail.local\n" +
		"Expire-Date: 0\n" +
		"%commit\n")
	kf := filepath.Join(home, "keygen")
	if err := os.WriteFile(kf, keygen, 0o600); err != nil {
		t.Fatalf("write keygen file: %v", err)
	}

	gen := exec.Command(Executable(), "--batch", "--generate-key", kf)
	gen.Env = gpg.Env(home)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("gpg --generate-key: %v\n%s", err, out)
	}

	list := exec.Command(Executable(), "--list-secret-keys", "--with-colons")
	list.Env = gpg.Env(home)
	out, err := list.Output()
	if err != nil {
		t.Fatalf("gpg --list-secret-keys: %v", err)
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if !bytes.HasPrefix(line, []byte("fpr:")) {
			continue
		}
		fields := bytes.Split(line, []byte(":"))
		if len(fields) > 9 {
			fpr = string(fields[9])
		}
	}
	if fpr == "" {
		t.Fatal("could not find key fingerprint")
	}
	return home, fpr
}
