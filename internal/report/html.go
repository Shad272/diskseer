package report

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
	"github.com/shad272/diskseer/internal/safefile"
)

//go:embed report.html.tmpl
var htmlTemplate string

//go:embed dashboard.css
var dashboardCSS string

//go:embed dashboard.js
var dashboardJS string

var parsedHTMLTemplate = template.Must(template.New("report").Parse(htmlTemplate))

// The template embeds only these statically authored resources as trusted code.
// Browsers normalize CRLF in HTML, so the CSP must hash the normalized text.
var dashboardStyle = strings.ReplaceAll(dashboardCSS, "\r\n", "\n")
var dashboardScript = strings.ReplaceAll(dashboardJS, "\r\n", "\n")

var dashboardPolicy = fmt.Sprintf(
	"default-src 'none'; img-src data:; style-src '%s'; script-src '%s'; base-uri 'none'; form-action 'none'",
	cspHash(dashboardStyle), cspHash(dashboardScript),
)

func cspHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

type HTMLOptions struct {
	Technician string
	Contact    string
	Customer   string
	Version    string
	Imported   bool
}

type htmlView struct {
	Logo   template.URL
	Style  template.CSS
	Script template.JS
	Policy string

	Lang, Date, DateTime string
	T                    etichette
	Opts                 HTMLOptions
	RefreshSeconds       int
	System               []htmlDatum
	Verdict, VerdictCSS  string
	Summary              string
	Elevated             bool
	Incomplete           bool
	StorageIncomplete    bool
	Findings             []htmlFinding
	Disks                []htmlDisk
	Volumes              []htmlVolume
	Priorities           []htmlFinding
	Criticals, Warnings  int
	Infos, Verified      int
	StaleDriveSummary    string
}

type htmlDatum struct {
	Name, Value string
}

type htmlFinding struct {
	ID, Severity, CSS, Context, Title string
	Detail, Action                    string
	Stale                             bool
	Evidence, Metadata                []htmlDatum
}

type htmlDisk struct {
	ID, Type, Model, Capacity, Bus string
	Status, StatusCSS, Coverage    string
	Source                         string
	Windows, Temp, Wear, Written   string
	IsSystem                       bool
	Stale                          bool
	Reliability, NVMe              []htmlDatum
	SMART                          []model.SMARTAttribute
}

type htmlVolume struct {
	Name, FS, Capacity, Free, Percent, Status string
	HasCapacity, LowSpace, Stale              bool
	UsedPct                                   string
}

const gibibyte = 1024 * 1024 * 1024

func capacity(bytes uint64) string {
	if bytes == 0 {
		return "—"
	}
	if bytes >= gibibyte*1024 {
		return fmt.Sprintf("%.2f TiB", float64(bytes)/(gibibyte*1024))
	}
	return fmt.Sprintf("%.1f GiB", float64(bytes)/gibibyte)
}

// WriteHTML generates a self-contained offline report.
func WriteHTML(path string, snap model.Snapshot, fs []rules.Finding, opts HTMLOptions) error {
	return WriteHTMLLang(path, i18n.EN, snap, fs, opts)
}

type etichette struct {
	Title, Overview, Findings, Devices, Volumes, System             string
	Skip, Nav, Print, Theme, Customer, Technician, Contact          string
	Result, Critical, Warning, Info, All, NextAction                string
	Search, Filter, NoMatches, NoFindings, Actions                  string
	Evidence, Limits, NoDevices, NoVolumes, Unknown, NoTime         string
	ScanDate, Imported, Live, Pause, Resume, Refresh                string
	LivePaused, LiveReading, PreviousReading, PreviousMeasurements  string
	Coverage, CoverageHint, Complete, Incomplete, NoCoverage        string
	NoAdmin, NoAdminDetail, NoProblems, Inconclusive                string
	Device, Connection, Capacity, Status, WindowsStatus             string
	Temperature, Wear, Written, SystemDrive, Details                string
	NoNative, Reliability, FileSystem, Free, Used                   string
	Manufacturer, Model, Form, CPU, Cores, Memory, OS, Build        string
	Attribute, Current, Worst, Raw, Source, Confidence, Observation string
}

