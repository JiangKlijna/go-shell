// Command go-shell is a drop-in replacement for the xShell launcher that
// bastion systems use. It parses the xShell-style command line and hands the
// connection to trzsz-ssh (tssh), which provides the interactive PTY; the
// Zmodem (rz / sz) file transfers are built in as well, so this executable is
// the only file that needs deploying.
//
//	go-shell.exe -newtab <target> -url ssh://<token>:''@<bastion>:<port>
//
// It is a multi-call binary: started as rz.exe or sz.exe (through hard links
// it creates for itself, see internal/rzsz) it acts as that tool for tssh.
//
// Set GOSHELL_DEBUG=1 (or pass --debug) for tssh's debug output. Every launch
// is appended to %TEMP%\go-shell\go-shell.log with the password masked.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/JiangKlijna/go-shell/internal/rzsz"
	"github.com/JiangKlijna/go-shell/internal/tsshbridge"
	"github.com/JiangKlijna/go-shell/internal/xshellargs"
	"github.com/JiangKlijna/go-shell/internal/zmodemcli"
)

func main() {
	// tssh runs rz and sz by name; when started under one of those names the
	// process is that tool, not the bastion launcher.
	if mode := rzsz.Mode(); mode != "" {
		os.Exit(runRzSz(mode))
	}
	os.Exit(run(os.Args[1:]))
}

// runRzSz implements the rz / sz command line tools on the process's stdio.
func runRzSz(mode string) int {
	opt, args, err := zmodemcli.ParseArgs(os.Args[1:])
	if err != nil {
		failTool(mode, err)
	}
	if opt.Help {
		fmt.Fprintf(os.Stderr, "Usage: %s [options]%s\r\n", mode, map[string]string{
			rzsz.Rz: "             receive files into the current directory",
			rzsz.Sz: " file...       send files",
		}[mode])
		fmt.Fprint(os.Stderr, "  -v  verbose    -e  escape all control characters    -B n  block size\r\n")
		return 0
	}
	switch mode {
	case rzsz.Rz:
		dir, err := os.Getwd()
		if err != nil {
			failTool(mode, err)
		}
		err = zmodemcli.Receive(dir, opt)
	default:
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "%s: no files specified\r\n", mode)
			return 2
		}
		err = zmodemcli.Send(args, opt)
	}
	if err != nil {
		failTool(mode, err)
	}
	return 0
}

func failTool(mode string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\r\n", mode, err)
	os.Exit(1)
}

func run(argv []string) int {
	useUTF8Console()
	logf := newLogger()
	debug := os.Getenv("GOSHELL_DEBUG") != ""
	argv, debug = takeFlag(argv, "--debug", debug)

	logf("args: %q", argv)

	opt := tsshbridge.Options{DownloadDir: downloadDir()}
	opt.Debug = debug

	var (
		code int
		err  error
	)
	cfg, err := xshellargs.Parse(argv)
	switch {
	case errors.Is(err, xshellargs.ErrNoURL):
		// Not the bastion format: act as a plain tssh front end.
		logf("no -url, passing arguments through to tssh")
		code = tsshbridge.RunPassthrough(argv, opt)
	case err != nil:
		report(logf, err)
		pause("参数错误")
		return 2
	default:
		logf("connect: %s", cfg)
		notice("目标 %s，经堡垒机 %s:%d 登录", display(cfg.TargetHost), cfg.Host, cfg.Port)
		if rz, sz, err := rzsz.EnsureOnPath(); err != nil {
			logf("rzsz: %v", err)
			notice("无法提供 rz/sz，rz sz 传文件不可用：%v", err)
		} else {
			logf("rzsz: rz=%s sz=%s", rz, sz)
			notice("rz/sz 已内置（%s）", filepath.Dir(rz))
		}
		if opt.DownloadDir != "" {
			logf("download dir: %s", opt.DownloadDir)
			notice("sz 下载保存到 %s", opt.DownloadDir)
		} else {
			notice("rz 选文件上传，sz 弹框选保存位置")
		}
		code = tsshbridge.Run(cfg, opt)
	}
	logf("exit: %d", code)

	if code != 0 {
		pause(fmt.Sprintf("连接已结束（退出码 %d）", code))
	}
	return code
}

// report prints an error together with the usage line.
func report(logf func(string, ...any), err error) {
	logf("error: %v", err)
	fmt.Fprintf(os.Stderr, "go-shell: %v\r\n", err)
	fmt.Fprintf(os.Stderr, `用法: go-shell -newtab <目标IP> -url ssh://<用户>:<密码>@<堡垒机>:<端口>`+"\r\n")
}

// notice prints a one-line status to stderr before tssh takes over the console.
func notice(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "go-shell: "+format+"\r\n", args...)
}

// pause keeps the console window open on failure: the bastion opens a fresh
// window per session, which would otherwise close before the message is read.
func pause(reason string) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return
	}
	fmt.Fprintf(os.Stderr, "go-shell: %s，按回车键关闭...", reason)
	var line string
	_, _ = fmt.Fscanln(os.Stdin, &line)
}

// takeFlag removes flag from argv, returning the remaining arguments and
// whether the flag was present.
func takeFlag(argv []string, flag string, fallback bool) ([]string, bool) {
	out := make([]string, 0, len(argv))
	found := fallback
	for _, a := range argv {
		if a == flag {
			found = true
			continue
		}
		out = append(out, a)
	}
	return out, found
}

// downloadDir returns the fixed folder for sz downloads, or "" to let tssh
// pop up a folder picker for every transfer (the default, mirroring how rz
// asks which file to upload). Set GOSHELL_DOWNLOAD_DIR to pin a folder.
func downloadDir() string {
	dir := os.Getenv("GOSHELL_DOWNLOAD_DIR")
	if dir == "" {
		return ""
	}
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// display substitutes a placeholder for an empty value.
func display(s string) string {
	if s == "" {
		return "(未知)"
	}
	return s
}

// newLogger returns a function appending timestamped lines to
// %TEMP%\go-shell\go-shell.log, silently dropping entries when the log cannot
// be written. It depends on nothing but os and time, so it is safe to use
// before anything else is set up.
func newLogger() func(format string, args ...any) {
	path := filepath.Join(os.TempDir(), "go-shell", "go-shell.log")
	return func(format string, args ...any) {
		// Create the directory here rather than in newLogger so that a logger
		// which is never used never leaves an empty directory behind.
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		msg := strings.TrimSpace(fmt.Sprintf(format, args...))
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
	}
}
