package rules

import (
	"fmt"
	"strings"
	"time"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
)

const (
	freeSpaceWarnPct = 10.0
	freeSpaceCritPct = 5.0
	freeSpaceCritGiB = 10.0
	gib              = 1024 * 1024 * 1024
	thermalScreenC   = 90.0
	batteryScreenPct = 80.0
	uptimeInfoDays   = 14
)

func ruleVolumeFreeSpace(s model.Snapshot, b *builder) {
	for _, v := range s.Volumes {
		if v.ReadError != "" || v.SizeBytes == 0 || v.FreeBytes > v.SizeBytes {
			continue
		}
		pct := v.FreePercent()
		freeGiB := float64(v.FreeBytes) / gib
		if pct >= freeSpaceWarnPct {
			continue
		}
		sev := SevWarn
		if pct < freeSpaceCritPct && freeGiB < freeSpaceCritGiB {
			sev = SevCritical
		}
		b.add(Finding{
			Severity: sev, Area: areaSpazio(b.l), Target: volumeTarget(b.l, v.DriveLetter),
			Source: SourceWindows, Observation: ObservationCurrent, Confidence: ConfidenceHigh,
			Title:    b.f("Only %.1f GiB free out of %.0f GiB (%.1f%%)", "Solo %.1f GiB liberi su %.0f GiB (%.1f%%)", freeGiB, float64(v.SizeBytes)/gib, pct),
			Detail:   b.s("This volume is below the free-space screening level. Low space can prevent applications from writing temporary files or completing updates on the system volume.", "Questo volume è sotto il livello di attenzione per lo spazio libero. Lo spazio ridotto può impedire alle applicazioni di scrivere file temporanei o completare aggiornamenti sul volume di sistema."),
			Action:   b.s("Check which files use the space. Verify copies on another volume before removing important files.", "Controlla quali file occupano lo spazio. Verifica le copie su un altro volume prima di rimuovere file importanti."),
			Evidence: map[string]string{"freeBytes": fmt.Sprint(v.FreeBytes), "sizeBytes": fmt.Sprint(v.SizeBytes)},
		})
	}
}

func volumeTarget(l i18n.Lingua, letter string) string {
	if len(letter) == 1 && (letter[0] >= 'A' && letter[0] <= 'Z' || letter[0] >= 'a' && letter[0] <= 'z') {
		return strings.ToUpper(letter) + ":"
	}
	return l.S("Volume without a verified letter", "Volume senza lettera verificata")
}

type volumeRepair int

const (
	volumeRepairUnknown volumeRepair = iota
	volumeScanNeeded
	volumeSpotFixNeeded
	volumeFullRepairNeeded
)

// Providers can report a comma-separated array of statuses. Retain the most
// urgent request, plus conflicting or in-progress statuses as limits.
func volumeRepairStatus(v model.Volume) (level volumeRepair, uncertain bool) {
	var healthy, unconfirmed bool
	for _, value := range append(strings.Split(v.OperationalStatus, ","), strings.Split(v.HealthStatus, ",")...) {
		var reported volumeRepair
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "scan needed":
			reported = volumeScanNeeded
		case "spot fix needed":
			reported = volumeSpotFixNeeded
		case "full repair needed":
			reported = volumeFullRepairNeeded
		case "ok", "healthy":
			healthy = true
		case "", "warning", "unhealthy", "unknown":
			// These values carry no specific operational request.
		default:
			unconfirmed = true
		}
		if reported != volumeRepairUnknown && level != volumeRepairUnknown && reported != level {
			uncertain = true
		}
		if reported > level {
			level = reported
		}
	}
	return level, uncertain || unconfirmed || (healthy && (level != volumeRepairUnknown || degradedVolume(v)))
}

func degradedVolume(v model.Volume) bool {
	return strings.EqualFold(v.HealthStatus, "Warning") || strings.EqualFold(v.HealthStatus, "Unhealthy")
}

func repairAction(l i18n.Lingua, v model.Volume, level volumeRepair) (Severity, string, string) {
	backup := l.S("Copy important data to a separate device and verify the copy before proceeding. ", "Copia i dati importanti su un altro dispositivo e verifica la copia prima di procedere. ")
	confirm := l.S("Confirm the volume identity, current mount point and filesystem status in Windows before any intervention.", "Conferma in Windows l’identità del volume, il punto di montaggio attuale e lo stato del filesystem prima di qualsiasi intervento.")
	switch level {
	case volumeScanNeeded:
		return SevWarn,
			l.S("Windows recorded a request for a filesystem check.", "Windows ha registrato una richiesta di controllo del filesystem."), backup + confirm
	case volumeSpotFixNeeded:
		return SevWarn,
			l.S("Windows recorded a request for targeted filesystem repair.", "Windows ha registrato una richiesta di riparazione mirata del filesystem."), backup + confirm
	case volumeFullRepairNeeded:
		return SevCritical,
			l.S("Windows recorded a request for full filesystem repair.", "Windows ha registrato una richiesta di riparazione completa del filesystem."), backup + confirm
	default:
		sev := SevWarn
		if strings.EqualFold(v.HealthStatus, "Unhealthy") {
			sev = SevCritical
		}
		return sev, l.S("Windows reported degraded filesystem health.", "Windows ha segnalato uno stato degradato del filesystem."), backup + confirm
	}
}

