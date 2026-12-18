package safefile

import (
	"path/filepath"
	"testing"
)

func TestLocalFileBoundary(t *testing.T) {
	for _, path := range []string{"", `\\host.invalid\share\file.html`, `//host.invalid/share/report.html`, `\\.\PhysicalDrive0`, `\\?\C:\screen.html`, `NUL.html`, `AUX`, `C:\report.html:stream`, `name.html.`} {
		if _, err := LocalPath(path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	path := filepath.Join(t.TempDir(), "rapport è.html")
	if result, err := LocalPath(path); err != nil || result != path {
		t.Fatalf("local path %q %v", result, err)
	}
}
