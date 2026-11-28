package xshellargs

import (
	"errors"
	"strings"
	"testing"
)

// A command line in the format the bastion sends: a one-time token as the
// user name, an empty password as ” and the bastion as host:port. Addresses
// are from the RFC 5737 documentation ranges.
const bastionURL = "ssh://123e4567-e89b-12d3-a456-426614174000:''@198.51.100.20:2222"

func mustParse(t *testing.T, argv ...string) *Config {
	t.Helper()
	cfg, err := Parse(argv)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", argv, err)
	}
	return cfg
}

func assertConfig(t *testing.T, cfg *Config, target, user, password, host string, port int) {
	t.Helper()
	if cfg.TargetHost != target || cfg.User != user || cfg.Password != password ||
		cfg.Host != host || cfg.Port != port {
		t.Fatalf("got %+v, want target=%q user=%q password=%q host=%q port=%d",
			*cfg, target, user, password, host, port)
	}
	if cfg.HasPassword() != (password != "") {
		t.Fatalf("HasPassword() = %v for password %q", cfg.HasPassword(), password)
	}
}

func TestParseBastionFormat(t *testing.T) {
	argv := []string{"-newtab", "192.0.2.10", "-url", bastionURL}
	cfg := mustParse(t, argv...)
	assertConfig(t, cfg, "192.0.2.10", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
}

func TestParseWithPassword(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{"plain", "ssh://alice:secret@10.0.0.1:2222", "secret"},
		{"single quoted", "ssh://alice:'secret'@10.0.0.1:2222", "secret"},
		{"percent encoded", "ssh://alice:p%40ss%3Aword@10.0.0.1:2222", "p@ss:word"},
		{"contains at", "ssh://alice:p@ss@10.0.0.1:2222", "p@ss"},
		{"empty single quotes", "ssh://alice:''@10.0.0.1:2222", ""},
		{"no password at all", "ssh://alice@10.0.0.1:2222", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := mustParse(t, "-url", tt.url)
			assertConfig(t, cfg, "", "alice", tt.want, "10.0.0.1", 2222)
		})
	}
}

func TestParseDefaultsAndVariants(t *testing.T) {
	t.Run("default port", func(t *testing.T) {
		cfg := mustParse(t, "-url", "ssh://alice@example.com")
		assertConfig(t, cfg, "", "alice", "", "example.com", DefaultPort)
	})
	t.Run("ipv6", func(t *testing.T) {
		cfg := mustParse(t, "-url", "ssh://alice@[::1]:2222")
		assertConfig(t, cfg, "", "alice", "", "::1", 2222)
		if got := cfg.Destination(); got != "alice@[::1]" {
			t.Fatalf("Destination() = %q", got)
		}
	})
	t.Run("quoted url argument", func(t *testing.T) {
		cfg := mustParse(t, `-url`, `"`+bastionURL+`"`)
		assertConfig(t, cfg, "", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("inline url", func(t *testing.T) {
		cfg := mustParse(t, "-url="+bastionURL)
		assertConfig(t, cfg, "", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("windows style flags", func(t *testing.T) {
		cfg := mustParse(t, "/newtab", "10.9.8.7", "/url", bastionURL)
		assertConfig(t, cfg, "10.9.8.7", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("url before newtab", func(t *testing.T) {
		cfg := mustParse(t, "-url", bastionURL, "-newtab", "10.9.8.7")
		assertConfig(t, cfg, "10.9.8.7", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("unknown flags are ignored", func(t *testing.T) {
		cfg := mustParse(t, "-foo", "bar", "-newtab", "10.9.8.7", "-url", bastionURL, "-baz")
		assertConfig(t, cfg, "10.9.8.7", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("newtab without value", func(t *testing.T) {
		cfg := mustParse(t, "-newtab", "-url", bastionURL)
		assertConfig(t, cfg, "", "123e4567-e89b-12d3-a456-426614174000", "", "198.51.100.20", 2222)
	})
	t.Run("bare user pass host port", func(t *testing.T) {
		cfg := mustParse(t, "-url", "alice:secret@10.0.0.1:2222")
		assertConfig(t, cfg, "", "alice", "secret", "10.0.0.1", 2222)
	})
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{"no url", []string{"-newtab", "1.2.3.4"}, ErrNoURL.Error()},
		{"empty", nil, ErrNoURL.Error()},
		{"url without value", []string{"-url"}, "-url requires a value"},
		{"wrong scheme", []string{"-url", "telnet://alice@10.0.0.1"}, `unsupported scheme "telnet"`},
		{"missing user", []string{"-url", "ssh://10.0.0.1:22"}, "missing username"},
		{"missing host", []string{"-url", "ssh://alice@:22"}, "missing host"},
		{"bad port", []string{"-url", "ssh://alice@10.0.0.1:abc"}, "invalid port"},
		{"garbage", []string{"-url", "::not a url::"}, "cannot parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.argv)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded, want error", tt.argv)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse(%q) error = %q, want it to contain %q", tt.argv, err, tt.want)
			}
		})
	}
	if _, err := Parse(nil); !errors.Is(err, ErrNoURL) {
		t.Fatalf("Parse(nil) = %v, want ErrNoURL", err)
	}
}

func TestMaskURL(t *testing.T) {
	tests := map[string]string{
		"ssh://alice:secret@10.0.0.1:2222": "ssh://alice:***@10.0.0.1:2222",
		"ssh://alice:''@10.0.0.1:2222":     "ssh://alice:***@10.0.0.1:2222",
		"ssh://alice@10.0.0.1:2222":        "ssh://alice@10.0.0.1:2222",
		"::garbage::":                      "::garbage::",
	}
	for in, want := range tests {
		if got := MaskURL(in); got != want {
			t.Errorf("MaskURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConfigStringHidesPassword(t *testing.T) {
	cfg := mustParse(t, "-newtab", "10.9.8.7", "-url", "ssh://alice:secret@10.0.0.1:2222")
	s := cfg.String()
	if strings.Contains(s, "secret") {
		t.Fatalf("String() leaks the password: %q", s)
	}
	if !strings.Contains(s, "password=yes") || !strings.Contains(s, "target=10.9.8.7") {
		t.Fatalf("String() = %q", s)
	}
}

func TestHasURL(t *testing.T) {
	if HasURL([]string{"-newtab", "1.2.3.4"}) {
		t.Fatal("HasURL() = true without -url")
	}
	for _, argv := range [][]string{{"-url", "x"}, {"-url=x"}, {"/url", "x"}} {
		if !HasURL(argv) {
			t.Fatalf("HasURL(%q) = false", argv)
		}
	}
}
