//go:build windows

package collect

import (
	"encoding/binary"
	"fmt"
	"math"
	"syscall"
	"testing"
	"unsafe"

	"github.com/shad272/diskseer/internal/model"
)

func TestInvalidDriveIDsNeverReachDeviceAPI(t *testing.T) {
	for _, id := range []string{"", "../file", "0\\path", "-1", "4294967295", "4294967296"} {
		if err := suDispositivo(id, func(syscall.Handle) error { t.Fatal("invalid device opened"); return nil }); err == nil {
			t.Fatal("invalid id accepted", id)
		}
	}
}

func TestSATLayoutMatchesArchitecture(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		if sizeScsiPassThrough != 44 || satBufferField != 20 || satSenseField != 24 || satCDBField != 28 {
			t.Fatal("invalid x86 SAT layout")
		}
	} else if sizeScsiPassThrough != 56 || satBufferField != 24 || satSenseField != 32 || satCDBField != 36 {
		t.Fatal("invalid 64-bit SAT layout")
	}
}

func TestNVMeRejectsShortAndOverflowingDriverResponses(t *testing.T) {
	buf := syntheticNVMeResponse()
	if _, err := parseNVMeResponse(buf, 560); err != nil {
		t.Fatal(err)
	}
	for _, size := range []uint32{0, 24, 48, 559, 1000} {
		if _, err := parseNVMeResponse(buf, size); err == nil {
			t.Fatalf("accepted short response %d", size)
		}
	}
	binary.LittleEndian.PutUint32(buf[24:], 0xfffffff0)
	if _, err := parseNVMeResponse(buf, 560); err == nil {
		t.Fatal("accepted overflowing offset")
	}
}

func syntheticNVMeResponse() []byte {
	buf := make([]byte, 560)
	binary.LittleEndian.PutUint32(buf[0:], 48)
	binary.LittleEndian.PutUint32(buf[4:], 48)
	binary.LittleEndian.PutUint32(buf[8:], 3)
	binary.LittleEndian.PutUint32(buf[12:], 2)
	binary.LittleEndian.PutUint32(buf[24:], 40)
	binary.LittleEndian.PutUint32(buf[28:], 512)
	payload := buf[48:]
	payload[3], payload[4] = 100, 10
	return buf
}

func TestNVMeCounterSaturationAndTemperatureAvailability(t *testing.T) {
	buf := syntheticNVMeResponse()
	payload := buf[48:]
	binary.LittleEndian.PutUint16(payload[1:], 273)
	binary.LittleEndian.PutUint64(payload[168:], 1)
	h, err := parseNVMeResponse(buf, uint32(len(buf)))
	if err != nil || !h.CompositeTempReported || h.CompositeTempC != 0 || h.MediaErrors != math.MaxUint64 ||
		len(h.SaturatedCounters) != 1 || h.SaturatedCounters[0] != "mediaErrors" {
		t.Fatalf("zero temperature and wide media counter: %v, %v", h, err)
	}
	payload[3] = 101
	if h, err := parseNVMeResponse(buf, uint32(len(buf))); h != nil || healthFailure(err) != "invalid_response" {
		t.Fatalf("accepted reserved spare percentage: %v, %v", h, err)
	}
	buf = syntheticNVMeResponse()
	buf[48+3], buf[48+4] = 0, 0
	buf[48+7] = 1 // reserved bytes alone do not attest presence of metrics
	if h, err := parseNVMeResponse(buf, uint32(len(buf))); h != nil || healthFailure(err) != "invalid_response" {
		t.Fatalf("accepted empty health log: %v, %v", h, err)
	}
}

func syntheticSMARTPage() []byte {
	page := make([]byte, smartAttributeDataSize)
	page[0] = 16
	scriviAttributo(page, 2, model.SMARTPendingSectors, 96, 96, 3)
	setSMARTChecksum(page)
	return page
}

func setSMARTChecksum(page []byte) {
	var sum byte
	for _, b := range page[:len(page)-1] {
		sum += b
	}
	page[len(page)-1] = -sum
}

func syntheticSMARTResponse() []byte {
	buf := make([]byte, sizeSendCmdOutHeader+smartAttributeDataSize)
	binary.LittleEndian.PutUint32(buf, smartAttributeDataSize)
	copy(buf[sizeSendCmdOutHeader:], syntheticSMARTPage())
	return buf
}

func TestSMARTDriverResponses(t *testing.T) {
	buf := syntheticSMARTResponse()
	data, err := parseSMARTResponse(buf, uint32(len(buf)))
	if err != nil || len(data.Attributes) != 1 || data.Attributes[0].Raw != 3 {
		t.Fatalf("valid SMART response: %v, %v", data, err)
	}
	buf[20]++
	if data, err = parseSMARTResponse(buf, uint32(len(buf))); data != nil || healthFailure(err) != "invalid_response" {
		t.Fatalf("accepted invalid SMART checksum: %v, %v", data, err)
	}
	buf[4] = 9
	if data, err = parseSMARTResponse(buf, sizeSendCmdOutHeader); data != nil || healthFailure(err) != "unsupported" {
		t.Fatalf("unclassifiable explicit unsupported SMART status: %v, %v", data, err)
	}
	page := syntheticSMARTPage()
	scriviAttributo(page, 14, model.SMARTPendingSectors, 100, 100, 0)
	setSMARTChecksum(page)
	if data, err = parseSMARTPage(page); data != nil || healthFailure(err) != "invalid_response" {
		t.Fatalf("duplicate SMART counter accepted: %v, %v", data, err)
	}
}

