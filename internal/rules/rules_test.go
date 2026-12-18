package rules

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shad272/diskseer/internal/collect"
	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
)

func esegui(s model.Snapshot) []Finding { return Run(s, i18n.IT) }

func loadSnapshot(t testing.TB, path string) model.Snapshot {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s model.Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	collect.Normalize(&s)
	return s
}

func findByTitle(fs []Finding, substring string) *Finding {
	for i := range fs {
		if strings.Contains(fs[i].Title, substring) {
			return &fs[i]
		}
	}
	return nil
}

func findByEvidence(fs []Finding, key string) *Finding {
	for i := range fs {
		if _, ok := fs[i].Evidence[key]; ok {
			return &fs[i]
		}
	}
	return nil
}

func TestSnapshotReale(t *testing.T) {
	s := loadSnapshot(t, "../../testdata/snapshot-admin-raw.json")
	fs := esegui(s)
	if f := findByTitle(fs, "2.2 GiB liberi"); f == nil || f.Severity != SevCritical {
		t.Fatalf("spazio critico su C: %v", f)
	}
	if f := findByTitle(fs, "File system exFAT"); f == nil || f.Severity != SevWarn {
		t.Fatalf("avviso filesystem exFAT: %v", f)
	}
	if f := findByTitle(fs, "Picco di temperatura"); f == nil || f.Observation != ObservationHistorical {
		t.Fatalf("picco storico su NVMe: %v", f)
	}
	if f := findByTitle(fs, "disco meccanico"); f != nil {
		t.Fatalf("falso positivo disco di sistema: %v", f)
	}
	if got := Overall(fs); got != SevCritical {
		t.Fatalf("esito %v, atteso CRITICO", got)
	}
}

func u64(v uint64) *uint64 { return &v }

func TestWindowsUncorrectedErrors(t *testing.T) {
	for _, tc := range []struct {
		name        string
		read, write *uint64
		want        bool
	}{
		{name: "assente"},
		{name: "zero", read: u64(0)},
		{name: "positivo", read: u64(3), want: true},
		{name: "estremo", read: u64(math.MaxUint64), write: u64(1), want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := model.Snapshot{Elevated: true, Disks: []model.Disk{{
				Model: "HDD", MediaType: "HDD", ReadErrorsUncorr: tc.read, WriteErrUncorr: tc.write,
			}}}
			f := findByEvidence(esegui(s), "readErrorsUncorrected")
			if (f != nil) != tc.want {
				t.Fatalf("risultato inatteso: %v", f)
			}
			if f != nil && (f.Severity != SevWarn || f.Observation != ObservationHistorical || f.Source != SourceWindows) {
				t.Fatalf("metadati errati: %+v", f)
			}
		})
	}
}

func TestFilesystemFindingsRequireCurrentVolumeVerification(t *testing.T) {
	for _, tc := range []struct {
		name, fs, letter, health, status, readError string
		want                                        Severity
		confidence                                  Confidence
	}{
		{"controllo manuale", "NTFS", "E", "Warning", "Scan Needed", "", SevWarn, ConfidenceHigh},
		{"riparazione mirata NTFS", "NTFS", "f", "Warning", "Spot Fix Needed", "", SevWarn, ConfidenceHigh},
		{"riparazione completa", "exFAT", "E", "Warning", "Full Repair Needed", "", SevCritical, ConfidenceHigh},
		{"lettera non valida", "NTFS", "EE", "Warning", "Full Repair Needed", "", SevCritical, ConfidenceHigh},
		{"stato solo in HealthStatus", "exFAT", "E", "Full Repair Needed", "", "", SevCritical, ConfidenceHigh},
		{"stati discordanti", "NTFS", "E", "Healthy", "OK, Full Repair Needed", "", SevCritical, ConfidenceLimited},
		{"stati multipli", "NTFS", "E", "Warning", "Scan Needed, full repair needed, In Service", "", SevCritical, ConfidenceLimited},
		{"lettura precedente", "exFAT", "E", "Warning", "Full Repair Needed", "unavailable", SevCritical, ConfidenceLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := model.Snapshot{Volumes: []model.Volume{{
				FileSystem: tc.fs, DriveLetter: tc.letter, HealthStatus: tc.health, OperationalStatus: tc.status,
				ReadError: tc.readError, SizeBytes: 1000, FreeBytes: 1,
			}}}
			f := findByEvidence(esegui(s), "fileSystem")
			if f == nil || f.Severity != tc.want || f.Confidence != tc.confidence {
				t.Fatalf("atteso %v, ottenuto %v", tc.want, f)
			}
			if strings.Contains(f.Action, "chkdsk") || strings.Contains(f.Action, "/scan") {
				t.Fatalf("comando inappropriato: %s", f.Action)
			}
			if tc.readError != "" {
				if f.Observation != ObservationStale || !strings.Contains(f.Action, "Ripeti la scansione") || findByEvidence(esegui(s), "freeBytes") != nil {
					t.Fatalf("lettura precedente usata come indicazione attuale: %+v", f)
				}
			} else if !strings.HasPrefix(f.Action, "Copia i dati importanti") || !strings.Contains(f.Action, "punto di montaggio attuale") {
				t.Fatalf("backup o verifica destinazione assenti: %s", f.Action)
			}
		})
	}
}

