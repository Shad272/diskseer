//go:build windows

package collect

import (
	"context"
	"math"
	"strings"
	"syscall"

	"github.com/shad272/diskseer/internal/model"
)

type diskHealth struct {
	nvme     *model.NVMeHealth
	smart    *model.SMARTData
	identity [16]byte
	source   string
	err      error
}

func probeDiskHealth(ctx context.Context, d model.Disk) diskHealth {
	if ctx.Err() != nil {
		return diskHealth{err: telemetryError{"temporary_error", "collection cancelled"}}
	}
	bus := strings.ToLower(d.BusType)
	access := uint32(passThroughAccess)
	switch bus {
	case "nvme":
		access = 0
	case "raid", "spaces", "storage spaces", "virtual", "file backed virtual", "filebackedvirtual", "iscsi", "sd", "mmc":
		return diskHealth{err: telemetryError{"unsupported", "no direct health path for this storage transport"}}
	}
	var result diskHealth
	result.err = withDevice(d.DeviceID, access, func(h syscall.Handle) error {
		id, idErr := physicalDiskIdentity(h, d.DeviceID)
		if healthFailure(idErr) == "stale" ||
			(d.ProbeIdentity != [16]byte{} && d.ProbeIdentity != id) {
			return telemetryError{"stale", "disk identity changed or became unavailable; rescan inventory"}
		}
		result.identity = id
		if ctx.Err() != nil {
			return telemetryError{model.HealthTemporaryError, "collection cancelled"}
		}
		var err error
		if bus == "nvme" {
			result.source = "nvme"
			result.nvme, err = leggiPaginaSalute(h, d.DeviceID)
			return err
		}
		switch bus {
		case "usb", "scsi", "sas", "1394", "ieee 1394":
			// SCSI transports may translate ATA SMART via SAT.
		default:
			result.source = "ata_smart"
			result.smart, err = leggiAttributiSMART(h, d.DeviceID)
			if err == nil || ctx.Err() != nil || !canTryAlternateHealthCommand(err) {
				return err
			}
		}
		result.source = "sat_smart"
		var satErr error
		result.smart, satErr = readSMARTOnSAT(ctx, h)
		if satErr == nil {
			return nil
		}
		return moreSpecificHealthError(err, satErr)
	})
	return result
}

func applyDiskHealth(d *model.Disk, h diskHealth, refresh bool) {
	d.ReadError = ""
	d.SMART, d.NVMe = h.smart, h.nvme
	d.HealthSource = ""
	if h.identity != [16]byte{} {
		d.ProbeIdentity = h.identity
	}
	if refresh {
		// These are the values that the live probe replaces. An earlier reading
		// of any of them must not become evidence of the current disk state.
		d.TemperatureC = nil
		d.WearPercent = nil
		d.PowerOnHours = nil
	}
	if h.err != nil {
		d.HealthAvailability = healthFailure(h.err)
		if refresh {
			d.ReadError = string(d.HealthAvailability)
		}
		if d.HealthAvailability == model.HealthStale {
			d.HealthStatus = ""
			d.TemperatureMaxC = nil
			d.StartStopCycles = nil
			d.ReadErrorsTotal, d.ReadErrorsUncorr = nil, nil
			d.WriteErrTotal, d.WriteErrUncorr = nil, nil
		}
		return
	}
	d.HealthAvailability = "available"
	d.HealthSource = h.source

	if h.nvme != nil {
		d.WearPercent = &h.nvme.PercentageUsedPct
		if h.nvme.CompositeTempReported {
			d.TemperatureC = &h.nvme.CompositeTempC
		}
		if h.nvme.PowerOnHours < math.MaxUint64 {
			d.PowerOnHours = &h.nvme.PowerOnHours
		}
	}
	// The low-byte temperature decoding is a convention on many HDDs.
	// Leave the raw attributes visible for other models and formats.
	if h.smart != nil && d.TemperatureC == nil && d.MediaType == "HDD" {
		if t, ok := temperaturaDaSMART(*h.smart); ok {
			d.TemperatureC = &t
		}
	}
}
