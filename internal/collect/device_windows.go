//go:build windows

package collect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"syscall"

	"github.com/shad272/diskseer/internal/model"
)

// The access bits of the Windows legacy SMART and SCSI pass-through IOCTLs
// require this handle access. All the command payloads used here are reads.
const passThroughAccess = syscall.GENERIC_READ | syscall.GENERIC_WRITE

type telemetryError struct {
	availability model.HealthAvailability
	detail       string
}

func (e telemetryError) Error() string { return e.detail }

func healthFailure(err error) model.HealthAvailability {
	var telemetry telemetryError
	if errors.As(err, &telemetry) {
		return telemetry.availability
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case 1, 50, 120: // INVALID_FUNCTION, NOT_SUPPORTED, CALL_NOT_IMPLEMENTED
			return "unsupported"
		case 5, 1314: // ACCESS_DENIED, PRIVILEGE_NOT_HELD
			return "access_denied"
		case 2, 3, 20, 21, 32, 55, 121, 170, 995, 1117, 1167, 1460:
			// Missing, disconnected, busy, aborted, I/O error or timeout.
			return "temporary_error"
		}
	}
	return "unavailable"
}

func moreSpecificHealthError(first, second error) error {
	if first == nil {
		return second
	}
	// A path with an inconclusive failure prevents ruling out support even
	// when a different driver command is explicitly unsupported.
	if healthFailure(first) == "unsupported" && healthFailure(second) == "unavailable" {
		return second
	}
	if healthFailure(second) == "unsupported" && healthFailure(first) == "unavailable" {
		return first
	}
	priority := func(err error) int {
		switch healthFailure(err) {
		case "invalid_response":
			return 4
		case "temporary_error":
			return 3
		case "access_denied":
			return 2
		case "unsupported":
			return 1
		}
		return 0
	}
	if priority(second) > priority(first) {
		return second
	}
	return first
}

func openDevice(path string, access uint32) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	const condivisione = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE

	h, err := syscall.CreateFile(p, access, condivisione, nil,
		syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return syscall.InvalidHandle, fmt.Errorf("apertura di %s: %w", path, err)
	}
	return h, nil
}

func suDispositivo(deviceID string, fn func(syscall.Handle) error) error {
	return withDevice(deviceID, 0, fn)
}

func withDevice(deviceID string, access uint32, fn func(syscall.Handle) error) error {
	if n, err := strconv.ParseUint(deviceID, 10, 32); err != nil || n == 0xffffffff {
		return telemetryError{"unavailable", "physical drive number unavailable"}
	}
	path := `\\.\PhysicalDrive` + deviceID
	h, err := openDevice(path, access)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	return fn(h)
}

const (
	ioctlStorageGetDeviceNumberEx = 0x2D1084
	storageDeviceNumberExSize     = 40
)

func physicalDiskIdentity(h syscall.Handle, deviceID string) ([16]byte, error) {
	var buf [storageDeviceNumberExSize]byte
	var returned uint32
	if err := syscall.DeviceIoControl(h, ioctlStorageGetDeviceNumberEx, nil, 0,
		&buf[0], uint32(len(buf)), &returned, nil); err != nil {
		return [16]byte{}, err
	}
	expected, _ := strconv.ParseUint(deviceID, 10, 32)
	return parseDiskIdentity(buf[:], returned, uint32(expected))
}

func parseDiskIdentity(buf []byte, returned uint32, expected uint32) ([16]byte, error) {
	var id [16]byte
	// Five ULONGs, a GUID, and the partition number ULONG. The SDK
	// structure contains no pointer-sized fields on either Windows ABI.
	if returned != storageDeviceNumberExSize || len(buf) < storageDeviceNumberExSize ||
		binary.LittleEndian.Uint32(buf) != storageDeviceNumberExSize || binary.LittleEndian.Uint32(buf[4:]) != storageDeviceNumberExSize {
		return id, telemetryError{"invalid_response", "invalid device identity descriptor"}
	}
	if binary.LittleEndian.Uint32(buf[16:]) != expected {
		return id, telemetryError{"stale", "disk number changed; rescan inventory"}
	}
	copy(id[:], buf[20:36])
	return id, nil
}

func canTryAlternateHealthCommand(err error) bool {
	// A refused or unclassifiable command can mean the bridge needs the
	// other format. A cancelled, denied or malformed read ends the probe.
	switch healthFailure(err) {
	case model.HealthUnsupported, model.HealthUnavailable:
		return true
	default:
		return false
	}
}
