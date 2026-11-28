package rzsz

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeOf(t *testing.T) {
	tests := map[string]string{
		`C:\Users\x\AppData\Local\go-shell\rzsz\k\rz.exe`: Rz,
		`C:\Users\x\AppData\Local\go-shell\rzsz\k\sz.exe`: Sz,
		"/usr/local/bin/rz":                 Rz,
		"/usr/local/bin/sz":                 Sz,
		`C:\cmd\tool\go-shell\go-shell.exe`: "",
		"C:\\cmd\\tool\\go-shell.exe":       "",
		"rz.bak":                            "",
		"":                                  "",
	}
	for path, want := range tests {
		if got := modeOf(path); got != want {
			t.Errorf("modeOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestModeFollowsArgv0(t *testing.T) {
	old := os.Args[0]
	t.Cleanup(func() { os.Args[0] = old })
	for _, argv0 := range []string{`C:\x\rz.exe`, "C:\\x\\sz.EXE", "/bin/sz"} {
		os.Args[0] = argv0
		if got := Mode(); got != modeOf(argv0) {
			t.Errorf("Mode() with argv0=%q = %q", argv0, got)
		}
	}
}

func TestEnsureOnPathLinksExecutable(t *testing.T) {
	// A plain file stands in for the executable: Windows refuses to delete
	// any hard link to a running image, which would break t.TempDir cleanup.
	exe := filepath.Join(t.TempDir(), "go-shell.exe")
	if err := os.WriteFile(exe, []byte("fake executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	t.Setenv("PATH", "/usr/bin")

	rz, sz, err := ensureOnPath(exe, cache)
	if err != nil {
		t.Fatalf("ensureOnPath: %v", err)
	}
	for _, path := range []string{rz, sz} {
		if !strings.HasPrefix(path, filepath.Join(cache, "rzsz")) {
			t.Fatalf("%s is not inside the cache", path)
		}
		if filepath.Base(path) != Rz+exeSuffix() && filepath.Base(path) != Sz+exeSuffix() {
			t.Fatalf("unexpected name %s", path)
		}
		assertSameFile(t, exe, path)
	}
	dir := filepath.Dir(rz)
	if filepath.Dir(sz) != dir {
		t.Fatal("rz and sz live in different directories")
	}
	path := os.Getenv("PATH")
	if !strings.HasPrefix(path, dir+string(os.PathListSeparator)) {
		t.Fatalf("PATH = %q, want it to start with %s", path, dir)
	}

	// Idempotent: a second call neither fails nor adds to PATH.
	if _, _, err := ensureOnPath(exe, cache); err != nil {
		t.Fatalf("second ensureOnPath: %v", err)
	}
	if os.Getenv("PATH") != path {
		t.Fatal("second call changed PATH")
	}

	// A stale directory from another build is removed, the current one kept.
	stale := filepath.Join(cache, "rzsz", "deadbeef")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ensureOnPath(exe, cache); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale build directory was not removed")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("current build directory was removed")
	}
}

func assertSameFile(t *testing.T, a, b string) {
	t.Helper()
	ia, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(ia, ib) {
		t.Fatalf("%s and %s are not the same file", a, b)
	}
}