func TestStorageCoverage(t *testing.T) {
	for _, tc := range []struct {
		name string
		disk model.Disk
		want Coverage
	}{
		{"Windows healthy only", model.Disk{HealthStatus: "Healthy"}, CoverageUnverified},
		{"empty SATA reply", model.Disk{HealthAvailability: model.HealthAvailable, SMART: &model.SMARTData{}}, CoverageUnverified},
		{"USB bridge", model.Disk{BusType: "USB", HealthAvailability: model.HealthUnsupported}, CoverageUnsupported},
		{"denied", model.Disk{HealthAvailability: model.HealthAccessDenied}, CoverageDenied},
		{"temporary device error", model.Disk{HealthAvailability: model.HealthTemporaryError}, CoverageTemporary},
		{"failed refresh keeps typed status", model.Disk{ReadError: "temporary_error", HealthAvailability: model.HealthTemporaryError}, CoverageTemporary},
		{"invalid collector response", model.Disk{HealthAvailability: model.HealthInvalidResponse}, CoverageInvalid},
		{"stale snapshot", model.Disk{ReadError: "refresh", NVMe: &model.NVMeHealth{AvailableSparePct: 100}}, CoverageStale},
		{"legacy empty NVMe object", model.Disk{NVMe: &model.NVMeHealth{}}, CoveragePartial},
		{"empty NVMe payload presented as available", model.Disk{HealthAvailability: model.HealthAvailable, NVMe: &model.NVMeHealth{}}, CoveragePartial},
		{"valid NVMe", model.Disk{NVMe: &model.NVMeHealth{AvailableSparePct: 100, AvailableSpareThreshPct: 10}}, CoverageVerified},
		{"contradiction", model.Disk{NVMe: &model.NVMeHealth{AvailableSparePct: 0, AvailableSpareThreshPct: 10}}, CoveragePartial},
		{"unknown warning bits", model.Disk{NVMe: &model.NVMeHealth{CriticalWarning: 0x40}}, CoveragePartial},
		{"out of range", model.Disk{NVMe: &model.NVMeHealth{AvailableSparePct: 101}}, CoverageInvalid},
		{"conflicting direct protocols", model.Disk{NVMe: &model.NVMeHealth{AvailableSparePct: 100}, SMART: &model.SMARTData{}}, CoverageInvalid},
		{"conflicting declared protocol", model.Disk{HealthSource: "ata_smart", NVMe: &model.NVMeHealth{AvailableSparePct: 100}}, CoverageInvalid},
		{"duplicate HDD attributes", ataDisk("HDD", model.SMARTAttribute{ID: 5}, model.SMARTAttribute{ID: 197}, model.SMARTAttribute{ID: 197}, model.SMARTAttribute{ID: 198}), CoverageInvalid},
		{"malformed NVMe saturation", model.Disk{NVMe: &model.NVMeHealth{AvailableSparePct: 100, MediaErrors: 5, SaturatedCounters: []string{"mediaErrors"}}}, CoverageInvalid},
		{"partial HDD", ataDisk("HDD", model.SMARTAttribute{ID: 197}), CoveragePartial},
		{"full conventional HDD", ataDisk("HDD", model.SMARTAttribute{ID: 5}, model.SMARTAttribute{ID: 197}, model.SMARTAttribute{ID: 198}), CoverageVerified},
		{"SSD vendor-specific attributes", ataDisk("SSD", model.SMARTAttribute{ID: 5}, model.SMARTAttribute{ID: 197}, model.SMARTAttribute{ID: 198}), CoveragePartial},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.disk.DeviceID, tc.disk.Model = "2", tc.name
			s := model.Snapshot{Disks: []model.Disk{tc.disk}}
			if got := StorageCoverage(tc.disk); got != tc.want {
				t.Fatalf("atteso %s, ottenuto %s", tc.want, got)
			}
			if HasIncompleteCoverage(s) != (tc.want != CoverageVerified) {
				t.Fatal("copertura complessiva incoerente")
			}
			coverage := findByEvidence(esegui(s), "coverage")
			if tc.want != CoverageVerified && tc.want != CoverageStale && (coverage == nil || coverage.DeviceIndex == nil || *coverage.DeviceIndex != 2) {
				t.Fatalf("segnalazione con copertura e ID disco attesa: %+v", coverage)
			}
		})
	}
}

