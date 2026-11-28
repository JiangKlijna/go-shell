//go:build !windows

package main

// useUTF8Console is a no-op: POSIX terminals are UTF-8 by default.
func useUTF8Console() {}