func ruleVolumeHealth(s model.Snapshot, b *builder) {
	for _, v := range s.Volumes {
		level, uncertain := volumeRepairStatus(v)
		if level == volumeRepairUnknown && !degradedVolume(v) {
			continue
		}
		sev, detail, action := repairAction(b.l, v, level)
		observation, confidence := ObservationCurrent, ConfidenceHigh
		if uncertain {
			confidence = ConfidenceLimited
			detail += b.s(" Verify the reported statuses with a current Windows reading before acting.", " Verifica gli stati riportati con una lettura aggiornata di Windows prima di intervenire.")
		}
		if v.ReadError != "" {
			observation, confidence = ObservationStale, ConfidenceLimited
			action = b.s("Run a new scan to identify the volume and check its current state.", "Ripeti la scansione per identificare il volume e verificarne lo stato attuale.")
		}
		title := b.f("Windows reports a filesystem issue (%s)", "File system %s con problema segnalato da Windows", v.FileSystem)
		if v.OperationalStatus != "" {
			title = b.f("%s file system: %s", "File system %s: %s", v.FileSystem, v.OperationalStatus)
		}
		if strings.EqualFold(v.FileSystem, "exFAT") || strings.HasPrefix(strings.ToUpper(v.FileSystem), "FAT") {
			detail += b.s(" This filesystem has no metadata journal. The Windows status gives no evidence about the original cause.", " Questo filesystem non ha un giornale dei metadati. Lo stato Windows non indica la causa iniziale.")
		}
		b.add(Finding{
			Severity: sev, Area: areaVolume(b.l), Target: volumeTarget(b.l, v.DriveLetter),
			Source: SourceWindows, Observation: observation, Confidence: confidence,
			Title: title, Detail: detail, Action: action,
			Evidence: map[string]string{"healthStatus": v.HealthStatus, "operationalStatus": v.OperationalStatus, "fileSystem": v.FileSystem},
		})
	}
}

func ruleThermalHigh(s model.Snapshot, b *builder) {
	for _, t := range s.Thermals {
		if !(t.Celsius >= thermalScreenC) || t.Celsius > 150 {
			continue
		}
		b.add(Finding{
			Severity: SevInfo, Area: areaTermica(b.l), Target: t.Name,
			Source: SourceWindows, Observation: ObservationCurrent, Confidence: ConfidenceLimited,
			Title:    b.f("Thermal zone reported at %.0f °C", "Zona termica segnalata a %.0f °C", t.Celsius),
			Detail:   b.s("Windows reports a warm thermal zone without identifying which component it measures or its operating limit.", "Windows segnala una zona termica calda senza identificare il componente misurato né il suo limite operativo."),
			Action:   b.s("Identify the sensor and check its manufacturer limits and current operating conditions.", "Identifica il sensore e verifica i limiti del produttore e le condizioni operative attuali."),
			Evidence: map[string]string{"celsius": fmt.Sprintf("%.1f", t.Celsius)},
		})
	}
}

func ruleBatteryWear(s model.Snapshot, b *builder) {
	if s.Battery == nil {
		return
	}
	bat := s.Battery
	if h, ok := bat.HealthPercent(); ok && h >= 0 && h < batteryScreenPct {
		b.add(Finding{
			Severity: SevInfo, Area: areaBatteria(b.l), Target: bat.Name,
			Source: SourceWindows, Observation: ObservationContext, Confidence: ConfidenceLimited,
			Title:    b.f("Battery reports %.0f%% of design capacity", "La batteria riporta il %.0f%% della capacità di progetto", h),
			Detail:   b.s("Windows reports a lower full-charge capacity than the design figure. This may reduce runtime.", "Windows riporta una capacità a piena carica inferiore a quella di progetto. L'autonomia potrebbe risentirne."),
			Action:   b.s("Compare battery runtime with expected use and consult the manufacturer's battery diagnostics if needed.", "Confronta l'autonomia con l'uso previsto e consulta la diagnostica della batteria del produttore se serve."),
			Evidence: map[string]string{"designCapacity": fmt.Sprint(*bat.DesignCapacity), "fullCapacity": fmt.Sprint(*bat.FullCapacity)},
		})
	}
}

func ruleUptime(s model.Snapshot, b *builder) {
	if s.System.LastBoot.IsZero() || s.Time.IsZero() {
		return
	}
	d := s.Time.Sub(s.System.LastBoot)
	if d < uptimeInfoDays*24*time.Hour {
		return
	}
	b.add(Finding{
		Severity: SevInfo, Area: areaSistema(b.l), Target: "Windows",
		Source: SourceWindows, Observation: ObservationContext, Confidence: ConfidenceHigh,
		Title:    b.f("Running for %d days without a restart", "Acceso da %d giorni senza riavvio", d/(24*time.Hour)),
		Detail:   b.s("Uptime is measured at the time of this scan. Some Windows updates complete after a restart.", "Il tempo di attività è misurato al momento della scansione. Alcuni aggiornamenti di Windows si completano dopo un riavvio."),
		Action:   b.s("Check whether Windows updates are waiting for a restart.", "Controlla se gli aggiornamenti di Windows sono in attesa di un riavvio."),
		Evidence: map[string]string{"lastBoot": s.System.LastBoot.Format(time.RFC3339)},
	})
}
