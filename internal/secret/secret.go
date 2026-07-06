// Package secret resolves secrets (the SMTP password) from a GPG-encrypted
// file via the gpg CLI.
//
// The same gpg and signing key used elsewhere unlock the file: gpg-agent is
// typically already unlocked from signing, so decrypting the password adds no
// second passphrase prompt. Path expansion ("~") is the caller's responsibility
// — see internal/config, which is the loader that expands paths.
package secret

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
)

// SecretStore provides a secret (e.g. the SMTP password).
type SecretStore interface {
	Get() ([]byte, error)
}

// Options configures a GPGSecretStore.
type Options struct {
	Executable   string // path to gpg; defaults to "gpg"
	Homedir      string // GNUPGHOME override; empty uses the default keyring
	PasswordFile string // path to a GPG-encrypted file (already expanded)
}

// GPGSecretStore reads a secret by decrypting a GPG-encrypted file.
type GPGSecretStore struct {
	opts Options
}

// New returns a GPGSecretStore. PasswordFile is required.
func New(opts Options) (*GPGSecretStore, error) {
	if opts.PasswordFile == "" {
		return nil, errors.New("password_file is required")
	}
	if opts.Executable == "" {
		opts.Executable = "gpg"
	}
	return &GPGSecretStore{opts: opts}, nil
}

// Get decrypts the password file and returns the secret. A single trailing
// line terminator (CRLF or LF) is trimmed defensively.
func (s *GPGSecretStore) Get() ([]byte, error) {
	cmd := exec.Command(s.opts.Executable, "--batch", "--decrypt", s.opts.PasswordFile)
	cmd.Env = gpg.Env(s.opts.Homedir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gpg --decrypt failed: %w: %s", err, stderr.String())
	}
	return trimOneTrailingNewline(stdout.Bytes()), nil
}

// trimOneTrailingNewline removes at most one trailing CRLF or LF.
func trimOneTrailingNewline(b []byte) []byte {
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
		if n = len(b); n > 0 && b[n-1] == '\r' {
			b = b[:n-1]
		}
	}
	return b
}
