// Package signer produces OpenPGP detached signatures via the gpg CLI.
//
// The signer invokes gpg in --batch mode; the signing key's passphrase is
// supplied by gpg-agent / pinentry, never through git-gpg-sendmail.
package signer

import (
	"bytes"
	"fmt"
	"os/exec"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
)

// Signer produces an OpenPGP detached signature over data.
type Signer interface {
	Sign(data []byte) ([]byte, error)
}

// Options configures a GPGSigner.
type Options struct {
	Executable string // path to gpg; defaults to "gpg"
	Homedir    string // GNUPGHOME override; empty uses the default keyring
	Key        string // key id/fingerprint/email passed to --local-user
}

// GPGSigner signs data by invoking gpg.
type GPGSigner struct {
	opts Options
}

// New returns a GPGSigner with the given options. An empty Executable defaults
// to "gpg".
func New(opts Options) *GPGSigner {
	if opts.Executable == "" {
		opts.Executable = "gpg"
	}
	return &GPGSigner{opts: opts}
}

// Sign produces an armored detached OpenPGP signature over data.
func (s *GPGSigner) Sign(data []byte) ([]byte, error) {
	args := []string{"--batch", "--armor", "--detach-sign"}
	if s.opts.Key != "" {
		args = append(args, "--local-user", s.opts.Key)
	}

	cmd := exec.Command(s.opts.Executable, args...)
	cmd.Stdin = bytes.NewReader(data)
	cmd.Env = gpg.Env(s.opts.Homedir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gpg --detach-sign failed: %w: %s", err, stderr.String())
	}
	if stdout.Len() == 0 {
		return nil, fmt.Errorf("gpg produced no signature (stderr: %s)", stderr.String())
	}
	return stdout.Bytes(), nil
}
