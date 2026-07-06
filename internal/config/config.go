// Package config loads git-gpg-sendmail configuration from a JSON file, with
// "~" path expansion and defaults.
//
// The config file location defaults to
// ~/.config/git-gpg-sendmail/config.json and may be overridden via the
// GGS_CONFIG environment variable. The caller runs Load then Expand.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config is the full configuration.
type Config struct {
	SMTP    SMTP    `json:"smtp"`
	OpenPGP OpenPGP `json:"openpgp"`
}

// SMTP holds relay settings.
type SMTP struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	PasswordFile string `json:"password_file"`
	StartTLS     bool   `json:"starttls"`
}

// OpenPGP holds the signing/decryption backend settings.
type OpenPGP struct {
	Executable string `json:"executable"` // path to gpg; defaults to "gpg"
	Homedir    string `json:"homedir"`    // GNUPGHOME override; "~" is expanded
	Key        string `json:"key"`        // signing key id/fingerprint/email
}

// Load reads and parses the config file at path, then applies defaults.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	c.applyDefaults()
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.OpenPGP.Executable == "" {
		c.OpenPGP.Executable = "gpg"
	}
	if c.SMTP.Port == 0 {
		if c.SMTP.StartTLS {
			c.SMTP.Port = 587
		} else {
			c.SMTP.Port = 25
		}
	}
}

// Expand resolves a leading "~" in OpenPGP.Homedir and SMTP.PasswordFile.
func (c *Config) Expand() error {
	h, err := expandHome(c.OpenPGP.Homedir)
	if err != nil {
		return fmt.Errorf("expand openpgp.homedir: %w", err)
	}
	c.OpenPGP.Homedir = h

	p, err := expandHome(c.SMTP.PasswordFile)
	if err != nil {
		return fmt.Errorf("expand smtp.password_file: %w", err)
	}
	c.SMTP.PasswordFile = p
	return nil
}

// expandHome replaces a leading "~" or "~/" with the user's home directory. A
// path that does not start with "~" is returned unchanged.
func expandHome(path string) (string, error) {
	if path == "" || path[0] != '~' {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if path == "~" {
		return home, nil
	}
	if path[1] == '/' || path[1] == filepath.Separator {
		return filepath.Join(home, path[2:]), nil
	}
	// "~user" style is not supported; return unchanged.
	return path, nil
}
