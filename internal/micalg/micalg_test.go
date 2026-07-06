package micalg

import "testing"

func TestFromID(t *testing.T) {
	tests := []struct {
		id     int
		want   string
		wantOK bool
	}{
		{8, "pgp-sha256", true},
		{9, "pgp-sha384", true},
		{10, "pgp-sha512", true},
		{11, "pgp-sha224", true},
		{1, "", false},  // MD5 - unsupported
		{2, "", false},  // SHA-1 - unsupported
		{0, "", false},  // unknown
		{99, "", false}, // unknown
	}
	for _, tt := range tests {
		got, ok := FromID(tt.id)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("FromID(%d) = (%q, %v); want (%q, %v)",
				tt.id, got, ok, tt.want, tt.wantOK)
		}
	}
}
