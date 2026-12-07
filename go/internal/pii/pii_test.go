package pii

import (
	"strings"
	"testing"
)

func TestMaskPII(t *testing.T) {
	cases := []struct {
		input, contains string
		pii             bool
	}{
		{"contact alice@example.com now", "alice@example.com", false},
		{"call 13812345678", "13812345678", false},
		{"key sk-abcdefghijklmnopqrstuvwxyz012345", "sk-abcdefghijklmnopqrstuvwxyz012345", false},
		{"card 6222021234567890123", "6222021234567890123", false},
		{"nothing sensitive", "nothing sensitive", true},
		{"", "", true},
	}
	for _, tc := range cases {
		masked := Mask(tc.input)
		if strings.Contains(masked, tc.contains) && tc.input != tc.contains {
			t.Fatalf("mask left %q in %q", tc.contains, masked)
		}
		if got := Contains(tc.input); got != !tc.pii {
			t.Fatalf("Contains(%q) = %v", tc.input, got)
		}
	}
	if masked := Mask("mail bob@test.org"); !strings.Contains(masked, "b***@****.org") {
		t.Fatalf("mask = %q", masked)
	}
}