func etichetteDi(l i18n.Lingua) etichette {
	return etichette{
		Title:    l.S("Storage diagnostics", "Diagnostica archiviazione"),
		Overview: l.S("Overview", "Panoramica"), Findings: l.S("Findings", "Segnalazioni"),
		Devices: l.S("Devices", "Dispositivi"), Volumes: l.S("Volumes", "Volumi"),
		System: l.S("System", "Sistema"), Skip: l.S("Skip to diagnostics", "Vai alla diagnostica"),
		Nav: l.S("Report sections", "Sezioni del referto"), Print: l.S("Print / PDF", "Stampa / PDF"),
		Theme: l.S("Dark theme", "Tema scuro"), Customer: l.S("Customer", "Cliente"),
		Technician: l.S("Technician", "Tecnico"), Contact: l.S("Contact", "Contatto"),
		Result: l.S("Scan result", "Esito scansione"), Critical: l.S("Critical", "Critiche"),
		Warning: l.S("Warnings", "Avvisi"), Info: l.S("Informational", "Informative"),
		All: l.S("All", "Tutte"), NextAction: l.S("Recommended action", "Azione consigliata"),
		Search: l.S("Search findings", "Cerca segnalazioni"), Filter: l.S("Filter by severity", "Filtra per gravità"),
		NoMatches:  l.S("No findings match these filters.", "Nessuna segnalazione corrisponde ai filtri."),
		NoFindings: l.S("This scan returned no findings.", "La scansione non ha prodotto segnalazioni."),
		Actions:    l.S("Priority actions", "Azioni prioritarie"),
		Evidence:   l.S("Diagnostic evidence", "Evidenze diagnostiche"),
		Limits:     l.S("Collection limits", "Limiti di acquisizione"),
		NoDevices:  l.S("No drives were detected.", "Nessun disco rilevato."),
		NoVolumes:  l.S("No volumes were detected.", "Nessun volume rilevato."),
		Unknown:    l.S("Unknown", "Sconosciuto"), NoTime: l.S("Scan time unavailable", "Ora della scansione non disponibile"),
		ScanDate: l.S("Scan time", "Ora della scansione"),
		Imported: l.S("Imported snapshot", "Snapshot importato"),
		Live:     l.S("Live monitoring", "Monitoraggio dal vivo"),
		Pause:    l.S("Pause", "Pausa"), Resume: l.S("Resume", "Riprendi"),
		Refresh:              l.S("Refresh every %d s", "Aggiornamento ogni %d s"),
		LivePaused:           l.S("Automatic refresh paused", "Aggiornamento automatico in pausa"),
		LiveReading:          l.S("Refresh on hold while you read or interact", "Aggiornamento sospeso durante la consultazione"),
		PreviousReading:      l.S("Previous reading", "Lettura precedente"),
		PreviousMeasurements: l.S("Measurements from the last successful read.", "Misure dell’ultima lettura riuscita."),
		Coverage:             l.S("Drive telemetry", "Telemetria dei dischi"),
		CoverageHint:         l.S("Devices with verified diagnostic telemetry", "Dispositivi con telemetria diagnostica verificata"),
		Complete:             l.S("Verified", "Verificata"), Incomplete: l.S("Verification incomplete", "Verifica incompleta"),
		NoCoverage: l.S("No devices to verify", "Nessun dispositivo da verificare"),
		NoAdmin:    l.S("Standard privileges", "Privilegi standard"),
		NoAdminDetail: l.S(
			"Windows may restrict access to drive telemetry. Review each device’s coverage.",
			"Windows può limitare l’accesso alla telemetria. Controlla la copertura di ogni dispositivo."),
		NoProblems:   l.S("No issues detected", "Nessun problema rilevato"),
		Inconclusive: l.S("Verification incomplete", "Verifica incompleta"),
		Device:       l.S("Device", "Dispositivo"), Connection: l.S("Connection", "Collegamento"),
		Capacity: l.S("Capacity", "Capacità"), Status: l.S("Status", "Stato"),
		WindowsStatus: l.S("Windows status", "Stato Windows"), Temperature: l.S("Temperature", "Temperatura"),
		Wear: l.S("Endurance used", "Usura stimata"), Written: l.S("Data written", "Dati scritti"),
		SystemDrive: l.S("System drive", "Disco di sistema"), Details: l.S("Telemetry and counters", "Telemetria e contatori"),
		NoNative: l.S("The scan did not return an ATA SMART page or an NVMe health log.",
			"La scansione non ha restituito una pagina ATA SMART o un registro di salute NVMe."),
		Reliability: l.S("Windows reliability counters", "Contatori di affidabilità Windows"),
		FileSystem:  l.S("File system", "File system"), Free: l.S("Free", "Libero"), Used: l.S("Used capacity", "Capacità occupata"),
		Manufacturer: l.S("Manufacturer", "Produttore"), Model: l.S("Model", "Modello"),
		Form: l.S("Form factor", "Tipo"), CPU: l.S("Processor", "Processore"),
		Cores: l.S("Cores / threads", "Core / thread"), Memory: l.S("Memory", "Memoria"),
		OS: l.S("Operating system", "Sistema operativo"), Build: l.S("OS version", "Versione del sistema"),
		Attribute: l.S("Attribute", "Attributo"), Current: l.S("Current", "Attuale"),
		Worst: l.S("Worst", "Peggiore"), Raw: l.S("Raw value", "Valore grezzo"),
		Source: l.S("Source", "Fonte"), Confidence: l.S("Confidence", "Affidabilità"),
		Observation: l.S("Observation", "Tipo di osservazione"),
	}
}

