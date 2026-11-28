// Package zmodemcli implements the rz and sz command line tools on top of
// github.com/xx25/go-zmodem, as a pure Go replacement for the lrzsz binaries
// that tssh runs for Zmodem transfers.
//
// tssh drives them exactly like lrzsz:
//
//	rz -v -e -b -B 32768            in the download folder, receiving into it
//	sz -v -e -b -B 32768 file...    in the folder holding the files
//
// stdin and stdout are the ZMODEM transport and must carry nothing else;
// diagnostics go to stderr. tssh scans stderr for lrzsz's "Receiving:" and
// "Sending:" lines to show file names in its progress display, so those are
// emitted in the same format and everything else is kept quiet.
package zmodemcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xx25/go-zmodem"
)

// Options are the lrzsz command line flags that matter here. Unknown flags
// are ignored so that new flags from tssh never break the tools.
type Options struct {
	Verbose    bool // -v: chatty output on stderr
	Help       bool // -h: print usage and exit
	EscapeAll  bool // -e: escape all control characters
	BlockSize  int  // -B n: data subpacket size
	Overwrite  bool // rz -y: overwrite existing files
	AutoRename bool // rz -E: rename on conflict (also the default)
}

// ParseArgs parses leading options and returns the remaining positional
// arguments. Flags combine like getopt (-yeb) and take an optional value
// (-B 1024 or -B1024); parsing stops at the first non-option argument or "--".
func ParseArgs(args []string) (Options, []string, error) {
	var opt Options
	i := 0
loop:
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			i++
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			break
		}
		for j := 1; j < len(arg); j++ {
			switch arg[j] {
			case 'v':
				opt.Verbose = true
			case 'q':
				opt.Verbose = false
			case 'h':
				opt.Help = true
			case 'e':
				opt.EscapeAll = true
			case 'y':
				opt.Overwrite = true
			case 'E':
				opt.AutoRename = true
			case 'B':
				value := arg[j+1:]
				if value == "" {
					if i+1 >= len(args) {
						return opt, nil, errors.New("option -B requires an argument")
					}
					i++
					value = args[i]
				}
				n, err := strconv.Atoi(value)
				if err != nil || n <= 0 {
					return opt, nil, fmt.Errorf("invalid block size %q", value)
				}
				opt.BlockSize = n
				i++
				continue loop
			}
		}
		i++
	}
	return opt, args[i:], nil
}

// Receive runs the rz tool: accept the batch offered by the remote sz and
// write the files into dir.
func Receive(dir string, opt Options) error {
	return receive(stdio{}, dir, opt)
}

// Send runs the sz tool: offer files to the remote rz.
func Send(files []string, opt Options) error {
	return send(stdio{}, files, opt)
}

func receive(transport io.ReadWriter, dir string, opt Options) error {
	ctx, cancel := interruptContext()
	defer cancel()
	h := &receiver{dir: dir, opt: opt}
	return zmodem.NewSession(transport, h, receiveConfig()).Receive(ctx)
}

func send(transport io.ReadWriter, files []string, opt Options) error {
	// lrzsz's auto-download trigger is meant for terminal emulators that
	// launch rz upon seeing "rz\r" on the screen. The remote rz is already
	// running here, so the bytes would only be garbage it has to skip.
	zmodem.AutoDownloadString = nil

	ctx, cancel := interruptContext()
	defer cancel()
	h := &sender{files: files, opt: opt}
	defer h.close()
	return zmodem.NewSession(transport, h, opt.sendConfig()).Send(ctx)
}

// receiveConfig makes rz a lenient receiver: it advertises no ESCCTL, so the
// remote sz sends whatever escaping it likes and both forms are decoded.
// The -e flag is accepted and ignored, as it only describes the sender.
func receiveConfig() *zmodem.Config {
	return &zmodem.Config{MaxBlockSize: 1024, Use32BitCRC: true}
}

// sendConfig maps the flags onto the sender configuration. With -e, which
// tssh always passes, every control character is escaped.
func (o Options) sendConfig() *zmodem.Config {
	cfg := &zmodem.Config{MaxBlockSize: 1024, Use32BitCRC: true}
	if o.EscapeAll {
		cfg.EscapeMode = zmodem.EscapeAll
	}
	if o.BlockSize > 0 {
		cfg.MaxBlockSize = min(max(o.BlockSize, 256), 8192)
	}
	return cfg
}

