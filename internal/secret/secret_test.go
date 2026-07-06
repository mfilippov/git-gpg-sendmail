package secret

import "testing"

func TestNew_RequiresPasswordFile(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("expected error for empty password_file")
	}
}

func TestNew_DefaultExecutable(t *testing.T) {
	s, err := New(Options{PasswordFile: "/tmp/x.gpg"})
	if err != nil {
		t.Fatal(err)
	}
	if s.opts.Executable != "gpg" {
		t.Errorf("default executable = %q; want gpg", s.opts.Executable)
	}
}

func TestGet_MissingExecutable(t *testing.T) {
	s, err := New(Options{Executable: "/no/such/gpg-binary-xyz", PasswordFile: "/tmp/x.gpg"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(); err == nil {
		t.Fatal("expected error when gpg executable is missing")
	}
}

func TestTrimOneTrailingNewline(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"abc", "abc"},
		{"abc\n", "abc"},
		{"abc\r\n", "abc"},
		{"abc\n\n", "abc\n"}, // only one terminator trimmed
	}
	for _, c := range cases {
		got := string(trimOneTrailingNewline([]byte(c.in)))
		if got != c.want {
			t.Errorf("trim(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}
