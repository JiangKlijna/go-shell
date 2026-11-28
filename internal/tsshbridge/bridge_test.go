package tsshbridge

import (
	"reflect"
	"strings"
	"testing"

	"github.com/JiangKlijna/go-shell/internal/xshellargs"
)

func parse(t *testing.T, argv ...string) *xshellargs.Config {
	t.Helper()
	cfg, err := xshellargs.Parse(argv)
	if err != nil {
		t.Fatalf("Parse(%q): %v", argv, err)
	}
	return cfg
}

func TestArgvCapturedBastionFormat(t *testing.T) {
	cfg := parse(t, "-newtab", "192.0.2.10",
		"-url", "ssh://123e4567-e89b-12d3-a456-426614174000:''@198.51.100.20:2222")
	argv := Argv(cfg, Options{DownloadDir: `C:\Users\u\Downloads`})
	want := []string{
		"-o", "EnableZmodem=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", `DefaultDownloadPath=C:\Users\u\Downloads`,
		"-p", "2222",
		"-F", "none",
		"123e4567-e89b-12d3-a456-426614174000@198.51.100.20",
	}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("Argv = %q\nwant  %q", argv, want)
	}
	for _, a := range argv {
		if strings.HasPrefix(a, "Password=") {
			t.Fatalf("empty password must not be passed on the command line: %q", argv)
		}
	}
}

func TestArgvWithPasswordAndDebug(t *testing.T) {
	cfg := parse(t, "-url", "ssh://alice:secret@10.0.0.1:2222")
	argv := Argv(cfg, Options{Debug: true})
	want := []string{
		"--debug",
		"-o", "EnableZmodem=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", "2222",
		"-F", "none",
		"-o", "Password=secret",
		"alice@10.0.0.1",
	}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("Argv = %q\nwant  %q", argv, want)
	}
}

func TestArgvIPv6Destination(t *testing.T) {
	cfg := parse(t, "-url", "ssh://alice@[fe80::1]:22")
	argv := Argv(cfg, Options{})
	if got := argv[len(argv)-1]; got != "alice@[fe80::1]" {
		t.Fatalf("destination = %q", got)
	}
}

func TestRunPassthroughKeepsArguments(t *testing.T) {
	got := append(baseOptions(Options{}), "user@host", "-p", "22")
	want := []string{
		"-o", "EnableZmodem=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"user@host", "-p", "22",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("passthrough = %q, want %q", got, want)
	}
}

func TestTitle(t *testing.T) {
	tests := map[string]string{
		"-newtab 10.9.8.7 -url ssh://a@1.2.3.4:22": "10.9.8.7",
		"-url ssh://a@1.2.3.4:22":                  "1.2.3.4",
	}
	for in, want := range tests {
		cfg := parse(t, strings.Fields(in)...)
		if got := Title(cfg); got != want {
			t.Errorf("Title(%q) = %q, want %q", in, got, want)
		}
	}
}
