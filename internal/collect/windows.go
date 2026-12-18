//go:build windows

package collect

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/platform"
	"github.com/shad272/diskseer/internal/tuning"
)

//go:embed probe_windows.ps1
var probeScript string

func collectContext(ctx context.Context, p tuning.Profile) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	snap, inventoryErr := inventoryFromPowerShell(ctx, p)
	if ctx.Err() != nil {
		return snap, ctx.Err()
	}
	if len(snap.Volumes) == 0 {
		snap.Volumes = nativeVolumeInventory(ctx)
		if len(snap.Volumes) > 0 {
			snap.CollectionNotes = append(snap.CollectionNotes, "native-volumes")
		}
	}
	if len(snap.Disks) == 0 && len(snap.Volumes) == 0 {
		if inventoryErr != nil {
			return snap, inventoryErr
		}
		return snap, fmt.Errorf("inventory unavailable: no devices or local volumes returned")
	}
	if len(snap.Disks) == 0 {
		snap.CollectionNotes = append(snap.CollectionNotes, "windows-inventory-unavailable")
	}
	captureVolumeIdentities(ctx, snap.Volumes)
	hdd := false
	for _, d := range snap.Disks {
		if d.IsSystemDisk && (d.MediaType == "" || d.MediaType == "Unspecified" || d.MediaType == "HDD") {
			hdd = true
		}
	}
	parallel(ctx, len(snap.Disks), p.DiskWorkers(len(snap.Disks), hdd), func(i int) {
		disk := &snap.Disks[i]
		identifyDisk(disk)
		applyDiskHealth(disk, probeDiskHealth(ctx, *disk), false)
	})
	if ctx.Err() != nil {
		return snap, ctx.Err()
	}
	snap.Time = time.Now()
	return snap, nil
}

func inventoryFromPowerShell(ctx context.Context, p tuning.Profile) (model.Snapshot, error) {
	ps := platform.SystemExecutable(filepath.Join("WindowsPowerShell", "v1.0", "powershell.exe"))
	if _, err := os.Stat(ps); err != nil {
		return model.Snapshot{}, fmt.Errorf("Windows PowerShell unavailable; inventory cannot be collected")
	}
	// This plain command is fixed application code, with no interpolated
	// arguments. It runs without a temporary script or an execution-policy flag.
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", probeScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = time.Second
	limit := p.OutputLimit
	if limit < 1 {
		limit = 4 << 20
	}
	out := &boundedBuffer{limit: limit}
	cmd.Stdout = out
	err := cmd.Run()
	if ctx.Err() != nil {
		return model.Snapshot{}, fmt.Errorf("collection cancelled or timed out: %w", ctx.Err())
	}
	if err != nil {
		return model.Snapshot{}, fmt.Errorf("esecuzione raccoglitore: %w", err)
	}

	var snap model.Snapshot
	if err := json.Unmarshal(bytes.TrimPrefix(out.Bytes(), []byte{0xef, 0xbb, 0xbf}), &snap); err != nil {
		return model.Snapshot{}, fmt.Errorf("json non valido dal raccoglitore: %w", err)
	}
	return snap, nil
}
