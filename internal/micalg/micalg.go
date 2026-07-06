// Package micalg resolves the RFC 3156 "micalg" parameter for an OpenPGP
// detached signature.
//
// RFC 3156 requires the multipart/signed Content-Type to carry
//
//	micalg=pgp-<hash>
//
// where <hash> names the algorithm actually used to compute the signature.
// Because gpg selects the hash based on the signing key's preferences and its
// own defaults (and may pick, say, SHA-512 rather than SHA-256), the value
// cannot be assumed — it is read back from the signature gpg produces.
package micalg

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"

	"github.com/mfilippov/git-gpg-sendmail/internal/gpg"
)

// FromID maps an OpenPGP hash-algorithm identifier (RFC 4880 §9.4) to the
// corresponding RFC 3156 micalg string. MD5 (1) and SHA-1 (2) are deliberately
// unsupported; the boolean is false for those and any unknown id.
func FromID(id int) (string, bool) {
	switch id {
	case 8:
		return "pgp-sha256", true
	case 9:
		return "pgp-sha384", true
	case 10:
		return "pgp-sha512", true
	case 11:
		return "pgp-sha224", true
	default:
		return "", false
	}
}

var digestAlgoRe = regexp.MustCompile(`digest algo (\d+)`)

// Detect determines the micalg of an OpenPGP detached signature by asking gpg
// which hash it used.
//
// It runs "gpg --list-packets", feeding signature on stdin, and parses the
// "digest algo N" line from the output. gpgExecutable is the path to gpg;
// homedir overrides GNUPGHOME (empty uses the default keyring).
func Detect(gpgExecutable, homedir string, signature []byte) (string, error) {
	cmd := exec.Command(gpgExecutable, "--batch", "--list-packets")
	cmd.Stdin = bytes.NewReader(signature)
	cmd.Env = gpg.Env(homedir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gpg --list-packets failed: %w\n%s", err, out)
	}

	m := digestAlgoRe.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("no digest algorithm reported by gpg:\n%s", out)
	}
	id, err := strconv.Atoi(string(m[1]))
	if err != nil {
		return "", fmt.Errorf("parse digest algo %q: %w", m[1], err)
	}
	alg, ok := FromID(id)
	if !ok {
		return "", fmt.Errorf("unsupported digest algorithm id %d", id)
	}
	return alg, nil
}
