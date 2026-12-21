package internalclient

import "testing"

func TestExtractUserIDSearchPrefix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"b", ""},
		{"1b", ""},
		{"12", ""},
		{"pump", ""},
		{"deadbeef", "deadbeef"},
		{"A3F8C21B", "a3f8c21b"},
		{"#a3f8", "a3f8"},
		{"#A3F8C21B", "a3f8c21b"},
		{"#nothex", ""},
		{"12345678-1234-5678-9abc-def012345678", "12345678123456789abcdef012345678"},
		{"deadbeef1", ""}, // 9 hex chars without '#' is not an 8-char ref or full UUID
	}
	for _, tc := range cases {
		if got := ExtractUserIDSearchPrefix(tc.in); got != tc.want {
			t.Errorf("ExtractUserIDSearchPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
