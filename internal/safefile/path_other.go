//go:build !windows

package safefile

import "path/filepath"

func LocalPath(path string) (string, error) { return filepath.Abs(path) }
