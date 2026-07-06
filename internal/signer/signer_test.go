package signer

import "testing"

func TestNew_DefaultExecutable(t *testing.T) {
	if s := New(Options{}); s.opts.Executable != "gpg" {
		t.Errorf("default executable = %q; want gpg", s.opts.Executable)
	}
}

func TestNew_KeepsExplicitExecutable(t *testing.T) {
	s := New(Options{Executable: "/opt/gpg"})
	if s.opts.Executable != "/opt/gpg" {
		t.Errorf("executable = %q; want /opt/gpg", s.opts.Executable)
	}
}

// Sign must surface a clear error when the gpg binary does not exist, rather
// than producing a bogus signature.
func TestSign_MissingExecutable(t *testing.T) {
	s := New(Options{Executable: "/no/such/gpg-binary-xyz"})
	if _, err := s.Sign([]byte("data")); err == nil {
		t.Fatal("expected error when gpg executable is missing")
	}
}
