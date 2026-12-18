package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
	"github.com/shad272/diskseer/internal/safefile"
)

const maxSnapshotBytes = 8 << 20

func snapshotForOutput(s model.Snapshot, redact bool) model.Snapshot {
	if redact || s.Redacted {
		s = s.Clona()
		s.Anonimizza()
	}
	return s
}

func readSnapshot(path string) (model.Snapshot, error) {
	var snapshot model.Snapshot
	path, err := safefile.LocalPath(path)
	if err != nil {
		return snapshot, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return snapshot, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSnapshotBytes {
		return snapshot, errors.New("snapshot must be a regular JSON file of at most 8 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return snapshot, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return snapshot, err
	}
	if !info.Mode().IsRegular() {
		return snapshot, errors.New("snapshot must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSnapshotBytes+1))
	if err != nil {
		return snapshot, err
	}
	if len(data) > maxSnapshotBytes {
		return snapshot, errors.New("snapshot exceeds 8 MiB")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) {
		return snapshot, errors.New("expected a UTF-8 snapshot")
	}
	if err := checkJSONStructure(data); err != nil {
		return snapshot, fmt.Errorf("invalid snapshot JSON: %w", err)
	}
	var envelope struct {
		System  json.RawMessage `json:"system"`
		Disks   json.RawMessage `json:"disks"`
		Volumes json.RawMessage `json:"volumes"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return snapshot, fmt.Errorf("invalid snapshot JSON: %w", err)
	}
	if !bytes.HasPrefix(envelope.System, []byte("{")) || envelope.Disks == nil || envelope.Volumes == nil {
		return snapshot, errors.New("snapshot must contain system, disks and volumes")
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return model.Snapshot{}, fmt.Errorf("invalid snapshot: %w", err)
	}
	verifyImportedReadings(envelope.Disks, snapshot.Disks)
	var volumes []struct {
		Free *uint64 `json:"freeBytes"`
	}
	if err := json.Unmarshal(envelope.Volumes, &volumes); err != nil || len(volumes) != len(snapshot.Volumes) {
		return model.Snapshot{}, errors.New("invalid volume inventory")
	}
	for i, v := range volumes {
		if v.Free == nil || *v.Free > snapshot.Volumes[i].SizeBytes {
			// A zero size means space is unknown. Preserve filesystem warnings.
			snapshot.Volumes[i].SizeBytes, snapshot.Volumes[i].FreeBytes = 0, 0
		}
	}
	switch snapshot.SchemaVersion {
	case 0, 1, model.SnapshotSchema:
	default:
		return model.Snapshot{}, fmt.Errorf("unsupported snapshot schema %d", snapshot.SchemaVersion)
	}
	if !printableSnapshot(reflect.ValueOf(snapshot)) {
		return model.Snapshot{}, errors.New("snapshot contains control characters")
	}
	for _, volume := range snapshot.Volumes {
		letter := volume.DriveLetter
		if letter != "" && (len(letter) != 1 || strings.IndexByte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", letter[0]) < 0) {
			return model.Snapshot{}, errors.New("invalid drive letter in snapshot")
		}
	}
	return snapshot, nil
}

// Bound expansion before allocating typed slices. Go merges duplicate JSON
// fields (including case aliases), which can combine distinct device records.
func checkJSONStructure(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	remaining := 200000
	var visit func(int) error
	visit = func(depth int) error {
		remaining--
		if depth > 32 || remaining < 0 {
			return errors.New("snapshot too complex")
		}
		t, err := dec.Token()
		if err != nil {
			return err
		}
		if value, ok := t.(string); ok && len(value) > 16384 {
			return errors.New("snapshot text too long")
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return nil
		}
		keys := make(map[string]bool)
		for n := 0; dec.More(); n++ {
			if n >= 4096 {
				return errors.New("too many entries in snapshot collection")
			}
			if t == json.Delim('{') {
				token, err := dec.Token()
				if err != nil {
					return err
				}
				name, ok := token.(string)
				if !ok || len(name) > 256 {
					return errors.New("invalid snapshot key")
				}
				key := strings.ToUpper(strings.ToLower(name))
				if keys[key] {
					return errors.New("duplicate snapshot key")
				}
				keys[key] = true
			}
			if err := visit(depth + 1); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	return visit(0) // Unmarshal below also checks for trailing data.
}

// Missing register fields must not become successful zero-value readings
// during JSON decoding. Keep inventory and report the response as invalid.
func verifyImportedReadings(raw json.RawMessage, disks []model.Disk) {
	var evidence []struct {
		NVMe *struct {
			Critical *uint8  `json:"criticalWarning"`
			Spare    *int    `json:"availableSparePct"`
			Limit    *int    `json:"availableSpareThresholdPct"`
			Used     *int    `json:"percentageUsedPct"`
			Media    *uint64 `json:"mediaErrors"`
			Shutdown *uint64 `json:"unsafeShutdowns"`
		} `json:"nvme"`
		SMART *struct {
			Attributes []struct {
				ID  *uint8  `json:"id"`
				Raw *uint64 `json:"raw"`
			} `json:"attributes"`
		} `json:"smart"`
	}
	if err := json.Unmarshal(raw, &evidence); err != nil || len(evidence) != len(disks) {
		return // The caller already validated the same JSON and field types.
	}
	for i, reading := range evidence {
		valid := disks[i].HealthAvailability != model.HealthAvailable || reading.NVMe != nil || reading.SMART != nil
		if nvme := reading.NVMe; nvme != nil {
			valid = reading.SMART == nil && nvme.Critical != nil && nvme.Spare != nil && nvme.Limit != nil &&
				nvme.Used != nil && nvme.Media != nil && nvme.Shutdown != nil
		}
		if smart := reading.SMART; smart != nil {
			seen := [256]bool{}
			for _, attribute := range smart.Attributes {
				if attribute.ID == nil || *attribute.ID == 0 || attribute.Raw == nil || *attribute.Raw >= 1<<48 || seen[*attribute.ID] {
					valid = false
					break
				}
				seen[*attribute.ID] = true
			}
			valid = valid && len(smart.Attributes) > 0
		}
		if !valid || rules.StorageCoverage(disks[i]) == rules.CoverageInvalid {
			disks[i].NVMe, disks[i].SMART = nil, nil
			disks[i].HealthAvailability = model.HealthInvalidResponse
		}
	}
}

// Imported text becomes terminal output and may be copied from advice. Reject
// controls (including bidi marks) at the input boundary before rendering.
func printableSnapshot(v reflect.Value) bool {
	if v.Type() == reflect.TypeOf(time.Time{}) {
		return true
	}
	switch v.Kind() {
	case reflect.String:
		return strings.IndexFunc(v.String(), func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) == -1
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !printableSnapshot(v.Field(i)) {
				return false
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if !printableSnapshot(v.Index(i)) {
				return false
			}
		}
	case reflect.Pointer:
		return v.IsNil() || printableSnapshot(v.Elem())
	}
	return true
}

func writeFindingsJSON(w io.Writer, snapshot model.Snapshot, findings []rules.Finding) error {
	type coverage struct {
		DeviceID     string `json:"deviceId"`
		Availability string `json:"availability"`
		Source       string `json:"source,omitempty"`
	}
	devices := make([]coverage, 0, len(snapshot.Disks))
	for _, disk := range snapshot.Disks {
		devices = append(devices, coverage{disk.DeviceID, string(rules.StorageCoverage(disk)), disk.HealthSource})
	}
	type findingJSON struct {
		rules.Finding
		Severity string `json:"severity"`
	}
	rows := make([]findingJSON, len(findings))
	for i, f := range findings {
		rows[i] = findingJSON{f, f.Severity.Slug()}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		SchemaVersion      int           `json:"schemaVersion"`
		Severity           string        `json:"severity"`
		IncompleteCoverage bool          `json:"incompleteCoverage"`
		Redacted           bool          `json:"redacted"`
		Devices            []coverage    `json:"devices"`
		Findings           []findingJSON `json:"findings"`
	}{2, rules.Overall(findings).Slug(), rules.HasIncompleteCoverage(snapshot), snapshot.Redacted, devices, rows})
}

type counterDelta struct {
	Counter string `json:"counter"`
	Before  uint64 `json:"before"`
	After   uint64 `json:"after"`
	Change  string `json:"change"`
}

type snapshotComparison struct {
	SchemaVersion int            `json:"schemaVersion"`
	DeviceIndex   uint32         `json:"deviceIndex"`
	Earlier       time.Time      `json:"earlier"`
	Later         time.Time      `json:"later"`
	Source        string         `json:"source"`
	Counters      []counterDelta `json:"counters"`
}

func selectedDisk(s model.Snapshot, id uint32) (model.Disk, error) {
	var selected *model.Disk
	for i := range s.Disks {
		d := &s.Disks[i]
		index, err := strconv.ParseUint(d.DeviceID, 10, 32)
		if err != nil || uint32(index) != id {
			continue
		}
		if selected != nil {
			return model.Disk{}, errors.New("device index is ambiguous")
		}
		selected = d
	}
	if selected == nil {
		return model.Disk{}, errors.New("device index is absent from the snapshot")
	}
	coverage := rules.StorageCoverage(*selected)
	if coverage != rules.CoverageVerified && coverage != rules.CoveragePartial {
		return model.Disk{}, errors.New("direct readings are unavailable or outdated")
	}
	return *selected, nil
}

func compareSnapshots(previous, current model.Snapshot, id uint32) (snapshotComparison, error) {
	if previous.Redacted || current.Redacted || previous.Time.IsZero() || !current.Time.After(previous.Time) {
		return snapshotComparison{}, errors.New("comparison requires two unredacted snapshots in chronological order")
	}
	before, err := selectedDisk(previous, id)
	if err != nil {
		return snapshotComparison{}, fmt.Errorf("previous snapshot: %w", err)
	}
	after, err := selectedDisk(current, id)
	if err != nil {
		return snapshotComparison{}, fmt.Errorf("current snapshot: %w", err)
	}
	if before.Model != after.Model || before.Model == "" || before.SizeBytes != after.SizeBytes || before.SizeBytes == 0 ||
		before.BusType != after.BusType || before.BusType == "" || before.MediaType != after.MediaType ||
		before.HealthSource != after.HealthSource {
		return snapshotComparison{}, errors.New("device metadata or acquisition sources differ")
	}
	comparison := snapshotComparison{SchemaVersion: 1, DeviceIndex: id, Earlier: previous.Time, Later: current.Time}
	add := func(counter string, old, now uint64) {
		change := "unchanged"
		if now > old {
			change = "increased"
		} else if now < old {
			change = "decreased"
		}
		comparison.Counters = append(comparison.Counters, counterDelta{counter, old, now, change})
	}
	switch {
	case before.NVMe != nil && after.NVMe != nil && before.SMART == nil && after.SMART == nil:
		comparison.Source = "nvme"
		if before.HealthSource != "" && before.HealthSource != comparison.Source {
			return snapshotComparison{}, errors.New("contradictory NVMe source")
		}
		for _, counter := range []struct {
			name        string
			before, now uint64
		}{
			{"mediaErrors", before.NVMe.MediaErrors, after.NVMe.MediaErrors},
			{"unsafeShutdowns", before.NVMe.UnsafeShutdowns, after.NVMe.UnsafeShutdowns},
			{"percentageUsedPct", uint64(before.NVMe.PercentageUsedPct), uint64(after.NVMe.PercentageUsedPct)},
		} {
			if counter.before == ^uint64(0) || counter.now == ^uint64(0) ||
				(counter.name == "percentageUsedPct" && (counter.before >= 255 || counter.now >= 255)) ||
				counterSaturated(before.NVMe, counter.name) || counterSaturated(after.NVMe, counter.name) {
				continue
			}
			add(counter.name, counter.before, counter.now)
		}
	case before.SMART != nil && after.SMART != nil && before.NVMe == nil && after.NVMe == nil:
		comparison.Source = "ata_smart_raw"
		if before.HealthSource != "" && before.HealthSource != "ata_smart" && before.HealthSource != "sat_smart" {
			return snapshotComparison{}, errors.New("contradictory ATA SMART source")
		}
		for _, attribute := range []uint8{model.SMARTReallocatedSectors, model.SMARTPendingSectors, model.SMARTOfflineUncorrect, model.SMARTCRCErrors} {
			old, oldOK := uniqueSMARTCounter(before.SMART, attribute)
			now, nowOK := uniqueSMARTCounter(after.SMART, attribute)
			if oldOK && nowOK {
				add(fmt.Sprintf("attribute%d", attribute), old, now)
			}
		}
	}
	if len(comparison.Counters) == 0 {
		return snapshotComparison{}, errors.New("no comparable counters in both snapshots")
	}
	return comparison, nil
}

func uniqueSMARTCounter(s *model.SMARTData, id uint8) (uint64, bool) {
	var value uint64
	found := false
	for _, attribute := range s.Attributes {
		if attribute.ID == id {
			if found || attribute.Raw >= 1<<48 {
				return 0, false
			}
			value, found = attribute.Raw, true
		}
	}
	return value, found
}

func counterSaturated(health *model.NVMeHealth, counter string) bool {
	for _, name := range health.SaturatedCounters {
		if name == counter {
			return true
		}
	}
	return false
}

func runComparison(previousPath, currentPath, device string, asJSON bool, l i18n.Lingua, out, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(stderr, "diskseer:", err)
		return 3
	}
	id, err := strconv.ParseUint(device, 10, 32)
	if err != nil {
		return fail(errors.New("--same-device must be an unsigned numeric device index"))
	}
	previous, err := readSnapshot(previousPath)
	if err != nil {
		return fail(err)
	}
	current, err := readSnapshot(currentPath)
	if err != nil {
		return fail(err)
	}
	comparison, err := compareSnapshots(previous, current, uint32(id))
	if err != nil {
		return fail(err)
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(comparison); err != nil {
			return fail(err)
		}
		return 0
	}
	fmt.Fprintln(out, l.F("Counter comparison · device %d · %s", "Confronto contatori · dispositivo %d · %s", comparison.DeviceIndex, comparison.Source))
	fmt.Fprintf(out, "%s → %s\n", comparison.Earlier.Format(time.RFC3339), comparison.Later.Format(time.RFC3339))
	changes := map[string]string{
		"increased": l.S("increased", "aumentato"), "decreased": l.S("decreased", "diminuito"), "unchanged": l.S("unchanged", "invariato"),
	}
	for _, counter := range comparison.Counters {
		fmt.Fprintf(out, "  %-21s %d → %d (%s)\n", counter.Counter, counter.Before, counter.After, changes[counter.Change])
	}
	fmt.Fprintln(out, l.S("Check any increase against the device evidence. A lower reading may reflect a reset or a changed value.",
		"Verifica gli aumenti con le evidenze del dispositivo. Una lettura inferiore può indicare un azzeramento o un valore variato."))
	return 0
}
