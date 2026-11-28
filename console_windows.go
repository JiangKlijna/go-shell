//go:build windows

package main

import "syscall"

// cpUTF8 is the Windows code page identifier for UTF-8.
const cpUTF8 = 65001

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

// useUTF8Console switches the console output code page to UTF-8 so that the
// Chinese notices printed before tssh takes over are not mangled on a GBK
// console (code page 936). tssh does the same once it starts.
func useUTF8Console() {
	_, _, _ = kernel32.NewProc("SetConsoleOutputCP").Call(uintptr(cpUTF8))
}
