//go:build windows

package safefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var driveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

// LocalPath rejects network paths, device names, alternate streams and
// redirection through reparse points. Walk from the root to avoid following
// an intermediate redirect. This is a preflight, not a filesystem sandbox.
func LocalPath(path string) (string, error) {
	const invalid = "choose a regular file on a local drive without redirects"
	if strings.TrimSpace(path) == "" || strings.HasPrefix(filepath.FromSlash(path), `\\`) {
		return "", errors.New(invalid)
	}
	// GetFullPathName may remove a trailing dot before we see the result.
	raw := filepath.FromSlash(path)
	for _, part := range strings.Split(raw[len(filepath.VolumeName(raw)):], `\`) {
		if part == "." || part == ".." || part == "" {
			continue
		}
		if strings.TrimRight(part, ". ") != part || strings.Contains(part, ":") {
			return "", errors.New(invalid)
		}
		name, _, _ := strings.Cut(part, ".")
		switch strings.ToUpper(strings.TrimRight(name, " ")) {
		case "NUL", "AUX", "PRN", "CON", "CONIN$", "CONOUT$":
			return "", errors.New(invalid)
		}
		if !filepath.IsLocal(name) && name != "" {
			return "", errors.New(invalid)
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	vol := filepath.VolumeName(abs)
	if len(vol) != 2 || len(abs) <= 3 || !filepath.IsLocal(abs[3:]) || strings.Contains(abs[3:], ":") {
		return "", errors.New(invalid)
	}
	root, err := syscall.UTF16PtrFromString(abs[:3])
	if err != nil {
		return "", err
	}
	const remoteDrive = 4
	if kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(root))); kind <= 1 || kind == remoteDrive {
		return "", errors.New(invalid)
	}
	parent := abs[:3]
	for _, part := range strings.Split(abs[3:], `\`) {
		if strings.TrimRight(part, ". ") != part {
			return "", errors.New(invalid)
		}
		parent = filepath.Join(parent, part)
		info, err := os.Lstat(parent)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if attr, ok := info.Sys().(*syscall.Win32FileAttributeData); !ok || attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return "", errors.New(invalid)
		}
	}
	return abs, nil
}