func TestVolumeVerificationContributesToCoverage(t *testing.T) {
	s := model.Snapshot{Disks: []model.Disk{{NVMe: &model.NVMeHealth{AvailableSparePct: 100}}}, Volumes: []model.Volume{{SizeBytes: 1000, FreeBytes: 500}}}
	if !HasIncompleteCoverage(s) {
		t.Fatal("stato del filesystem assente scambiato per verifica riuscita")
	}
	s.Volumes[0].HealthStatus = "Warning"
	if HasIncompleteCoverage(s) {
		t.Fatal("uno stato di degrado letto è disponibile")
	}
}

func TestConflictingDirectReadingsCannotHideWindowsEvidence(t *testing.T) {
	for _, d := range []model.Disk{
		{HealthAvailability: model.HealthAccessDenied, NVMe: &model.NVMeHealth{MediaErrors: 10, CriticalWarning: 4}},
		{NVMe: &model.NVMeHealth{MediaErrors: 10}, SMART: &model.SMARTData{}},
		{NVMe: &model.NVMeHealth{MediaErrors: 10, SaturatedCounters: []string{"mediaErrors"}}},
		ataDisk("HDD", model.SMARTAttribute{ID: 197, Raw: 4}, model.SMARTAttribute{ID: 197, Raw: 0}),
	} {
		d.ReadErrorsUncorr = u64(5)
		fs := esegui(model.Snapshot{Disks: []model.Disk{d}})
		if findByEvidence(fs, "readErrorsUncorrected") == nil || findByEvidence(fs, "mediaErrors") != nil ||
			findByEvidence(fs, "criticalWarning") != nil || findByEvidence(fs, "attribute197") != nil {
			t.Errorf("lettura diretta incoerente ha alterato la diagnosi: %+v", fs)
		}
	}
}

