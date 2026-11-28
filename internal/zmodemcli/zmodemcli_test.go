package zmodemcli

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want Options
		rest []string
	}{
		{"tssh rz flags", []string{"-v", "-e", "-b", "-B", "32768"},
			Options{Verbose: true, EscapeAll: true, BlockSize: 32768}, nil},
		{"tssh sz flags", []string{"-v", "-e", "-b", "-B", "32768", "a.txt", "b.txt"},
			Options{Verbose: true, EscapeAll: true, BlockSize: 32768}, []string{"a.txt", "b.txt"}},
		{"auto rename", []string{"-v", "-e", "-b", "-B", "32768", "-E"},
			Options{Verbose: true, EscapeAll: true, BlockSize: 32768, AutoRename: true}, nil},
		{"combined", []string{"-yeb"}, Options{Overwrite: true, EscapeAll: true}, nil},
		{"inline block size", []string{"-B1024"}, Options{BlockSize: 1024}, nil},
		{"unknown flags ignored", []string{"-q", "-X", "-w", "file"}, Options{}, []string{"file"}},
		{"dash dash", []string{"-v", "--", "-not-a-flag"}, Options{Verbose: true}, []string{"-not-a-flag"}},
		{"no options", nil, Options{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt, rest, err := ParseArgs(tt.args)
			if err != nil {
				t.Fatalf("ParseArgs(%q): %v", tt.args, err)
			}
			if opt != tt.want {
				t.Fatalf("options = %+v, want %+v", opt, tt.want)
			}
			if fmt.Sprint(rest) != fmt.Sprint(tt.rest) {
				t.Fatalf("rest = %q, want %q", rest, tt.rest)
			}
		})
	}
	for _, args := range [][]string{{"-B"}, {"-B", "abc"}, {"-B", "0"}} {
		if _, _, err := ParseArgs(args); err == nil {
			t.Errorf("ParseArgs(%q) succeeded, want error", args)
		}
	}
}

func TestUniquePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.tar.gz")
	writeFile(t, path, []byte("old"))
	writeFile(t, filepath.Join(dir, "report (1).tar.gz"), []byte("old"))
	if got := uniquePath(path); got != filepath.Join(dir, "report (2).tar.gz") {
		t.Fatalf("uniquePath = %q", got)
	}
	if got := uniquePath(filepath.Join(dir, "noext")); got != filepath.Join(dir, "noext (1)") {
		t.Fatalf("uniquePath(no ext) = %q", got)
	}
	if got := uniquePath(filepath.Join(dir, "dump.TAR.GZ")); got != filepath.Join(dir, "dump (1).TAR.GZ") {
		t.Fatalf("uniquePath(compound ext) = %q", got)
	}
}

// bufferedPipe is a unidirectional pipe whose writes do not block until the
// reader catches up, so that sender and receiver can run without a strict
// lock-step on every write.
type bufferedPipe struct {
	ch chan []byte
}

func newBufferedPipe() (*pipeReader, *pipeWriter) {
	p := &bufferedPipe{ch: make(chan []byte, 64)}
	return &pipeReader{p}, &pipeWriter{p}
}

type pipeReader struct{ p *bufferedPipe }

func (r *pipeReader) Read(b []byte) (int, error) {
	data, ok := <-r.p.ch
	if !ok {
		return 0, io.EOF
	}
	return copy(b, data), nil
}

type pipeWriter struct{ p *bufferedPipe }

func (w *pipeWriter) Write(b []byte) (int, error) {
	w.p.ch <- bytes.Clone(b)
	return len(b), nil
}

func (w *pipeWriter) Close() error { close(w.p.ch); return nil }

func TestLoopbackSendReceive(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	binary := make([]byte, 256)
	for i := range binary {
		binary[i] = byte(i)
	}
	random := make([]byte, 300_000)
	rnd := rand.New(rand.NewSource(42))
	rnd.Read(random)

	want := map[string][]byte{
		"empty.txt":       {},
		"binary.bin":      binary,
		"random.dat":      random,
		"unicode-中文名.txt": []byte("你好，Zmodem"),
	}
	var files []string
	for name, content := range want {
		files = append(files, writeFile(t, filepath.Join(src, name), content))
	}
	opt := Options{EscapeAll: true, BlockSize: 32768}

	s2r, s2rW := newBufferedPipe() // sender -> receiver
	r2s, r2sW := newBufferedPipe() // receiver -> sender

	errc := make(chan error, 1)
	go func() { errc <- send(&rw{r2s, s2rW}, files, opt) }()
	recvErr := receive(&rw{s2r, r2sW}, dst, opt)
	sentErr := <-errc
	if recvErr != nil || sentErr != nil {
		t.Fatalf("send=%v receive=%v", sentErr, recvErr)
	}

	entries, _ := os.ReadDir(dst)
	if len(entries) != len(want) {
		t.Fatalf("received %d files, want %d", len(entries), len(want))
	}
	for name, content := range want {
		got, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(got, content) {
			t.Fatalf("%s: content differs (%d vs %d bytes)", name, len(got), len(content))
		}
	}
}

