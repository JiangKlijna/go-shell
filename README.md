# go-shell

A single-executable SSH terminal for bastion (jump server) environments.

The bastion launches it with xShell-style arguments; go-shell parses them, hands
the connection to [trzsz-ssh (tssh)](https://github.com/trzsz/trzsz-ssh) for the
interactive PTY, and provides **rz / sz** (Zmodem) file transfers itself. No
lrzsz, no extra files: the whole tool is `go-shell.exe`.

```
bastion  ──►  go-shell.exe  ──►  tssh  ──►  bastion:port  ──►  target host
               parse args        PTY / rz / sz (same go-shell.exe)
```

## Launch format

The bastion starts the client the way it would start xShell:

```
go-shell.exe -newtab <target> -url ssh://<token>:''@<bastion>:<port>
```

| Part | Meaning |
|---|---|
| `-newtab <host>` | The real target behind the bastion. Only used as the window title. |
| user in `-url` | A one-time session token (UUID) issued by the bastion. |
| password in `-url` | `''` means none; a real password is also accepted (quoted or percent-encoded). |
| host:port in `-url` | The bastion to connect to. |

Unknown options are ignored. Without a `-url` the arguments are passed straight
to tssh, so `go-shell.exe user@host -p 22` works for manual testing.

## Deployment

Build output goes to `C:\cmd\tool\go-shell.exe`; point the bastion's client path
there. That single file is all there is.

While a session is running during a build, the old binary is locked: Go renames
it to `go-shell.exe~` and still writes the new one, which the next session picks
up. The leftover is removed on the following build.

## Build

Requires Go 1.26+ (`GOTOOLCHAIN=auto` downloads it on demand).

```powershell
.\build.ps1     # tests, build go-shell.exe (icon + version info), deploy to C:\cmd\tool
.\icon.ps1      # only after changing assets/go-shell.svg
```

## Behaviour

- **rz / sz**: tssh's `EnableZmodem` detects Zmodem in the terminal stream and
  runs the local `rz` / `sz`, which are go-shell.exe itself (see below).
- **Symmetric UI**: remote `rz` opens a file picker; remote `sz` opens a folder
  picker. Set `GOSHELL_DOWNLOAD_DIR=<dir>` to always download there instead.
- **Name clashes**: a download never overwrites; it becomes `name (1).ext`.
  `rz -y` overwrites.
- **Password**: passed to tssh through `-o Password=`, never written to disk.
  tssh trims surrounding whitespace of `-o` values, so passwords with leading
  or trailing spaces are not supported.
- **Host key**: `StrictHostKeyChecking=accept-new`; recorded once in
  `~/.ssh/known_hosts`, a changed key is an error.
- **User ssh config**: bastion sessions run with `-F none`, so a personal
  `~/.ssh/config` cannot interfere.
- **Window title**: the `-newtab` target, to tell sessions apart.
- **Exit**: a non-zero exit waits for Enter so the window does not vanish.

## How rz / sz fit into one executable

tssh has no in-process hook for Zmodem: it runs `rz` and `sz` by name with
`exec.Command` and speaks the protocol over the child's stdin/stdout. So
go-shell.exe is a multi-call binary (busybox style):

1. On start it looks at the name it was launched as: `rz.exe` acts as rz,
   `sz.exe` acts as sz, anything else is the bastion launcher.
2. The launcher creates two **hard links** to itself named `rz.exe` and
   `sz.exe` under `%LOCALAPPDATA%\go-shell\rzsz\<key>\`, prepends that directory
   to PATH and starts tssh. `fsutil hardlink list` shows all three names are the
   same file. The key is derived from the exe's size and mtime, so a rebuild gets
   fresh links and old ones are cleaned up; without hard-link support the exe is
   copied instead.

The protocol comes from `github.com/xx25/go-zmodem` (MIT, pure Go, no
dependencies); `internal/zmodemcli` adds the lrzsz-compatible command line
(`-v -e -b -B N`), file handling, clash handling and mtime preservation. Data
flows through the stdin/stdout pipes tssh provides; no sockets are involved.

One local patch is carried in `third_party/go-zmodem` (`PATCH.md`): CR (0x0d)
and 0x8d are always escaped when sending. Upstream follows lrzsz and sends them
raw unless preceded by `@`, but a receiver that requested ESCCTL (lrzsz-win32's
`rz -e`) reports "Bad CRC" on a raw CR. Escaping is always allowed by the
protocol, so the stricter form is the safer one. Our own receiver advertises no
ESCCTL and accepts both forms.

The interop test in `internal/zmodemcli` runs the real `rz` / `sz` found on PATH
in both directions with 500 KB of random data; it was verified against the
lrzsz-win32 binaries before they were replaced.

## Icon

`assets/go-shell.svg` is the design: an Xshell-style deep-blue rounded tile
with a white `❯_` prompt, and the light blue Go gopher as the main subject.

```
assets/go-shell.svg ──tools/mkicon──► assets/go-shell.ico ──go-winres──► rsrc_windows_amd64.syso
                                       7 sizes, 16..256                 icon + version info
```

The `.syso` in the project root is linked automatically by `go build`.
`tools/mkicon` is a separate Go module: oksvg renders the SVG once at its native
256 px view box (oksvg does not scale stroke widths, so smaller sizes come from
resampling), and `cmd/icoascii` prints an .ico as colour-coded text for review.

## Debugging

- `GOSHELL_DEBUG=1` or `--debug`: tssh's own debug output.
- Every launch appends to `%TEMP%\go-shell\go-shell.log`: raw arguments
  (password masked), parsed connection, rz/sz paths, download dir, exit code.

## Layout

```
main.go                      entry: rz/sz dispatch → parse → log → rzsz → tssh
internal/rzsz/               multi-call detection, hard links + PATH
internal/zmodemcli/          rz/sz implementation (flags, files, Zmodem session)
internal/xshellargs/         xShell-style argument parsing
internal/tsshbridge/         parsed config → tssh arguments, tssh.TsshMain
third_party/go-zmodem/       vendored Zmodem library with a local patch
assets/go-shell.svg          icon design (.ico generated from it)
tools/mkicon/                SVG → multi-size ICO (separate Go module)
winres/winres.json           icon + version info for go-winres
build.ps1                    build + deploy
icon.ps1                     regenerate icon resources
```
