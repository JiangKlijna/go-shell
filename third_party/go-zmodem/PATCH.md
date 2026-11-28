# Local patch against upstream

Vendored from `github.com/xx25/go-zmodem` at
`v0.0.0-20261127134736-fa5e3f74f530` (MIT), wired in through a `replace`
directive in the root `go.mod`. Test files were dropped so that only this
repository's own tests run.

## escape.go: always escape CR (0x0d) and 0x8d

Upstream keeps lrzsz's rule and sends these two bytes raw unless the
preceding byte is `'@'`, in both the standard and the escape-all table.
A receiver that has requested `ESCCTL` may treat any unescaped control-class
byte as an error: lrzsz-win32's `rz -e` answers every data subpacket that
contains a raw CR with "Bad CRC" until the transfer is aborted, while the
same data is accepted without `-e`.

Escaping is permitted anywhere in the protocol and every conforming receiver
undoes it, so the table now marks both bytes as `escMust`. This was verified
against the lrzsz-win32 binaries in both directions with random data.

Drop this directory and the `replace` directive once upstream behaves the
same way.
