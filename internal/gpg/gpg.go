// Package gpg holds shared helpers for invoking GnuPG.
package gpg

import (
	"os"
	"strings"
)

// Env returns the process environment with GNUPGHOME set to homedir, replacing
// any existing value. An empty homedir returns the environment unchanged.
func Env(homedir string) []string {
	if homedir == "" {
		return os.Environ()
	}
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GNUPGHOME=") {
			out = append(out, kv)
		}
	}
	return append(out, "GNUPGHOME="+homedir)
}
