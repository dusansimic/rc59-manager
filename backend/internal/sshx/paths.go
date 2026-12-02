package sshx

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// ExpandPath replaces {home}, {user} and {host} in tmpl. The result must be
// absolute and must have no ".." segment. It is cleaned (no "//" or "/./").
func ExpandPath(tmpl, home, user, host string) (string, error) {
	for _, v := range []struct{ name, val string }{{"user", user}, {"host", host}} {
		if strings.ContainsAny(v.val, "/\x00") || v.val == ".." {
			return "", fmt.Errorf("{%s} value %q is not usable in a path", v.name, v.val)
		}
	}
	out := strings.NewReplacer("{home}", home, "{user}", user, "{host}", host).Replace(tmpl)
	switch {
	case strings.ContainsRune(out, 0):
		return "", errors.New("path has a NUL character")
	case !strings.HasPrefix(out, "/"):
		return "", fmt.Errorf("path %q is not absolute", out)
	case hasDotDot(out):
		return "", fmt.Errorf("path %q has a '..' segment", out)
	}
	return path.Clean(out), nil
}

var denyExact = []string{
	"/", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32",
	"/opt", "/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var",
}

// CleanPathAllowed is the local part of the clean safety check (spec 8.5).
// p must be absolute, without "..", and not a system folder or inside one.
// Folders inside /home are allowed here; the remote script checks that the
// path is inside the target home.
func CleanPathAllowed(p string) error {
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("path %q is not absolute", p)
	}
	if strings.ContainsRune(p, 0) {
		return errors.New("path has a NUL character")
	}
	if hasDotDot(p) {
		return fmt.Errorf("path %q has a '..' segment", p)
	}
	c := path.Clean(p)
	for _, d := range denyExact {
		if c == d {
			return fmt.Errorf("path %q is a system folder", c)
		}
		if d != "/" && d != "/home" && strings.HasPrefix(c, d+"/") {
			return fmt.Errorf("path %q is inside the system folder %s", c, d)
		}
	}
	return nil
}