func WriteHTMLLang(path string, l i18n.Lingua, snap model.Snapshot, fs []rules.Finding, opts HTMLOptions) error {
	return scriviHTML(path, l, snap, fs, opts, 0)
}

// WriteHTMLLive writes a report that the browser can reload from disk. The
// dashboard does not need a local server or a listener.
func WriteHTMLLive(path string, l i18n.Lingua, snap model.Snapshot, fs []rules.Finding,
	opts HTMLOptions, ogni time.Duration) error {
	seconds := int(ogni.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return scriviHTML(path, l, snap, fs, opts, seconds)
}

func scriviHTML(path string, l i18n.Lingua, snap model.Snapshot, fs []rules.Finding,
	opts HTMLOptions, refreshSeconds int) error {
	view := dashboardView(l, snap, fs, opts, refreshSeconds)
	var out bytes.Buffer
	if err := parsedHTMLTemplate.Execute(&out, view); err != nil {
		return fmt.Errorf("render diagnostic report: %w", err)
	}
	if err := safefile.Write(path, out.Bytes()); err != nil {
		return fmt.Errorf("write diagnostic report: %w", err)
	}
	return nil
}

func dashboardView(l i18n.Lingua, snap model.Snapshot, fs []rules.Finding, opts HTMLOptions,
	refreshSeconds int) htmlView {
	labels := etichetteDi(l)
	labels.Refresh = fmt.Sprintf(labels.Refresh, refreshSeconds)
	overall := rules.Overall(fs)
	view := htmlView{
		Logo: template.URL(logoDataURI()), Style: template.CSS(dashboardStyle),
		Script: template.JS(dashboardScript), Policy: dashboardPolicy,
		Lang: l.S("en", "it"), T: labels, Opts: opts, Date: labels.NoTime,
		RefreshSeconds: refreshSeconds, Elevated: snap.Elevated,
		Verdict: overall.Label(l), VerdictCSS: overall.Slug(),
	}
	if !snap.Time.IsZero() {
		view.Date = snap.Time.Format(l.S("2006-01-02 · 15:04:05", "02/01/2006 · 15:04:05"))
		view.DateTime = snap.Time.Format(time.RFC3339)
	}
	view.System = systemData(snap.System, labels)
	var staleDrives uint64
	for _, disk := range snap.Disks {
		coverage := rules.StorageCoverage(disk)
		entry := diskView(l, disk, coverage, labels)
		view.Disks = append(view.Disks, entry)
		if coverage == rules.CoverageVerified {
			view.Verified++
		}
		if entry.Stale {
			staleDrives++
		}
	}
	if staleDrives > 0 {
		view.StaleDriveSummary = l.N(staleDrives,
			"device with previous readings only", "devices with previous readings only",
			"dispositivo con sole letture precedenti", "dispositivi con sole letture precedenti")
	}
	view.StorageIncomplete = view.Verified != len(view.Disks)
	view.Incomplete = rules.HasIncompleteCoverage(snap)
	if overall < rules.SevWarn {
		view.Verdict = labels.NoProblems
		if view.Incomplete {
			view.Verdict, view.VerdictCSS = labels.Inconclusive, "info"
			view.Summary = l.S("No warnings or critical findings in the available data.",
				"I dati disponibili non hanno prodotto avvisi o segnalazioni critiche.")
		} else {
			view.VerdictCSS, view.Summary = "ok", ""
		}
	} else {
		currentHighestSeverity := false
		for _, finding := range fs {
			if finding.Severity == overall && finding.Observation != rules.ObservationStale {
				currentHighestSeverity = true
				break
			}
		}
		if !currentHighestSeverity {
			view.Summary = l.S("The highest severity comes from previous readings. Repeat the scan to confirm it.",
				"La gravità più alta deriva da letture precedenti. Ripeti la scansione per confermarla.")
		} else if view.Incomplete && !view.StorageIncomplete && len(view.Disks) > 0 {
			view.Summary = l.S("Some checks remain incomplete. Review the findings and the volume status.",
				"Alcuni controlli sono rimasti incompleti. Consulta le segnalazioni e lo stato dei volumi.")
		}
	}
	appendFindings(&view, fs, l)
	for _, volume := range snap.Volumes {
		view.Volumes = append(view.Volumes, volumeView(l, volume))
	}
	return view
}

func appendFindings(view *htmlView, fs []rules.Finding, l i18n.Lingua) {
	findings := append([]rules.Finding(nil), fs...)
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Severity != findings[j].Severity {
			return findings[i].Severity > findings[j].Severity
		}
		return findings[i].Observation != rules.ObservationStale && findings[j].Observation == rules.ObservationStale
	})
	for _, finding := range findings {
		entry := htmlFinding{
			ID:       fmt.Sprintf("finding-%d", len(view.Findings)+1),
			Severity: finding.Severity.Label(l), CSS: finding.Severity.Slug(),
			Context: findingContext(finding, view.T, l), Title: finding.Title,
			Detail: finding.Detail, Action: finding.Action, Evidence: evidenceData(finding.Evidence),
			Stale: finding.Observation == rules.ObservationStale,
		}
		for _, field := range []htmlDatum{
			{view.T.Source, finding.Source.Label(l)},
			{view.T.Observation, finding.Observation.Label(l)},
			{view.T.Confidence, finding.Confidence.Label(l)},
		} {
			if field.Value != "" {
				entry.Metadata = append(entry.Metadata, field)
			}
		}
		switch finding.Severity {
		case rules.SevCritical:
			view.Criticals++
		case rules.SevWarn:
			view.Warnings++
		default:
			view.Infos++
			entry.CSS = "info"
		}
		if finding.Severity >= rules.SevWarn && entry.Action != "" && len(view.Priorities) < 2 {
			view.Priorities = append(view.Priorities, entry)
		}
		view.Findings = append(view.Findings, entry)
	}
}

