// Package rzsz provides the rz and sz tools that tssh runs for Zmodem
// transfers without shipping them as separate files.
//
// tssh runs `rz` and `sz` by name through exec.Command, so executables with
// those names must be reachable through PATH. go-shell.exe is a multi-call
// binary instead: when started as rz.exe or sz.exe it acts as that tool, and
// EnsureOnPath materializes hard links to itself under those names in a
// per-user cache directory, so the deployment stays a single file. Where hard
// links are impossible (another volume) the executable is copied instead.
package rzsz

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Tool names, as tssh invokes them.
const (
	Rz = "rz"
	Sz = "sz"
)

// Mode returns "rz" or "sz" when the running executable was started under
// that name, and "" otherwise.
func Mode() string {
	if len(os.Args) > 0 {
		if mode := modeOf(os.Args[0]); mode != "" {
			return mode
		}
	}
	if exe, err := os.Executable(); err == nil {
		return modeOf(exe)
	}
	return ""
}

func modeOf(path string) string {
	// Both separators, so that a Windows-style argv[0] is understood wherever
	// the test runs; on Unix filepath.Base would not split on a backslash.
	name := path
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		name = path[i+1:]
	}
	name = strings.ToLower(strings.TrimSuffix(name, exeSuffix()))
	if name == Rz || name == Sz {
		return name
	}
	return ""
}

// EnsureOnPath makes rz and sz reachable through PATH and returns their
// paths. The links live in <cache>\rzsz\<key>, keyed by the executable's size
// and modification time, so a rebuilt go-shell.exe gets fresh links even while
// an older session still holds the previous ones open. Other keys are removed.
func EnsureOnPath() (rz, sz string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", fmt.Errorf("locate executable: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", fmt.Errorf("locate cache directory: %w", err)
	}
	return ensureOnPath(exe, filepath.Join(cache, "go-shell"))
}

func ensureOnPath(exe, cache string) (rz, sz string, err error) {
	info, err := os.Stat(exe)
	if err != nil {
		return "", "", fmt.Errorf("stat %s: %w", exe, err)
	}
	key := versionKey(info)
	dir := filepath.Join(cache, "rzsz", key)
	rz = filepath.Join(dir, Rz+exeSuffix())
	sz = filepath.Join(dir, Sz+exeSuffix())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	for _, path := range []string{rz, sz} {
		if linked(info, path) {
			continue
		}
		if err := linkOrCopy(exe, path); err != nil {
			return "", "", fmt.Errorf("provide %s: %w", filepath.Base(path), err)
		}
	}
	removeOtherKeys(filepath.Join(cache, "rzsz"), key)
	prependPath(dir)
	return rz, sz, nil
}

// versionKey identifies the executable by size and modification time.
func versionKey(info os.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.Size(), info.ModTime().UnixNano())
}

// linked reports whether path is the same file as info.
func linked(info os.FileInfo, path string) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(info, other)
}

// linkOrCopy makes path refer to exe, as a hard link when the file system
// allows it and as a copy otherwise.
func linkOrCopy(exe, path string) error {
	_ = os.Remove(path)
	if err := os.Link(exe, path); err == nil {
		return nil
	}
	src, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

// removeOtherKeys deletes the link directories of other builds; a directory
// still in use by a running session is left alone.
func removeOtherKeys(root, keep string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && e.Name() != keep {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

// prependPath puts dir in front of PATH unless it is already listed.
func prependPath(dir string) {
	path := os.Getenv("PATH")
	for _, p := range filepath.SplitList(path) {
		if strings.EqualFold(filepath.Clean(p), filepath.Clean(dir)) {
			return
		}
	}
	_ = os.Setenv("PATH", dir+string(os.PathListSeparator)+path)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
