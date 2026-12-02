package api

import (
	"regexp"
	"strings"
)

// hostnameRe is the hostname check from the spec (section 10.3).
var hostnameRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,252})$`)

// usernameRe allows normal Unix names and some directory style names.
var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.@-]{0,63}$`)

// addressRe allows host names, IPv4 and (bracketed) IPv6 addresses.
var addressRe = regexp.MustCompile(`^[a-zA-Z0-9.:\[\]-]{1,255}$`)

// ValidHostname reports whether s is a valid hostname.
func ValidHostname(s string) bool { return hostnameRe.MatchString(s) }

// ValidUsername reports whether s is a valid account user name.
func ValidUsername(s string) bool { return usernameRe.MatchString(s) }

// ValidAddress reports whether s is a valid address override.
func ValidAddress(s string) bool { return addressRe.MatchString(s) }

// cleanOptional trims s and returns nil for an empty value.
func cleanOptional(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}
