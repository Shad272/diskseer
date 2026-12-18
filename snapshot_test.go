package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shad272/diskseer/internal/model"
)

func TestSnapshotImportValidation(t *testing.T) {
	for _, tc := range []struct {
		name, contents string
		wantError      bool
	}{
		{"legacy", `{"system":{},"disks":[],"volumes":[]}`, false},
		{"utf8 BOM", "\xef\xbb\xbf" + `{"schemaVersion":2,"system":{},"disks":null,"volumes":null}`, false},
		{"unknown version", `{"schemaVersion":3,"system":{},"disks":[],"volumes":[]}`, true},
		{"missing inventory", `{"disks":[]}`, true},
		{"invalid drive letter", `{"system":{},"disks":[],"volumes":[{"driveLetter":"C:"}]}`, true},
		{"unsafe text", `{"system":{"model":"\u001b"},"disks":[],"volumes":[]}`, true},
		{"trailing content", `{"system":{},"disks":[],"volumes":[]} {}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "snapshot.json")
			if err := os.WriteFile(path, []byte(tc.contents), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readSnapshot(path); (err != nil) != tc.wantError {
				t.Fatalf("readSnapshot error = %v, want error = %t", err, tc.wantError)
			}
		})
	}
}

func TestImportedTelemetryCannotTurnMissingCountersIntoZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	data := []byte(`{"system":{},"volumes":[],"disks":[{"deviceId":"0","busType":"NVMe","healthAvailability":"available","nvme":{}},{"deviceId":"1","busType":"SATA","healthAvailability":"available","smart":{"attributes":[{"id":197}]}}]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, disk := range snapshot.Disks {
		if disk.HealthAvailability != model.HealthInvalidResponse || disk.NVMe != nil || disk.SMART != nil {
			t.Fatalf("accepted incomplete telemetry for device %s", disk.DeviceID)
		}
	}
}

func TestComparisonUsesComparableRawCounters(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	fixture := func(at time.Time, raw uint64) model.Snapshot {
		return model.Snapshot{Time: at, Disks: []model.Disk{{DeviceID: "5", Model: "Synthetic SATA", BusType: "SATA", SizeBytes: 50000000,
			HealthAvailability: model.HealthAvailable, HealthSource: "ata_smart",
			SMART: &model.SMARTData{Attributes: []model.SMARTAttribute{{ID: model.SMARTCRCErrors, Raw: raw}}}}}}
	}
	earlier, later := fixture(now, 7), fixture(now.Add(time.Hour), 10)
	result, err := compareSnapshots(earlier, later, 5)
	if err != nil || len(result.Counters) != 1 || result.Counters[0] != (counterDelta{"attribute199", 7, 10, "increased"}) {
		t.Fatalf("comparison = %+v, %v", result, err)
	}
	for _, tc := range []struct {
		name string
		edit func(*model.Snapshot)
	}{
		{"device changed", func(s *model.Snapshot) { s.Disks[0].Model += " replacement" }},
		{"source changed", func(s *model.Snapshot) { s.Disks[0].HealthSource = "sat_smart" }},
		{"ambiguous index", func(s *model.Snapshot) { s.Disks = append(s.Disks, s.Disks[0]) }},
		{"stale", func(s *model.Snapshot) { s.Disks[0].HealthAvailability = model.HealthStale }},
		{"redacted", func(s *model.Snapshot) { s.Anonimizza() }},
		{"clock", func(s *model.Snapshot) { s.Time = now }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := later.Clona()
			tc.edit(&candidate)
			if _, err := compareSnapshots(earlier, candidate, 5); err == nil {
				t.Fatal("accepted an invalid comparison")
			}
		})
	}
}

func TestRedactionCoversNestedStringsAndKeepsRawInventory(t *testing.T) {
	const marker = "PRIVATE-MARKER"
	input := model.Snapshot{
		CollectionNotes: []string{marker}, System: model.System{OS: marker, OSVersion: marker},
		Disks: []model.Disk{{DeviceID: marker, Model: marker, BusType: marker, HealthSource: marker, ReadError: marker,
			SMART: &model.SMARTData{Attributes: []model.SMARTAttribute{{ID: 197, Name: marker, Raw: 5}}},
			NVMe:  &model.NVMeHealth{SaturatedCounters: []string{marker, "mediaErrors"}}}},
		Volumes: []model.Volume{{DriveLetter: marker, FileSystem: marker, ReadError: marker, OperationalStatus: marker}},
	}
	output := snapshotForOutput(input, true)
	data, err := json.Marshal(output)
	if err != nil || strings.Contains(string(data), marker) || !output.Redacted {
		t.Fatalf("redacted export leaked a marker: %s, %v", data, err)
	}
	if input.Disks[0].DeviceID != marker || input.Disks[0].SMART.Attributes[0].Name != marker || output.Disks[0].SMART.Attributes[0].Raw != 5 {
		t.Fatal("redaction changed input identity or output measurements")
	}
}
