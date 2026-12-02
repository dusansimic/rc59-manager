package api

import (
	"strings"
	"testing"
)

func TestValidHostname(t *testing.T) {
	ok := []string{"rc101", "a", "RC1", "rc1.lab.example.org", "1pc", "a-b", "a.b-c", strings.Repeat("a", 253)}
	bad := []string{"", "-rc1", ".rc1", "rc 1", "rc_1", "rc1/..", "rc1\n", "réc", strings.Repeat("a", 254), "a;rm"}
	for _, s := range ok {
		if !ValidHostname(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range bad {
		if ValidHostname(s) {
			t.Errorf("%q should be invalid", s)
		}
	}
}

func TestValidUsernameAddress(t *testing.T) {
	for _, s := range []string{"teacher", "student1", "a.b-c_d", "_x", "user@domain"} {
		if !ValidUsername(s) {
			t.Errorf("username %q should be valid", s)
		}
	}
	for _, s := range []string{"", "-x", "a b", "a;b", "$(x)", "a'b"} {
		if ValidUsername(s) {
			t.Errorf("username %q should be invalid", s)
		}
	}
	for _, s := range []string{"10.0.0.5", "rc101.lan", "[::1]", "fe80::1"} {
		if !ValidAddress(s) {
			t.Errorf("address %q should be valid", s)
		}
	}
	for _, s := range []string{"", "a b", "a;b", "a/b"} {
		if ValidAddress(s) {
			t.Errorf("address %q should be invalid", s)
		}
	}
}