func syntheticSATResponse() []byte {
	buf := make([]byte, satDataOffset+satDataSize)
	binary.LittleEndian.PutUint16(buf, uint16(sizeScsiPassThrough))
	binary.LittleEndian.PutUint32(buf[12:], satDataSize)
	binary.LittleEndian.PutUint32(buf[satBufferField:], uint32(satDataOffset))
	copy(buf[satDataOffset:], syntheticSMARTPage())
	return buf
}

func TestSATDriverResponses(t *testing.T) {
	buf := syntheticSATResponse()
	data, err := parseSATResponse(buf, uint32(len(buf)))
	if err != nil || len(data.Attributes) != 1 {
		t.Fatalf("valid SAT response: %v, %v", data, err)
	}
	binary.LittleEndian.PutUint32(buf[12:], satDataSize-1)
	if data, err = parseSATResponse(buf, uint32(len(buf))); data != nil || healthFailure(err) != "invalid_response" {
		t.Fatalf("accepted truncated SAT data: %v, %v", data, err)
	}
	buf[2], buf[7] = 0x02, 8
	binary.LittleEndian.PutUint32(buf[satSenseField:], uint32(senseBufferOffset))
	buf[senseBufferOffset], buf[senseBufferOffset+1], buf[senseBufferOffset+2] = 0x72, 5, 0x20
	if data, err = parseSATResponse(buf, uint32(senseBufferOffset+8)); data != nil || healthFailure(err) != "unsupported" {
		t.Fatalf("unsupported bridge classification: %v, %v", data, err)
	}
}

func TestRefreshFailureClearsStaleCurrentMeasurements(t *testing.T) {
	d := model.Disk{BusType: "NVMe"}
	h := &model.NVMeHealth{PercentageUsedPct: 20, CompositeTempC: 34, CompositeTempReported: true, PowerOnHours: 50}
	applyDiskHealth(&d, diskHealth{nvme: h, source: "nvme"}, false)
	if d.NVMe == nil || d.TemperatureC == nil || d.WearPercent == nil || d.PowerOnHours == nil ||
		d.HealthAvailability != "available" || d.HealthSource != "nvme" {
		t.Fatalf("expected direct telemetry: %+v", d)
	}
	applyDiskHealth(&d, diskHealth{err: fmt.Errorf("read: %w", syscall.Errno(1167))}, true)
	if d.NVMe != nil || d.TemperatureC != nil || d.WearPercent != nil || d.PowerOnHours != nil ||
		d.HealthAvailability != "temporary_error" || d.ReadError == "" {
		t.Fatalf("old direct telemetry survived disconnection: %+v", d)
	}
	applyDiskHealth(&d, diskHealth{err: fmt.Errorf("read: %w", syscall.ERROR_ACCESS_DENIED)}, true)
	if d.HealthAvailability != "access_denied" {
		t.Fatalf("access failure reported as %s", d.HealthAvailability)
	}
}

func TestPhysicalDriveIdentityRejectsMismatchedSlot(t *testing.T) {
	buf := make([]byte, 40)
	binary.LittleEndian.PutUint32(buf, 40)
	binary.LittleEndian.PutUint32(buf[4:], 40)
	binary.LittleEndian.PutUint32(buf[16:], 2)
	buf[20] = 123
	id, err := parseDiskIdentity(buf, 40, 2)
	if err != nil || id[0] != 123 {
		t.Fatalf("valid device identity: %v, %v", id, err)
	}
	if id, err := parseDiskIdentity(buf, 40, 3); id != [16]byte{} || healthFailure(err) != "stale" {
		t.Fatalf("accepted identity with mismatched slot: %v, %v", id, err)
	}
	if id, err := parseDiskIdentity(buf, 39, 2); id != [16]byte{} || healthFailure(err) != "invalid_response" {
		t.Fatalf("accepted partial identity: %v, %v", id, err)
	}
}

func FuzzNVMeResponse(f *testing.F) {
	buf := syntheticNVMeResponse()
	f.Add(buf, uint32(len(buf)))
	f.Add([]byte{}, uint32(0))
	f.Fuzz(func(t *testing.T, buf []byte, size uint32) {
		_, _ = parseNVMeResponse(buf, size)
	})
}

func FuzzSMARTResponse(f *testing.F) {
	ata, sat := syntheticSMARTResponse(), syntheticSATResponse()
	f.Add(ata, uint32(len(ata)))
	f.Add(sat, uint32(len(sat)))
	f.Add([]byte{}, uint32(0))
	f.Fuzz(func(t *testing.T, buf []byte, size uint32) {
		_, _ = parseSMARTResponse(buf, size)
		_, _ = parseSATResponse(buf, size)
	})
}
