//go:build windows

package collect

import (
	"context"
	"strings"
	"syscall"
	"unsafe"

	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/platform"
	"github.com/shad272/diskseer/internal/tuning"
)

// Aggiornamento rapido dei soli valori che cambiano nel tempo.
//
// Collect impiega un paio di secondi perché avvia PowerShell per farsi dare
// l'inventario della macchina. In un ciclo che si ripete ogni pochi secondi
// sarebbe insostenibile, e per giunta inutile: marca, modello e capacità dei
// dischi non cambiano mentre il programma è acceso.
//
// Cambiano tre cose: le temperature, i contatori interni dei dischi e lo
// spazio libero sui volumi. Tutte e tre si leggono con chiamate diritte al
// sistema, in millisecondi. Questo file legge quelle e lascia stare il resto.

var (
	procGetDiskFreeSpaceExW = kernel32Refresh.NewProc("GetDiskFreeSpaceExW")
	procGetDriveTypeW       = kernel32Refresh.NewProc("GetDriveTypeW")
	procGetLogicalDrives    = kernel32Refresh.NewProc("GetLogicalDrives")
	procGetVolumeInfoW      = kernel32Refresh.NewProc("GetVolumeInformationW")
	procGetVolumeNameW      = kernel32Refresh.NewProc("GetVolumeNameForVolumeMountPointW")
	kernel32Refresh         = syscall.NewLazyDLL("kernel32.dll")
)

// Refresh riporta uno snapshot già raccolto al valore attuale.
//
// Modifica lo snapshot sul posto invece di restituirne uno nuovo: chi lo
// chiama ha già in mano l'inventario, e ricostruirlo da zero significherebbe
// pagare di nuovo i due secondi che stiamo cercando di evitare.
func Refresh(s *model.Snapshot) {
	p, _ := tuning.Select(platform.Detect(), "auto", 0)
	_ = RefreshContext(context.Background(), s, p)
}

func RefreshContext(ctx context.Context, s *model.Snapshot, p tuning.Profile) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	aggiornaSpazioLibero(ctx, s)

	// Reuse the initial inventory and refresh only native measurements.
	hdd := false
	for _, d := range s.Disks {
		if d.IsSystemDisk && (d.MediaType == "HDD" || d.MediaType == "Unspecified") {
			hdd = true
		}
	}
	parallel(ctx, len(s.Disks), p.DiskWorkers(len(s.Disks), hdd), func(i int) {
		d := &s.Disks[i]
		applyDiskHealth(d, probeDiskHealth(ctx, *d), true)
	})

	Normalize(s)
	return ctx.Err()
}

func captureVolumeIdentities(ctx context.Context, volumes []model.Volume) {
	for i := range volumes {
		if ctx.Err() != nil {
			return
		}
		v := &volumes[i]
		if v.ProbeIdentity == "" {
			v.ProbeIdentity = localVolumeIdentity(localVolumeRoot(v.DriveLetter))
		}
	}
}

func aggiornaSpazioLibero(ctx context.Context, s *model.Snapshot) {
	for i := range s.Volumes {
		if ctx.Err() != nil {
			return
		}
		v := &s.Volumes[i]
		path := localVolumeRoot(v.DriveLetter)
		identity := localVolumeIdentity(path)
		if !checkVolumeIdentity(v, identity) {
			continue
		}
		// Query the volume by its mount identity while still verifying that
		// the drive letter points there when we publish the measurements.
		target, _ := syscall.UTF16PtrFromString(identity)
		total, free, ok := volumeSpace(target)
		if !checkVolumeIdentity(v, localVolumeIdentity(path)) {
			continue
		}
		if !ok {
			v.ReadError = "unavailable"
			continue
		}
		v.SizeBytes = total
		v.FreeBytes = free
	}
}

func checkVolumeIdentity(v *model.Volume, current string) bool {
	if current == "" || v.ProbeIdentity == "" {
		v.ReadError = "unavailable"
		return false
	}
	if !strings.EqualFold(current, v.ProbeIdentity) {
		v.ReadError = "stale"
		v.SizeBytes, v.FreeBytes = 0, 0
		v.FileSystem, v.HealthStatus, v.OperationalStatus = "", "", ""
		return false
	}
	v.ReadError = ""
	return true
}

func localVolumeIdentity(path *uint16) string {
	if path == nil {
		return ""
	}
	var name [64]uint16
	result, _, _ := procGetVolumeNameW.Call(uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(name[:])
}

func localVolumeRoot(letter string) *uint16 {
	if len(letter) != 1 || !((letter[0] >= 'A' && letter[0] <= 'Z') || (letter[0] >= 'a' && letter[0] <= 'z')) {
		return nil
	}
	path, _ := syscall.UTF16PtrFromString(letter + `:\`)
	typeID, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(path)))
	if typeID != 2 && typeID != 3 { // DRIVE_REMOVABLE or DRIVE_FIXED, never network drives
		return nil
	}
	return path
}

func volumeSpace(path *uint16) (total, free uint64, ok bool) {
	if path == nil {
		return 0, 0, false
	}
	// Both values use the caller's effective quota. Mixing OS-wide free
	// bytes with the caller's effective total can produce over 100% free.
	r, _, _ := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), 0)
	return total, free, r != 0 && total != 0 && free <= total
}

func nativeVolumeInventory(ctx context.Context) []model.Volume {
	mask, _, _ := procGetLogicalDrives.Call()
	var volumes []model.Volume
	for i := 0; i < 26 && ctx.Err() == nil; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		path := localVolumeRoot(letter)
		identity := localVolumeIdentity(path)
		total, free, ok := volumeSpace(path)
		if !ok {
			continue
		}
		var fileSystem [32]uint16
		procGetVolumeInfoW.Call(uintptr(unsafe.Pointer(path)), 0, 0, 0, 0, 0,
			uintptr(unsafe.Pointer(&fileSystem[0])), uintptr(len(fileSystem)))
		volumes = append(volumes, model.Volume{DriveLetter: letter, SizeBytes: total,
			FreeBytes: free, FileSystem: syscall.UTF16ToString(fileSystem[:]), ProbeIdentity: identity})
	}
	return volumes
}
