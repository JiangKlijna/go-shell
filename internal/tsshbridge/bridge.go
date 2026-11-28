// Package tsshbridge turns a parsed bastion command line into a trzsz-ssh
// (tssh) session.
//
// tssh owns the interactive terminal: it requests the remote PTY, switches the
// Windows console into virtual-terminal mode, forwards window resizes and
// detects Zmodem transfers (rz / sz) in the terminal stream, driving the local
// rz/sz binaries that internal/lrzsz puts on PATH.
//
// Everything is passed on tssh's own command line; no ssh config or password
// file is written to disk.
package tsshbridge

import (
	"strconv"

	"github.com/trzsz/trzsz-ssh/tssh"

	"github.com/JiangKlijna/go-shell/internal/xshellargs"
)

// Options tweak the generated tssh invocation.
type Options struct {
	// DownloadDir is where sz downloads are saved. Empty lets tssh pop up a
	// folder dialog for every transfer.
	DownloadDir string
	// Debug enables tssh's own --debug output.
	Debug bool
}

// Run connects as described by cfg and blocks until the session ends. It
// returns the tssh exit code.
func Run(cfg *xshellargs.Config, opt Options) int {
	setTitle(Title(cfg))
	return tssh.TsshMain(Argv(cfg, opt))
}

// RunPassthrough hands argv to tssh as-is, with Zmodem enabled. It serves
// arguments that are not in bastion format, e.g. manual testing with
// `go-shell user@host -p 22`.
func RunPassthrough(argv []string, opt Options) int {
	return tssh.TsshMain(append(baseOptions(opt), argv...))
}

// Argv builds the argument list TsshMain expects (without program name).
func Argv(cfg *xshellargs.Config, opt Options) []string {
	argv := append(baseOptions(opt), "-p", strconv.Itoa(cfg.Port))
	// Skip the user's ~/.ssh/config: a bastion session must not depend on
	// (or be broken by) personal Host entries, and Windows users who never
	// created the file are spared a warning about it. ~/.ssh/known_hosts
	// still applies, so host key checking keeps working.
	argv = append(argv, "-F", "none")
	if cfg.HasPassword() {
		// tssh tries the -o Password value before prompting. Note that tssh
		// trims surrounding whitespace of -o values and rejects empty ones,
		// hence the password is only passed when non-empty.
		argv = append(argv, "-o", "Password="+cfg.Password)
	}
	return append(argv, cfg.Destination())
}

// Title is the console title for the session: the real target behind the
// bastion when known, otherwise the host we connect to.
func Title(cfg *xshellargs.Config) string {
	if cfg.TargetHost != "" {
		return cfg.TargetHost
	}
	return cfg.Host
}

// baseOptions returns the options shared by every session.
func baseOptions(opt Options) []string {
	argv := make([]string, 0, 8)
	if opt.Debug {
		argv = append(argv, "--debug")
	}
	argv = append(argv,
		// rz / sz: detect Zmodem in the terminal stream and drive local rz/sz.
		"-o", "EnableZmodem=yes",
		// The bastion's host key is stable but may not be in known_hosts yet;
		// accept it on first sight, keep verifying it afterwards.
		"-o", "StrictHostKeyChecking=accept-new",
	)
	if dir := opt.DownloadDir; dir != "" {
		argv = append(argv, "-o", "DefaultDownloadPath="+dir)
	}
	return argv
}