func findingContext(finding rules.Finding, labels etichette, l i18n.Lingua) string {
	var parts []string
	if finding.Area != "" {
		parts = append(parts, finding.Area)
	}
	if finding.Target == ":" {
		parts = append(parts, l.S("Unmounted volume", "Volume senza lettera"))
	} else if finding.Target != "" {
		parts = append(parts, finding.Target)
	}
	if finding.DeviceIndex != nil {
		parts = append(parts, labels.Device+" "+strconv.FormatUint(uint64(*finding.DeviceIndex), 10))
	}
	return strings.Join(parts, " · ")
}

func diskView(l i18n.Lingua, disk model.Disk, coverage rules.Coverage, labels etichette) htmlDisk {
	media := disk.MediaType
	if media == "" || media == "Unspecified" {
		media = labels.Unknown
	}
	name := disk.Model
	if strings.TrimSpace(name) == "" {
		name = labels.Device
	}
	status, severity := statoDisco(disk, l)
	if severity < rules.SevWarn {
		status = ""
	}
	entry := htmlDisk{
		ID: disk.DeviceID, Type: media, Model: name, Capacity: capacity(disk.SizeBytes),
		Bus: disk.BusType, Status: status, StatusCSS: severity.Slug(), IsSystem: disk.IsSystemDisk,
		Windows: disk.HealthStatus, Temp: "—", Wear: "—", Written: "—",
		Coverage: coverage.Label(l), Source: rules.EvidenceSource(disk.HealthSource).Label(l),
		Stale: coverage == rules.CoverageStale,
	}
	if disk.TemperatureC != nil {
		entry.Temp = fmt.Sprintf("%d °C", *disk.TemperatureC)
	}
	if disk.NVMe != nil {
		entry.NVMe = nvmeData(l, *disk.NVMe)
		if disk.NVMe.PercentageUsedPct == 255 {
			entry.Wear = "≥255%"
		} else if disk.NVMe.PercentageUsedPct >= 0 && disk.NVMe.PercentageUsedPct < 255 {
			entry.Wear = fmt.Sprintf("%d%%", disk.NVMe.PercentageUsedPct)
		}
		if state := nvmeCounterStatus(l, *disk.NVMe, "dataUnitsWritten", disk.NVMe.DataUnitsWritten); state != "" {
			entry.Written = state
		} else if disk.NVMe.TerabyteScritti() < .01 {
			entry.Written = "<0.01 TB"
		} else {
			entry.Written = fmt.Sprintf("%.2f TB", disk.NVMe.TerabyteScritti())
		}
	} else if disk.WearPercent != nil && *disk.WearPercent >= 0 && *disk.WearPercent <= 100 {
		entry.Wear = fmt.Sprintf("%d%%", *disk.WearPercent)
	}
	if disk.SMART != nil {
		entry.SMART = append(entry.SMART, disk.SMART.Attributes...)
		sort.SliceStable(entry.SMART, func(i, j int) bool { return entry.SMART[i].ID < entry.SMART[j].ID })
	}
	entry.Reliability = reliabilityData(l, disk)
	return entry
}

