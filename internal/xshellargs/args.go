// Package xshellargs parses the xShell-style command line that bastion
// systems use to launch an SSH client.
//
// Format (hosts from the documentation ranges, see RFC 5737):
//
//	xshell.exe -newtab 192.0.2.10 -url ssh://<token>:''@198.51.100.20:2222
//
//	  - -newtab names the real target machine behind the bastion. It is only
//	    used for display (window title); the SSH connection goes to the host in
//	    the -url option.
//	  - -url carries the ssh URL. Bastions put a one-time session token (a UUID)
//	    in the user field and, at least in the observed case, an empty password
//	    written as '' (two single quotes). A real password may or may not be
//	    present, so both are handled.
package xshellargs

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// DefaultPort is used when the URL carries no explicit port.
const DefaultPort = 22

// ErrNoURL is returned by Parse when the command line carries no -url option.
// Callers may fall back to another interpretation of the arguments.
var ErrNoURL = errors.New("no -url argument")

// Config is the result of parsing a bastion-style command line.
type Config struct {
	// TargetHost is the host named after -newtab: the real machine behind the
	// bastion. May be empty. Only used for display.
	TargetHost string
	// User is the login name from the ssh URL. Bastions usually put a
	// one-time session token (UUID) here.
	User string
	// Password is the password from the ssh URL, possibly empty.
	Password string
	// Host is the host to connect to, normally the bastion itself.
	Host string
	// Port is the TCP port of Host.
	Port int
}

// HasPassword reports whether a non-empty password was supplied.
func (c *Config) HasPassword() bool { return c.Password != "" }

// String renders the connection for logs; the password is never included.
func (c *Config) String() string {
	password := "none"
	if c.HasPassword() {
		password = "yes"
	}
	target := c.TargetHost
	if target == "" {
		target = "?"
	}
	return fmt.Sprintf("%s@%s:%d target=%s password=%s", c.User, c.Host, c.Port, target, password)
}

// HasURL reports whether argv contains a -url option, without parsing it.
func HasURL(argv []string) bool {
	for _, arg := range argv {
		if name, _, _ := splitFlag(arg); name == "-url" || name == "/url" {
			return true
		}
	}
	return false
}

// Parse extracts the connection parameters from argv, which excludes the
// program name. Unknown options are ignored so that the bastion can add
// xShell-specific flags we don't know about.
func Parse(argv []string) (*Config, error) {
	cfg := &Config{Port: DefaultPort}
	rawURL := ""
	for i := 0; i < len(argv); i++ {
		name, inline, hasInline := splitFlag(argv[i])
		switch name {
		case "-newtab", "/newtab":
			if hasInline {
				cfg.TargetHost = unquote(inline)
			} else if i+1 < len(argv) && !isFlag(argv[i+1]) {
				cfg.TargetHost = unquote(argv[i+1])
				i++
			}
		case "-url", "/url":
			if hasInline {
				rawURL = unquote(inline)
			} else if i+1 < len(argv) {
				rawURL = unquote(argv[i+1])
				i++
			} else {
				return nil, errors.New("-url requires a value")
			}
		}
	}
	if rawURL == "" {
		return nil, ErrNoURL
	}
	if err := cfg.parseURL(rawURL); err != nil {
		return nil, fmt.Errorf("-url %s: %w", MaskURL(rawURL), err)
	}
	return cfg, nil
}

func (c *Config) parseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !isSSH(u) {
		// Tolerate a bare "user:pass@host:port" without the ssh:// prefix, but
		// only when no scheme separator is present at all: an explicit scheme
		// such as telnet:// is a mistake we'd rather report than second-guess.
		if !strings.Contains(raw, "://") {
			if u2, err2 := url.Parse("ssh://" + raw); err2 == nil && isSSH(u2) {
				u, err = u2, nil
			}
		}
		if err != nil {
			return fmt.Errorf("cannot parse: %w", err)
		}
		if !isSSH(u) {
			return fmt.Errorf("unsupported scheme %q", u.Scheme)
		}
	}
	if u.User == nil || u.User.Username() == "" {
		return errors.New("missing username")
	}
	c.User = u.User.Username()
	if p, ok := u.User.Password(); ok {
		c.Password = normalizePassword(p)
	}
	c.Host = u.Hostname()
	if c.Host == "" {
		return errors.New("missing host")
	}
	if p := u.Port(); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("invalid port %q", p)
		}
		c.Port = port
	}
	return nil
}

// MaskURL returns raw with the password, if any, replaced by "***".
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, ok := u.User.Password(); !ok {
		return raw
	}
	u.User = url.UserPassword(u.User.Username(), "***")
	// url.URL.String() percent-encodes "*" inside userinfo; undo it so the
	// log stays readable.
	return strings.ReplaceAll(u.String(), "%2A", "*")
}

// Destination renders the connection the way tssh expects on its command
// line: "[user@]hostname[:port]". IPv6 literals are bracketed.
func (c *Config) Destination() string {
	host := c.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return c.User + "@" + host
}

// normalizePassword maps the bastion's conventions onto a real password.
// xShell writes an absent password as ” (or ""); a present one may be wrapped
// in the same quotes, so one pair of matching surrounding quotes is stripped.
func normalizePassword(p string) string {
	if p == "''" || p == `""` {
		return ""
	}
	if len(p) >= 2 {
		first, last := p[0], p[len(p)-1]
		if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
			return p[1 : len(p)-1]
		}
	}
	return p
}

// splitFlag splits "-name=value" (also "/name=value", "--name=value") into
// its name and value. Non-flags are returned unchanged with hasValue false.
func splitFlag(arg string) (name string, value string, hasValue bool) {
	if !isFlag(arg) {
		return arg, "", false
	}
	if idx := strings.IndexByte(arg, '='); idx >= 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

func isFlag(s string) bool {
	return strings.HasPrefix(s, "-") || strings.HasPrefix(s, "/")
}

// unquote strips one pair of surrounding quotes. Depending on how the bastion
// registers its protocol handler, a .cmd shim may hand us the URL with the
// quotes still attached.
func unquote(s string) string {
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if first == last && (first == '"' || first == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func isSSH(u *url.URL) bool {
	scheme := strings.ToLower(u.Scheme)
	return scheme == "ssh" || scheme == "ssh2"
}
