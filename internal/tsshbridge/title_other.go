//go:build !windows

package tsshbridge

import (
	"fmt"
	"os"
)

// setTitle sets the terminal title with the OSC 0 escape sequence, the same
// way tssh does on its own; every terminal on Linux and macOS honours it.
func setTitle(title string) {
	if title != "" {
		fmt.Fprintf(os.Stderr, "\033]0;%s\007", title)
	}
}
