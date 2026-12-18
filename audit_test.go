package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/platform"
	"github.com/shad272/diskseer/internal/rules"
	"github.com/shad272/diskseer/internal/settings"
)

func TestImportStructuralLimits(t *testing.T) {
	for _, raw := range []string{
		`{"redacted":true,"Redacted":false}`,
		`{"nested":[{"mediaErrors":9,"media\u0045rrors":0}]}`,
		strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34),
		"[" + strings.Repeat("0,", 4096) + "0]",
		`"` + strings.Repeat("a", 16385) + `"`,
	} {
		if checkJSONStructure([]byte(raw)) == nil {
			t.Fatalf("accepted ambiguous or unbounded input (%d bytes)", len(raw))
		}
	}
}

func TestImportAndRedactIncompleteVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.json")
	const sample = `{"system":{},"disks":[{"healthAvailability":"available"}],"volumes":[{"driveLetter":"D","sizeBytes":32768,"operationalStatus":"OK, Full Repair Needed, PRIVATE","healthStatus":"Scan Needed"}]}`
	if err := os.WriteFile(path, []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Volumes[0].SizeBytes != 0 || s.Disks[0].HealthAvailability != model.HealthInvalidResponse {
		t.Fatalf("incomplete fields accepted")
	}
	s.Volumes[0].ProbeIdentity = "PRIVATE"
	s.Anonimizza()
	v := s.Volumes[0]
	if v.OperationalStatus != "OK, Full Repair Needed" || v.HealthStatus != "Scan Needed" || v.ProbeIdentity != "" {
		t.Fatalf("redaction = %+v", v)
	}
}

func TestExportCannotReplaceInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.html")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if validateReportPath(path, path) == nil || validateReportPath("", path+".exe") == nil {
		t.Fatal("unsafe HTML destination")
	}
	if err := validateReportPath(path, path+".html"); err != nil {
		t.Fatal(err)
	}
}

func TestFindingsJSONContract(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFindingsJSON(&buf, model.Snapshot{}, []rules.Finding{{Severity: rules.SevWarn, Title: "test", SuiLimiti: true}}); err != nil {
		t.Fatal(err)
	}
	var j struct {
		SchemaVersion int
		Findings      []map[string]any
	}
	if err := json.Unmarshal(buf.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if j.SchemaVersion != 2 || len(j.Findings) != 1 || j.Findings[0]["severity"] != "warn" || j.Findings[0]["limitation"] != true || j.Findings[0]["title"] != "test" || strings.Contains(buf.String(), `"Severity"`) {
		t.Fatal(buf.String())
	}
}

func TestSaturatedWearNeverCompared(t *testing.T) {
	at := time.Unix(100, 0)
	s := model.Snapshot{Time: at, Disks: []model.Disk{{DeviceID: "2", Model: "demo", BusType: "NVMe", SizeBytes: 42, HealthSource: "nvme", NVMe: &model.NVMeHealth{AvailableSparePct: 100, PercentageUsedPct: 255}}}}
	later := s.Clona()
	later.Time = at.Add(time.Hour)
	c, err := compareSnapshots(s, later, 2)
	if err != nil || len(c.Counters) != 2 {
		t.Fatalf("counters=%v error=%v", c.Counters, err)
	}
	for _, delta := range c.Counters {
		if delta.Counter == "percentageUsedPct" {
			t.Fatal("saturated value compared")
		}
	}
}

func TestSavedInvalidProfileFallback(t *testing.T) {
	cfg := settings.Config{Terminal: "invalid", Profile: "unknown", Workers: 100, Language: "it"}
	normalizeSavedOptions(&cfg, platform.Capabilities{})
	if cfg.Terminal != "direct" || cfg.Profile != "auto" || cfg.Workers != 0 || cfg.Language != "it" {
		t.Fatalf("saved options = %+v", cfg)
	}
}