func reliabilityData(l i18n.Lingua, disk model.Disk) []htmlDatum {
	counters := []struct {
		name  string
		value *uint64
	}{
		{l.S("Power-on hours", "Ore di accensione"), disk.PowerOnHours},
		{l.S("Spindle start / stop cycles", "Avvii / arresti del motore"), disk.StartStopCycles},
		{l.S("Read errors", "Errori di lettura"), disk.ReadErrorsTotal},
		{l.S("Uncorrected read errors", "Errori di lettura non corretti"), disk.ReadErrorsUncorr},
		{l.S("Write errors", "Errori di scrittura"), disk.WriteErrTotal},
		{l.S("Uncorrected write errors", "Errori di scrittura non corretti"), disk.WriteErrUncorr},
	}
	var rows []htmlDatum
	for _, counter := range counters {
		if counter.value != nil {
			rows = append(rows, htmlDatum{counter.name, strconv.FormatUint(*counter.value, 10)})
		}
	}
	if disk.TemperatureMaxC != nil {
		rows = append(rows, htmlDatum{l.S("Peak temperature", "Temperatura massima"), fmt.Sprintf("%d °C", *disk.TemperatureMaxC)})
	}
	return rows
}

func nvmeData(l i18n.Lingua, health model.NVMeHealth) []htmlDatum {
	counter := func(name string, value uint64) string {
		if status := nvmeCounterStatus(l, health, name, value); status != "" {
			return status
		}
		return strconv.FormatUint(value, 10)
	}
	return []htmlDatum{
		{l.S("Critical warning bits", "Bit di avviso critico"), fmt.Sprintf("0x%02X", health.CriticalWarning)},
		{l.S("Available spare", "Riserva disponibile"), fmt.Sprintf("%d%%", health.AvailableSparePct)},
		{l.S("Spare threshold", "Soglia riserva"), fmt.Sprintf("%d%%", health.AvailableSpareThreshPct)},
		{l.S("Power-on hours", "Ore di accensione"), counter("powerOnHours", health.PowerOnHours)},
		{l.S("Power cycles", "Cicli di accensione"), counter("powerCycles", health.PowerCycles)},
		{l.S("Unsafe shutdowns", "Spegnimenti non sicuri"), counter("unsafeShutdowns", health.UnsafeShutdowns)},
		{l.S("Media and integrity errors", "Errori del supporto e di integrità"), counter("mediaErrors", health.MediaErrors)},
		{l.S("Error log entries", "Voci nel registro errori"), counter("errorLogEntries", health.ErrorLogEntries)},
		{l.S("Data units read", "Unità dati lette"), counter("dataUnitsRead", health.DataUnitsRead)},
		{l.S("Data units written", "Unità dati scritte"), counter("dataUnitsWritten", health.DataUnitsWritten)},
		{l.S("Time above warning threshold", "Tempo sopra la soglia di avviso"), fmt.Sprintf("%d min", health.WarningTempTimeMin)},
		{l.S("Time above critical threshold", "Tempo sopra la soglia critica"), fmt.Sprintf("%d min", health.CriticalTempTimeMin)},
	}
}

