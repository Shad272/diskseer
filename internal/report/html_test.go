package report

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
)

func TestWriteHTMLLangCreatesInteractiveStandaloneGUI(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshot-completo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap model.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	findings := rules.Run(snap, i18n.IT)
	path := filepath.Join(t.TempDir(), "report.html")
	if err := WriteHTMLLang(path, i18n.IT, snap, findings, HTMLOptions{Customer: "Cliente Test", Imported: true}); err != nil {
		t.Fatal(err)
	}

	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	for _, want := range []string{
		`<html lang="it"`, `Diskseer`, `data-filter="critical"`,
		`id="theme"`, `Cliente Test`, `@media print`, `Snapshot importato`,
		`id="finding-search"`, `id="devices"`, `Evidenze diagnostiche`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("report does not contain %q", want)
		}
	}
	if strings.Contains(html, "https://") || strings.Contains(html, "http://") {
		t.Error("standalone report unexpectedly references a remote resource")
	}
}

func TestDashboardCSPMatchesRenderedAssetsAndEscapesSnapshotText(t *testing.T) {
	untrusted := `</script><script>window.injected = true</script><img src=x onerror=alert(1)>`
	snap := model.Snapshot{
		Time:  time.Date(2026, 12, 9, 10, 15, 45, 0, time.FixedZone("CET", 3600)),
		Disks: []model.Disk{{Model: untrusted}},
	}
	fs := []rules.Finding{{
		Title: untrusted, Action: untrusted,
		Evidence: map[string]string{"label": untrusted},
	}}
	path := filepath.Join(t.TempDir(), "live.html")
	if err := WriteHTMLLive(path, i18n.EN, snap, fs, HTMLOptions{Customer: untrusted}, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	output := string(raw)
	if strings.Contains(output, untrusted) || !strings.Contains(output, "&lt;/script&gt;") {
		t.Error("snapshot data was not emitted as escaped HTML text")
	}
	for _, want := range []string{`data-refresh-seconds="3"`, `id="live-monitor"`, `id="live-status" role="status"`, `2026-12-09T10:15:45+01:00`} {
		if !strings.Contains(html.UnescapeString(output), want) {
			t.Errorf("live output is missing %q", want)
		}
	}
	policy := regexp.MustCompile(`http-equiv="Content-Security-Policy" content="([^"]+)"`).FindStringSubmatch(output)
	if len(policy) != 2 {
		t.Fatal("missing CSP")
	}
	for _, tc := range []struct{ tag, directive string }{{"style", "style-src"}, {"script", "script-src"}} {
		embedded := regexp.MustCompile("(?s)<"+tc.tag+">(.*?)</"+tc.tag+">").FindAllStringSubmatch(output, -1)
		if len(embedded) != 1 {
			t.Fatalf("expected one embedded %s element, got %d", tc.tag, len(embedded))
		}
		if !strings.Contains(html.UnescapeString(policy[1]), tc.directive+" '"+cspHash(embedded[0][1])+"'") {
			t.Errorf("CSP does not authorize the rendered %s", tc.tag)
		}
	}
}

func TestDashboardKeepsCoverageAndSeverityIndependent(t *testing.T) {
	snap := model.Snapshot{Disks: []model.Disk{
		{Model: "USB bridge", HealthAvailability: model.HealthUnsupported, HealthStatus: "Healthy"},
		{Model: "SATA HDD", BusType: "SATA", MediaType: "HDD", SMART: &model.SMARTData{Attributes: []model.SMARTAttribute{
			{ID: model.SMARTReallocatedSectors}, {ID: model.SMARTPendingSectors}, {ID: model.SMARTOfflineUncorrect},
		}}},
	}}
	fs := rules.Run(snap, i18n.EN)
	view := dashboardView(i18n.EN, snap, fs, HTMLOptions{}, 0)
	if view.Verified != 1 || !view.StorageIncomplete || !view.Incomplete {
		t.Errorf("unexpected coverage: verified %d, storage incomplete %v, incomplete %v",
			view.Verified, view.StorageIncomplete, view.Incomplete)
	}
	if view.Verdict != view.T.Inconclusive || view.Disks[0].Coverage != rules.CoverageUnsupported.Label(i18n.EN) {
		t.Errorf("unverified device had an incorrect result: %q, %q", view.Verdict, view.Disks[0].Coverage)
	}
	inaccessible := volumeView(i18n.EN, model.Volume{DriveLetter: "Z", SizeBytes: 1024})
	if !inaccessible.HasCapacity || inaccessible.Percent != "0.0%" {
		t.Errorf("zero free space must remain a valid measurement: %+v", inaccessible)
	}
	unknown := volumeView(i18n.EN, model.Volume{DriveLetter: "Z"})
	if unknown.HasCapacity || unknown.LowSpace {
		t.Errorf("unknown capacity was interpreted as full: %+v", unknown)
	}
}

func TestDashboardNVMeSentinelsDoNotBecomeMeasurements(t *testing.T) {
	health := &model.NVMeHealth{
		PercentageUsedPct: 255, MediaErrors: ^uint64(0), DataUnitsWritten: ^uint64(0),
		SaturatedCounters: []string{"mediaErrors", "dataUnitsWritten"},
	}
	snap := model.Snapshot{Disks: []model.Disk{{NVMe: health}}}
	view := dashboardView(i18n.EN, snap, nil, HTMLOptions{}, 0)
	device := view.Disks[0]
	if device.Written != "Exceeds 64-bit range" || device.Wear != "≥255%" {
		t.Fatalf("sentinels shown as measurements: written %q, wear %q", device.Written, device.Wear)
	}
	rows := make(map[string]string)
	for _, row := range device.NVMe {
		rows[row.Name] = row.Value
	}
	if rows["Data units read"] != "Not reported" || rows["Media and integrity errors"] != "Exceeds 64-bit range" {
		t.Errorf("unavailable or saturated value was displayed as exact: %v", rows)
	}
	health.SaturatedCounters = nil
	health.DataUnitsWritten = 0
	view = dashboardView(i18n.EN, snap, nil, HTMLOptions{}, 0)
	if view.Disks[0].Written != "Not reported" {
		t.Errorf("unreported writes display as %q", view.Disks[0].Written)
	}
	health.DataUnitsWritten = 1
	view = dashboardView(i18n.EN, snap, nil, HTMLOptions{}, 0)
	if view.Disks[0].Written != "<0.01 TB" {
		t.Errorf("small positive write counter displays as %q", view.Disks[0].Written)
	}
}

func TestDashboardPriorityActionNamesAffectedVolume(t *testing.T) {
	snap := model.Snapshot{Volumes: []model.Volume{
		{DriveLetter: "E", FileSystem: "NTFS", SizeBytes: 100 << 30, FreeBytes: 1 << 30, HealthStatus: "Healthy"},
		{DriveLetter: "C", FileSystem: "NTFS", SizeBytes: 100 << 30, FreeBytes: 40 << 30, HealthStatus: "Healthy"},
	}}
	for _, l := range []i18n.Lingua{i18n.IT, i18n.EN} {
		path := filepath.Join(t.TempDir(), "report.html")
		if err := WriteHTMLLang(path, l, snap, rules.Run(snap, l), HTMLOptions{}); err != nil {
			t.Fatal(err)
		}
		output, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		card := regexp.MustCompile(`(?s)<div class="priority critical">\s*<div class="priority-context">(.+?)</div>`).FindSubmatch(output)
		if len(card) != 2 || !strings.Contains(string(card[1]), "E:") || strings.Contains(string(card[1]), "C:") {
			t.Errorf("priority card must identify the volume with low space, got %q", card)
		}
	}
}

func TestDashboardDistinguishesPreviousReadings(t *testing.T) {
	snap := model.Snapshot{
		Disks: []model.Disk{{Model: "Fixture", HealthAvailability: model.HealthStale}},
		Volumes: []model.Volume{
			{DriveLetter: "E", SizeBytes: 100 << 30, FreeBytes: 1 << 30, ReadError: "unavailable"},
		},
	}
	stale := rules.Finding{Severity: rules.SevCritical, Observation: rules.ObservationStale, Title: "Earlier result", Action: "Repeat"}
	fresh := rules.Finding{Severity: rules.SevCritical, Observation: rules.ObservationCurrent, Title: "New result", Action: "Verify"}
	view := dashboardView(i18n.EN, snap, []rules.Finding{stale}, HTMLOptions{}, 2)
	if !view.Incomplete || view.Verified != 0 || !view.Disks[0].Stale || !view.Volumes[0].Stale ||
		view.StaleDriveSummary == "" || !strings.Contains(view.Summary, "previous readings") || !view.Priorities[0].Stale {
		t.Errorf("previous readings need explicit coverage and findings context, got %+v", view.Priorities)
	}
	view = dashboardView(i18n.EN, snap, []rules.Finding{stale, fresh}, HTMLOptions{}, 2)
	if view.Priorities[0].Title != fresh.Title {
		t.Errorf("current reading of same severity should come first, got %q", view.Priorities[0].Title)
	}
}

func BenchmarkWriteHTML(b *testing.B) {
	snap := model.Snapshot{System: model.System{Manufacturer: "Test", Model: "PC"}}
	findings := rules.Run(snap, i18n.EN)
	dir := b.TempDir()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := WriteHTML(filepath.Join(dir, "report.html"), snap, findings, HTMLOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}

// I filtri per gravità nascondono i verdetti impostando l'attributo hidden.
// Funziona solo se il foglio di stile del referto lo dichiara esplicitamente.
//
// Il browser ha una regola predefinita "[hidden] { display: none }", ma le
// regole scritte dentro la pagina battono sempre quelle predefinite: con un
// ".finding { display: grid }" fra i propri stili, l'attributo viene impostato
// e non produce alcun effetto. È il difetto peggiore da diagnosticare a
// occhio, perché non dà errori: i pulsanti si illuminano, il codice gira, e
// non succede niente.
func TestIFiltriNascondonoDavveroIVerdetti(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshot-completo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap model.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.html")
	if err := WriteHTMLLang(path, i18n.EN, snap, rules.Run(snap, i18n.EN), HTMLOptions{}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)

	if !strings.Contains(html, `data-severity=`) {
		t.Error("i verdetti non riportano la propria gravità: il filtro non ha su cosa lavorare")
	}
	if !strings.Contains(html, `data-filter=`) {
		t.Error("i pulsanti di filtro non dichiarano cosa filtrano")
	}

	if !strings.Contains(html, "[hidden] { display: none !important; }") {
		t.Error("report CSS must prevent layouts from overriding an element’s hidden attribute")
	}
}

// La versione stampata sul referto deve essere quella che le viene passata,
// non una costante scritta qui dentro.
//
// Nasce da un errore vero: la versione era scritta in due posti, un
// aggiornamento ne ha toccato uno solo, e il referto ha dichiarato per un
// commit una versione diversa da quella che il programma stampava.
func TestIlRefertoDichiaraLaVersioneRicevuta(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "snapshot-completo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap model.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.html")
	opts := HTMLOptions{Version: "9.9.9-prova"}
	if err := WriteHTMLLang(path, i18n.EN, snap, rules.Run(snap, i18n.EN), opts); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "9.9.9-prova") {
		t.Error("il referto non riporta la versione che gli è stata passata")
	}
}
