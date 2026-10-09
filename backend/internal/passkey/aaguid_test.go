package passkey

import (
	"testing"

	"github.com/google/uuid"
)

func TestDisplayName(t *testing.T) {
	icloud := uuid.MustParse("fbfc3007-154e-4ecc-8c0b-6e020557d7bd")
	cases := []struct {
		name   string
		aaguid []byte
		want   string
	}{
		{"known", icloud[:], "Passkey · iCloud Keychain"},
		{"zero", make([]byte, 16), "Passkey"},
		{"nil", nil, "Passkey"},
		{"short", []byte{1, 2, 3}, "Passkey"},
	}
	for _, tc := range cases {
		if got := DisplayName(tc.aaguid); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