func nvmeCounterStatus(l i18n.Lingua, health model.NVMeHealth, name string, value uint64) string {
	for _, counter := range health.SaturatedCounters {
		if counter == name {
			return l.S("Exceeds 64-bit range", "Oltre il limite a 64 bit")
		}
	}
	// In the SMART / Health log, zero means these two counters are unavailable.
	if value == 0 && (name == "dataUnitsRead" || name == "dataUnitsWritten") {
		return l.S("Not reported", "Non riportato")
	}
	return ""
}

func volumeView(l i18n.Lingua, volume model.Volume) htmlVolume {
	entry := htmlVolume{
		Name: volume.DriveLetter, FS: volume.FileSystem, Capacity: capacity(volume.SizeBytes),
		Free: "—", Percent: "—", Status: volume.HealthStatus,
	}
	if entry.Name == "" {
		entry.Name = l.S("Unmounted volume", "Volume senza lettera")
	} else if len(entry.Name) == 1 {
		entry.Name += ":"
	}
	if volume.OperationalStatus != "" && volume.OperationalStatus != "OK" {
		entry.Status = volume.OperationalStatus
	}
	if volume.ReadError != "" {
		entry.Status = l.S("Previous reading only", "Solo lettura precedente")
		entry.Stale = true
	}
	if volume.SizeBytes > 0 && volume.FreeBytes <= volume.SizeBytes {
		entry.HasCapacity = true
		entry.Free = "0 GiB"
		if volume.FreeBytes > 0 {
			entry.Free = capacity(volume.FreeBytes)
		}
		free := volume.FreePercent()
		entry.Percent = fmt.Sprintf("%.1f%%", free)
		entry.UsedPct = fmt.Sprintf("%.1f", 100-free)
		entry.LowSpace = free < 10
	}
	return entry
}

func systemData(system model.System, labels etichette) []htmlDatum {
	rows := []htmlDatum{
		{labels.Manufacturer, system.Manufacturer}, {labels.Model, system.Model},
		{labels.CPU, system.CPU}, {labels.Form, system.Chassis},
		{labels.OS, system.OS}, {labels.Build, system.OSVersion},
	}
	if system.Cores > 0 && system.Threads > 0 {
		rows = append(rows, htmlDatum{labels.Cores, fmt.Sprintf("%d / %d", system.Cores, system.Threads)})
	}
	if system.RAMBytes > 0 {
		rows = append(rows, htmlDatum{labels.Memory, capacity(system.RAMBytes)})
	}
	var result []htmlDatum
	for _, row := range rows {
		if row.Value != "" {
			result = append(result, row)
		}
	}
	return result
}

func evidenceData(evidence map[string]string) []htmlDatum {
	rows := make([]htmlDatum, 0, len(evidence))
	for key, value := range evidence {
		rows = append(rows, htmlDatum{key, value})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}