// interruptContext is cancelled by Ctrl+C so that a transfer can be aborted
// from the keyboard. The transport has no deadline support (it is a pair of
// pipes); tssh supervises the processes and kills them if the remote side
// stalls.
func interruptContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// receiver writes incoming files into dir. When a file already exists it is
// renamed rather than overwritten unless -y was given: nobody is there to
// answer lrzsz's interactive prompt, and losing a local file silently is the
// worst outcome.
type receiver struct {
	dir string
	opt Options
}

func (r *receiver) NextFile() *zmodem.FileOffer { return nil }

func (r *receiver) AcceptFile(info zmodem.FileInfo) (io.WriteCloser, int64, error) {
	// The remote chooses the name; never let it escape dir.
	name := zmodem.SanitizeFilename(info.Name)
	if name == "" || name == "." || name == ".." {
		return nil, 0, fmt.Errorf("invalid file name %q", info.Name)
	}
	path := filepath.Join(r.dir, name)
	if !r.opt.Overwrite {
		if _, err := os.Stat(path); err == nil {
			path = uniquePath(path)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, 0, err
	}
	printf("Receiving: %s", filepath.Base(path))
	if r.opt.Verbose {
		printf("rz: %s (%d bytes)", path, info.Size)
	}
	return &mtimeFile{File: f, path: path, modTime: info.ModTime}, 0, nil
}

func (r *receiver) FileProgress(zmodem.FileInfo, int64) {}

func (r *receiver) FileCompleted(info zmodem.FileInfo, n int64, err error) {
	if err != nil {
		printf("rz: %s: %v", info.Name, err)
	}
}

// mtimeFile is the output file of a transfer; on Close it restores the
// modification time the sender announced, as lrzsz does.
type mtimeFile struct {
	*os.File
	path    string
	modTime time.Time
}

func (m *mtimeFile) Close() error {
	err := m.File.Close()
	if !m.modTime.IsZero() {
		_ = os.Chtimes(m.path, time.Now(), m.modTime)
	}
	return err
}

// sender offers the files given on the command line, skipping the ones that
// cannot be opened so that one bad path does not abort the whole batch.
type sender struct {
	files []string
	opt   Options
	cur   *os.File
}

func (s *sender) NextFile() *zmodem.FileOffer {
	s.close()
	for len(s.files) > 0 {
		path := s.files[0]
		s.files = s.files[1:]
		f, err := os.Open(path)
		if err != nil {
			printf("sz: %s: %v", path, err)
			continue
		}
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			_ = f.Close()
			printf("sz: %s: not a regular file", path)
			continue
		}
		s.cur = f
		printf("Sending: %s", info.Name())
		if s.opt.Verbose {
			printf("sz: %s (%d bytes)", path, info.Size())
		}
		return &zmodem.FileOffer{
			Name:    info.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Mode:    uint32(info.Mode()),
			// *os.File is an io.ReadSeeker, so the receiver can ask for a
			// resume from any offset.
			Reader: f,
		}
	}
	return nil
}

func (s *sender) AcceptFile(zmodem.FileInfo) (io.WriteCloser, int64, error) {
	return nil, 0, errors.New("not receiving")
}

func (s *sender) FileProgress(zmodem.FileInfo, int64) {}

func (s *sender) FileCompleted(info zmodem.FileInfo, n int64, err error) {
	if err != nil {
		printf("sz: %s: %v", info.Name, err)
	}
}

func (s *sender) close() {
	if s.cur != nil {
		_ = s.cur.Close()
		s.cur = nil
	}
}

// uniquePath returns path with an " (n)" counter inserted before the
// extension, the way Windows Explorer names copies, for the first n that
// does not exist yet. Compound extensions such as .tar.gz stay together.
func uniquePath(path string) string {
	ext := filepath.Ext(path)
	// Keep compound extensions such as .tar.gz together.
	if rest := strings.TrimSuffix(path, ext); strings.HasSuffix(strings.ToLower(rest), ".tar") {
		ext = rest[len(rest)-len(".tar"):] + ext
	}
	base := strings.TrimSuffix(path, ext)
	for n := 1; n < 10000; n++ {
		candidate := base + " (" + strconv.Itoa(n) + ")" + ext
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
	return base + " (" + strconv.FormatInt(time.Now().UnixNano(), 36) + ")" + ext
}

// stdio is the ZMODEM transport: the process's standard input and output.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }

// printf writes a diagnostic line to stderr. Lines end in \r\n because the
// terminal may be in raw mode while the transfer is running.
func printf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\r\n", args...)
}
