package gpg

import "testing"

func TestEnv_ReplacesExisting(t *testing.T) {
	t.Setenv("GNUPGHOME", "/old")
	got := Env("/new")
	for _, kv := range got {
		if kv == "GNUPGHOME=/old" {
			t.Error("old GNUPGHOME not replaced")
		}
	}
	has := false
	for _, kv := range got {
		if kv == "GNUPGHOME=/new" {
			has = true
		}
	}
	if !has {
		t.Error("GNUPGHOME=/new not present")
	}
}

func TestEnv_EmptyLeavesUnchanged(t *testing.T) {
	t.Setenv("GNUPGHOME", "/keep")
	for _, kv := range Env("") {
		if kv == "GNUPGHOME=/keep" {
			return
		}
	}
	t.Error("empty homedir should leave GNUPGHOME unchanged")
}
