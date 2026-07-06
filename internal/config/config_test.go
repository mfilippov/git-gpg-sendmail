package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return p
}

func TestLoad(t *testing.T) {
	p := writeTempConfig(t, `{
		"smtp": {
			"host": "smtp.example.org",
			"port": 587,
			"username": "alice@example.org",
			"password_file": "/home/alice/smtp.gpg",
			"starttls": true
		},
		"openpgp": {
			"executable": "gpg",
			"homedir": "/home/alice/.gnupg",
			"key": "ABCDEF0123456789"
		}
	}`)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTP.Host != "smtp.example.org" {
		t.Errorf("host = %q", c.SMTP.Host)
	}
	if c.SMTP.Port != 587 {
		t.Errorf("port = %d", c.SMTP.Port)
	}
	if !c.SMTP.StartTLS {
		t.Error("starttls = false")
	}
	if c.OpenPGP.Key != "ABCDEF0123456789" {
		t.Errorf("key = %q", c.OpenPGP.Key)
	}
}

func TestLoad_Defaults(t *testing.T) {
	// No executable and no port: defaults applied.
	p := writeTempConfig(t, `{"smtp":{"host":"h","starttls":true},"openpgp":{"key":"K"}}`)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.OpenPGP.Executable != "gpg" {
		t.Errorf("default executable = %q; want gpg", c.OpenPGP.Executable)
	}
	if c.SMTP.Port != 587 {
		t.Errorf("default port (starttls) = %d; want 587", c.SMTP.Port)
	}

	p2 := writeTempConfig(t, `{"smtp":{"host":"h"},"openpgp":{"key":"K"}}`)
	c2, _ := Load(p2)
	if c2.SMTP.Port != 25 {
		t.Errorf("default port (no starttls) = %d; want 25", c2.SMTP.Port)
	}
}

func TestLoad_MalformedJSON(t *testing.T) {
	p := writeTempConfig(t, `{not json`)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

func TestLoad_MissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestExpand(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	c := &Config{
		OpenPGP: OpenPGP{Homedir: "~/.gnupg"},
		SMTP:    SMTP{PasswordFile: "~/smtp.gpg"},
	}
	if err := c.Expand(); err != nil {
		t.Fatal(err)
	}
	if c.OpenPGP.Homedir != filepath.Join(home, ".gnupg") {
		t.Errorf("homedir = %q; want %q", c.OpenPGP.Homedir, filepath.Join(home, ".gnupg"))
	}
	if c.SMTP.PasswordFile != filepath.Join(home, "smtp.gpg") {
		t.Errorf("password_file = %q; want %q", c.SMTP.PasswordFile, filepath.Join(home, "smtp.gpg"))
	}
}

func TestExpand_AbsoluteUnchanged(t *testing.T) {
	c := &Config{OpenPGP: OpenPGP{Homedir: "/etc/gnupg"}, SMTP: SMTP{PasswordFile: "/var/secrets/smtp.gpg"}}
	if err := c.Expand(); err != nil {
		t.Fatal(err)
	}
	if c.OpenPGP.Homedir != "/etc/gnupg" || c.SMTP.PasswordFile != "/var/secrets/smtp.gpg" {
		t.Error("absolute paths should be unchanged")
	}
}
