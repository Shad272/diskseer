//go:build windows

// Package gui opens the offline dashboard with the system's HTML association.
package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/shad272/diskseer/internal/platform"
	"github.com/shad272/diskseer/internal/safefile"
)

func Open(path string) error {
	abs, err := safefile.LocalPath(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(abs), ".html") {
		return fmt.Errorf("dashboard must be a local .html file")
	}
	if info, err := os.Stat(abs); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("dashboard is not a readable regular file")
	}
	file, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return err
	}
	library := platform.SystemExecutable("shell32.dll")
	if library == "" {
		return fmt.Errorf("Windows system directory unavailable")
	}
	shell := syscall.NewLazyDLL(library)
	open := shell.NewProc("ShellExecuteW")
	if err := open.Find(); err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	result, _, _ := open.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("Windows could not open the dashboard (code %d)", result)
	}
	return nil
}
