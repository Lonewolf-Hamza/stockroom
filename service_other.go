//go:build !windows

package main

import "errors"

func isService() bool { return false }

func runService(run func(stop <-chan struct{}) error) error { return run(make(chan struct{})) }

func installService([]string, string) error {
	return errors.New("--install-service is for Windows. On Linux, use the systemd guide in docs/SERVER.md")
}

func uninstallService() error {
	return errors.New("--uninstall-service is for Windows. On Linux, run: sudo systemctl disable --now stockroom")
}
