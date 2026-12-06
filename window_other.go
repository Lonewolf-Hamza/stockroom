//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// openWindow: the Mac and Linux builds open the browser instead (the --desktop preview for testing).
func openWindow(url, _ string) {
	fmt.Println("Stockroom desktop preview:", url, "(Ctrl+C to stop)")
	if os.Getenv("STOCKROOM_NO_BROWSER") == "" {
		openBrowser(url)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}

func singleInstance() bool { return true }

func messageBox(text string, isError bool) { fmt.Fprintln(os.Stderr, text) }