func TestRegoleNVMe(t *testing.T) {
	disk := func(h model.NVMeHealth) model.Snapshot {
		return model.Snapshot{Elevated: true, Disks: []model.Disk{{
			Model: "NVME", MediaType: "SSD", BusType: "NVMe", NVMe: &h,
		}}}
	}
	t.Run("errori di integrità storici", func(t *testing.T) {
		f := findByEvidence(esegui(disk(model.NVMeHealth{MediaErrors: math.MaxUint64})), "mediaErrors")
		if f == nil || f.Severity != SevWarn || f.Observation != ObservationHistorical {
			t.Fatalf("atteso avviso storico, ottenuto %+v", f)
		}
		if f := findByEvidence(esegui(disk(model.NVMeHealth{})), "mediaErrors"); f != nil {
			t.Fatalf("falso positivo: %v", f)
		}
	})
	t.Run("contatore saturato è un limite inferiore", func(t *testing.T) {
		h := model.NVMeHealth{MediaErrors: math.MaxUint64, SaturatedCounters: []string{"mediaErrors"}}
		f := findByEvidence(esegui(disk(h)), "mediaErrors")
		if f == nil || f.Evidence["mediaErrors"] != ">18446744073709551615" || strings.Contains(f.Title, "18446744073709551615") {
			t.Fatalf("contatore saturo riportato come valore esatto: %+v", f)
		}
	})
	t.Run("allarme corrente sola lettura", func(t *testing.T) {
		f := findByTitle(esegui(disk(model.NVMeHealth{CriticalWarning: 0x08})), "sola lettura")
		if f == nil || f.Severity != SevCritical || f.Observation != ObservationCurrent {
			t.Fatalf("atteso critico corrente, ottenuto %+v", f)
		}
	})
	t.Run("bit allarme e soglia del dispositivo hanno precedenza", func(t *testing.T) {
		base := model.NVMeHealth{AvailableSparePct: 0, AvailableSpareThreshPct: 10}
		f := findByEvidence(esegui(disk(base)), "availableSpare")
		if f == nil || f.Confidence != ConfidenceLimited {
			t.Fatalf("attesa lettura incoerente che conservi lo zero: %+v", f)
		}
		base.CriticalWarning = 1
		fs := esegui(disk(base))
		if f := findByEvidence(fs, "criticalWarning"); f == nil || f.Severity != SevCritical || findByEvidence(fs, "availableSpare") != nil {
			t.Fatalf("allarme sotto soglia duplicato o mancante: %+v", fs)
		}
		base.CriticalWarning, base.AvailableSparePct = 0, 15
		if f := findByEvidence(esegui(disk(base)), "availableSpare"); f != nil {
			t.Fatalf("falso allarme sopra soglia del dispositivo: %v", f)
		}
		base.CriticalWarning = 1
		if f := findByEvidence(esegui(disk(base)), "availableSpare"); f == nil || f.Confidence != ConfidenceLimited || f.Severity != SevWarn {
			t.Fatalf("allarme non corroborato presentato con certezza: %+v", f)
		}
	})
	t.Run("la resistenza stimata non genera scadenze", func(t *testing.T) {
		for _, used := range []int{1, 60, 99} {
			fs := esegui(disk(model.NVMeHealth{PercentageUsedPct: used, PowerOnHours: math.MaxUint64}))
			if f := findByEvidence(fs, "percentageUsed"); f != nil {
				t.Fatalf("allarme sotto la stima nominale: %v", f)
			}
		}
		f := findByEvidence(esegui(disk(model.NVMeHealth{PercentageUsedPct: 255})), "percentageUsed")
		if f == nil || f.Severity != SevWarn || !strings.Contains(f.Title, "almeno") {
			t.Fatalf("attesa stima sopra il 100%%, ottenuto %+v", f)
		}
	})
	t.Run("le durate termiche sono dati storici", func(t *testing.T) {
		f := findByEvidence(esegui(disk(model.NVMeHealth{WarningTempTimeMin: 45, CriticalTempTimeMin: 6})), "warningTempTimeMinutes")
		if f == nil || f.Observation != ObservationHistorical || f.Evidence["criticalTempTimeMinutes"] != "6" {
			t.Fatalf("attese entrambe le durate termiche, ottenuto %+v", f)
		}
	})
	t.Run("spegnimenti e stato del filesystem sono indipendenti", func(t *testing.T) {
		s := disk(model.NVMeHealth{PowerCycles: 10, UnsafeShutdowns: 15})
		s.Volumes = []model.Volume{{DriveLetter: "E", FileSystem: "exFAT", HealthStatus: "Warning", OperationalStatus: "Full Repair Needed"}}
		fs := esegui(s)
		f := findByEvidence(fs, "unsafeShutdowns")
		if f == nil || f.Observation != ObservationHistorical || strings.Contains(f.Detail, "E:") || findByEvidence(fs, "fileSystem") == nil {
			t.Fatalf("attesi due risultati indipendenti: %+v", fs)
		}
	})
}

func ataDisk(kind string, attrs ...model.SMARTAttribute) model.Disk {
	return model.Disk{DeviceID: "0", Model: "ATA", MediaType: kind, BusType: "SATA", SMART: &model.SMARTData{Attributes: attrs}}
}

