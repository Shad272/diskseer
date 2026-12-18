//go:build windows

package collect

import (
	"encoding/binary"
	"fmt"
	"syscall"

	"github.com/shad272/diskseer/internal/model"
)

// StorageDeviceProperty predates Windows 7. Seek-penalty support is queried
// separately: unsupported properties produce unknown values, never a guess.
func identifyDisk(d *model.Disk) {
	unknownBus := d.BusType == "" || d.BusType == "Unspecified" || d.BusType == "Unknown"
	unknownMedia := d.MediaType == "" || d.MediaType == "Unspecified"
	if d.BusType == "NVMe" && unknownMedia {
		d.MediaType = "SSD"
		return
	}
	if !unknownBus && (!unknownMedia || (d.BusType != "ATA" && d.BusType != "SATA")) {
		return
	}
	_ = suDispositivo(d.DeviceID, func(h syscall.Handle) error {
		query := make([]byte, 12)
		buf := make([]byte, 1024)
		var returned uint32
		if unknownBus {
			if err := syscall.DeviceIoControl(h, ioctlStorageQueryProperty, &query[0], uint32(len(query)), &buf[0], uint32(len(buf)), &returned, nil); err != nil {
				return err
			}
			if returned < 32 || returned > uint32(len(buf)) || binary.LittleEndian.Uint32(buf[4:]) < 32 {
				return fmt.Errorf("invalid storage device descriptor")
			}
			switch binary.LittleEndian.Uint32(buf[28:]) {
			case 1:
				d.BusType = "SCSI"
			case 3:
				d.BusType = "ATA"
			case 7:
				d.BusType = "USB"
			case 8:
				d.BusType = "RAID"
			case 9:
				d.BusType = "iSCSI"
			case 11:
				d.BusType = "SATA"
			case 12:
				d.BusType = "SD"
			case 13:
				d.BusType = "MMC"
			case 14:
				d.BusType = "Virtual"
			case 15:
				d.BusType = "File Backed Virtual"
			case 16:
				d.BusType = "Spaces"
			case 17:
				d.BusType = "NVMe"
				d.MediaType = "SSD"
			}
		}
		if !unknownMedia {
			return nil
		}
		if d.BusType != "ATA" && d.BusType != "SATA" {
			return nil
		}
		binary.LittleEndian.PutUint32(query, 7) // StorageDeviceSeekPenaltyProperty
		if err := syscall.DeviceIoControl(h, ioctlStorageQueryProperty, &query[0], uint32(len(query)), &buf[0], uint32(len(buf)), &returned, nil); err != nil {
			return err
		}
		if returned >= 9 && returned <= uint32(len(buf)) && binary.LittleEndian.Uint32(buf[4:]) >= 9 {
			switch buf[8] {
			case 0:
				d.MediaType = "SSD"
			case 1:
				d.MediaType = "HDD"
			}
		}
		return nil
	})
}