func TestReceiveKeepsModificationTime(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	stamp := time.Date(2020, 5, 17, 1, 2, 3, 0, time.UTC)
	path := filepath.Join(src, "old.txt")
	writeFile(t, path, []byte("old"))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	transfer(t, src, dst, []string{path}, Options{})

	info, err := os.Stat(filepath.Join(dst, "old.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.ModTime().UTC(); got.Sub(stamp) > time.Second || stamp.Sub(got) > time.Second {
		t.Fatalf("mtime = %v, want %v", got, stamp)
	}
}

func TestReceiveDoesNotOverwriteByDefault(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(src, "data.txt"), []byte("new"))
	writeFile(t, filepath.Join(dst, "data.txt"), []byte("old"))

	transfer(t, src, dst, []string{filepath.Join(src, "data.txt")}, Options{})
	assertContent(t, filepath.Join(dst, "data.txt"), "old")
	assertContent(t, filepath.Join(dst, "data (1).txt"), "new")

	transfer(t, src, dst, []string{filepath.Join(src, "data.txt")}, Options{Overwrite: true})
	assertContent(t, filepath.Join(dst, "data.txt"), "new")
}

func TestSendSkipsUnreadableFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	good := writeFile(t, filepath.Join(src, "good.txt"), []byte("good"))
	transfer(t, src, dst, []string{filepath.Join(src, "missing.txt"), src, good}, Options{})
	assertContent(t, filepath.Join(dst, "good.txt"), "good")
}

// TestInteropWithLrzsz runs the real rz/sz binaries found on PATH against
// this package, both ways, with the flags tssh passes. It is skipped when
// lrzsz is not installed.
func TestInteropWithLrzsz(t *testing.T) {
	rzPath, err := exec.LookPath("rz")
	if err != nil {
		t.Skip("rz not found in PATH, skipping lrzsz interop test")
	}
	szPath, err := exec.LookPath("sz")
	if err != nil {
		t.Skip("sz not found in PATH, skipping lrzsz interop test")
	}
	t.Logf("interoperating with rz=%s sz=%s", rzPath, szPath)

	content := make([]byte, 500_000)
	rnd := rand.New(rand.NewSource(7))
	rnd.Read(content)

	t.Run("lrzsz sz sends, we receive", func(t *testing.T) {
		src, dst := t.TempDir(), t.TempDir()
		path := filepath.Join(src, "payload.bin")
		writeFile(t, path, content)
		writeFile(t, filepath.Join(src, "small.txt"), []byte("tiny"))

		cmd := exec.Command(szPath, "-v", "-e", "-b", "-B", "32768", "payload.bin", "small.txt")
		cmd.Dir = src
		cmd.Stderr = os.Stderr
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		err := receive(&rw{stdout, stdin}, dst, Options{EscapeAll: true, BlockSize: 32768})
		stdin.Close()
		if werr := cmd.Wait(); werr != nil && err == nil {
			t.Fatalf("sz exited: %v", werr)
		}
		if err != nil {
			t.Fatalf("receive: %v", err)
		}
		assertBytes(t, filepath.Join(dst, "payload.bin"), content)
		assertContent(t, filepath.Join(dst, "small.txt"), "tiny")
	})

	t.Run("we send, lrzsz rz receives", func(t *testing.T) {
		src, dst := t.TempDir(), t.TempDir()
		path := filepath.Join(src, "payload.bin")
		writeFile(t, path, content)
		writeFile(t, filepath.Join(src, "small.txt"), []byte("tiny"))

		cmd := exec.Command(rzPath, "-v", "-e", "-b", "-B", "32768")
		cmd.Dir = dst
		cmd.Stderr = os.Stderr
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		err := send(&rw{stdout, stdin}, []string{path, filepath.Join(src, "small.txt")},
			Options{EscapeAll: true, BlockSize: 32768})
		stdin.Close()
		if werr := cmd.Wait(); werr != nil && err == nil {
			t.Fatalf("rz exited: %v", werr)
		}
		if err != nil {
			t.Fatalf("send: %v", err)
		}
		assertBytes(t, filepath.Join(dst, "payload.bin"), content)
		assertContent(t, filepath.Join(dst, "small.txt"), "tiny")
	})
}

// rw pairs a reader and a writer into the transport the tools expect.
type rw struct {
	io.Reader
	io.Writer
}

// transfer runs a send/receive pair over in-process pipes, as tssh does over
// the terminal stream.
func transfer(t *testing.T, src, dst string, files []string, opt Options) {
	t.Helper()
	s2r, s2rW := newBufferedPipe()
	r2s, r2sW := newBufferedPipe()
	errc := make(chan error, 1)
	go func() { errc <- send(&rw{r2s, s2rW}, files, opt) }()
	recvErr := receive(&rw{s2r, r2sW}, dst, opt)
	if sentErr := <-errc; sentErr != nil || recvErr != nil {
		t.Fatalf("send=%v receive=%v", sentErr, recvErr)
	}
}

func writeFile(t *testing.T, path string, content []byte) string {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	assertBytes(t, path, []byte(want))
}

func assertBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if sha256.Sum256(got) != sha256.Sum256(want) {
		t.Fatalf("%s: content differs (%d vs %d bytes)", path, len(got), len(want))
	}
}