func TestRegoleSMART(t *testing.T) {
	for _, tc := range []struct {
		id          uint8
		count       uint64
		evidence    string
		severity    Severity
		observation Observation
	}{
		{197, 8, "attribute197", SevCritical, ObservationCurrent},
		{198, 2, "attribute198", SevWarn, ObservationHistorical},
		{5, 120, "attribute5", SevWarn, ObservationHistorical},
		{199, 1, "attribute199", SevInfo, ObservationHistorical},
		{199, 10000, "attribute199", SevInfo, ObservationHistorical},
	} {
		s := model.Snapshot{Disks: []model.Disk{ataDisk("HDD", model.SMARTAttribute{ID: tc.id, Raw: tc.count})}}
		f := findByEvidence(esegui(s), tc.evidence)
		if f == nil || f.Severity != tc.severity || f.Observation != tc.observation || f.Confidence != ConfidenceLimited || f.Source != SourceATA {
			t.Fatalf("attributo %d: ottenuto %+v", tc.id, f)
		}
		if tc.id == 199 && (f.Area != "Collegamento" || !strings.Contains(f.Action, "Se aumenta")) {
			t.Fatalf("l'azione CRC non dipende dall'andamento del contatore: %s", f.Action)
		}
	}

	t.Run("unità sane senza falsi avvisi", func(t *testing.T) {
		s := model.Snapshot{Disks: []model.Disk{ataDisk("HDD",
			model.SMARTAttribute{ID: 5}, model.SMARTAttribute{ID: 197}, model.SMARTAttribute{ID: 198}, model.SMARTAttribute{ID: 199},
		)}}
		if fs := esegui(s); len(fs) != 0 {
			t.Fatalf("falso positivo: %+v", fs)
		}
	})
	t.Run("significati ATA non estesi agli SSD", func(t *testing.T) {
		s := model.Snapshot{Disks: []model.Disk{ataDisk("SSD",
			model.SMARTAttribute{ID: 5, Raw: 50},
			model.SMARTAttribute{ID: 174, Raw: 32},
			model.SMARTAttribute{ID: 188, Raw: 0x000900050003},
			model.SMARTAttribute{ID: 197, Raw: 50},
		)}}
		if fs := esegui(s); Overall(fs) >= SevWarn {
			t.Fatalf("falso allarme da attributi del produttore: %+v", fs)
		}
	})
	t.Run("la lettura diretta parziale non silenzia errori Windows", func(t *testing.T) {
		d := ataDisk("HDD", model.SMARTAttribute{ID: 199, Raw: 4})
		d.ReadErrorsUncorr = u64(9)
		s := model.Snapshot{Disks: []model.Disk{d}}
		if f := findByEvidence(esegui(s), "readErrorsUncorrected"); f == nil {
			t.Fatal("errori Windows silenziati dalla sola lettura CRC")
		}
		s.Disks[0].SMART.Attributes = append(s.Disks[0].SMART.Attributes, model.SMARTAttribute{ID: 197, Raw: 2})
		fs := esegui(s)
		if findByEvidence(fs, "attribute197") == nil || findByEvidence(fs, "readErrorsUncorrected") != nil {
			t.Fatalf("attesa evidenza specifica di errori di lettura: %+v", fs)
		}
	})
}

func TestSnapshotSATAReale(t *testing.T) {
	s := loadSnapshot(t, "../../testdata/snapshot-smart.json")
	fs := esegui(s)
	for _, key := range []string{"attribute5", "attribute197", "attribute198", "attribute10"} {
		if f := findByEvidence(fs, key); f != nil {
			t.Errorf("falso positivo su disco sano: %v", f)
		}
	}
	if f := findByEvidence(fs, "attribute199"); f == nil || f.Severity != SevInfo {
		t.Errorf("atteso un solo errore storico informativo, ottenuto %v", f)
	}
}

func TestSnapshotCompleto(t *testing.T) {
	s := loadSnapshot(t, "../../testdata/snapshot-completo.json")
	fs := esegui(s)
	for _, d := range s.Disks {
		if d.SMART == nil && d.NVMe == nil {
			t.Errorf("%s [%s]: nessuna lettura diretta", d.Model, d.BusType)
		}
	}
	visti := map[string]bool{}
	for _, f := range fs {
		if f.Action == "" || f.Detail == "" {
			t.Errorf("segnalazione incompleta: %v", f)
		}
		if strings.HasPrefix(f.Title, "1 ") {
			for _, plurale := range []string{"errori", "settori", "minuti", "comandi", "tentativi", "cicli"} {
				if strings.Contains(f.Title, "1 "+plurale) {
					t.Errorf("accordo sbagliato: %s", f.Title)
				}
			}
		}
		key := f.Target + "|" + f.Title
		if visti[key] {
			t.Errorf("segnalazione duplicata: %s", key)
		}
		visti[key] = true
	}
}

func TestRunDeterministicWithManyDisks(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	s := model.Snapshot{Time: now, System: model.System{LastBoot: now.Add(-15 * 24 * time.Hour)}, Disks: make([]model.Disk, 256)}
	first, second := esegui(s), esegui(s)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("lo stesso snapshot produce segnalazioni diverse")
	}
	if f := findByEvidence(first, "lastBoot"); f == nil || !strings.Contains(f.Title, "15 giorni") {
		t.Fatalf("uptime non calcolato dalla data dello snapshot: %v", f)
	}
	if got := len(first); got != len(s.Disks)+1 {
		t.Fatalf("attese %d segnalazioni indipendenti, ottenute %d", len(s.Disks)+1, got)
	}
}
