package rules

import (
	"fmt"
	"strings"

	"github.com/shad272/diskseer/internal/model"
)

func isHDD(d model.Disk) bool { return d.MediaType == "HDD" }
func isSSD(d model.Disk) bool { return d.MediaType == "SSD" }

func ruleSystemDiskIsHDD(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		if !d.IsSystemDisk || !isHDD(d) {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaPrestazioni(b.l),
			Source: SourceWindows, Observation: ObservationContext, Confidence: ConfidenceHigh,
			Title:    b.s("The operating system runs on a mechanical drive", "Il sistema operativo gira su un disco meccanico"),
			Detail:   b.s("A mechanical drive adds seek latency to workloads with many small random reads. This scan did not measure the cause of any slowdown.", "Un disco meccanico aggiunge latenza di ricerca nei carichi con molte piccole letture casuali. La scansione non misura la causa di eventuali rallentamenti."),
			Action:   b.s("If responsiveness is a concern, check disk activity under the affected workload before deciding whether to migrate to an SSD.", "Se il sistema risponde lentamente, controlla l'attività del disco durante il carico interessato prima di decidere se migrare a un SSD."),
			Evidence: map[string]string{"mediaType": d.MediaType, "busType": d.BusType},
		})
	}
}

func ruleDiskHealthStatus(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		var sev Severity
		switch {
		case strings.EqualFold(d.HealthStatus, "Unhealthy"):
			sev = SevCritical
		case strings.EqualFold(d.HealthStatus, "Warning"):
			sev = SevWarn
		default:
			continue
		}
		b.addDisk(d, Finding{
			Severity: sev, Area: areaDisco(b.l),
			Source: SourceWindows, Observation: ObservationCurrent, Confidence: ConfidenceHigh,
			Title:    b.f("Windows reports this drive as %q", "Windows segnala il disco come %q", d.HealthStatus),
			Detail:   b.s("The Windows storage provider reports a degraded state. The status does not identify the cause or replace device telemetry.", "Il provider di archiviazione Windows segnala uno stato degradato. Lo stato non identifica la causa e non sostituisce la telemetria del dispositivo."),
			Action:   b.s("Verify a separate backup and check direct device telemetry or the manufacturer's diagnostics.", "Verifica un backup separato e controlla la telemetria diretta o la diagnostica del produttore."),
			Evidence: map[string]string{"healthStatus": d.HealthStatus},
		})
	}
}

func ruleDiskUncorrectedErrors(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		var read, write uint64
		if d.ReadErrorsUncorr != nil {
			read = *d.ReadErrorsUncorr
		}
		if d.WriteErrUncorr != nil {
			write = *d.WriteErrUncorr
		}
		if read == 0 && write == 0 {
			continue
		}
		if write == 0 && d.ReadError == "" {
			if h := nvmeReadings(d); h != nil && h.MediaErrors > 0 {
				continue
			}
			pending, _ := conventionalHDDAttr(d, model.SMARTPendingSectors)
			uncorrectable, _ := conventionalHDDAttr(d, model.SMARTOfflineUncorrect)
			if pending > 0 || uncorrectable > 0 {
				continue
			}
		}
		evidence := make(map[string]string, 2)
		if d.ReadErrorsUncorr != nil {
			evidence["readErrorsUncorrected"] = fmt.Sprint(read)
		}
		if d.WriteErrUncorr != nil {
			evidence["writeErrorsUncorrected"] = fmt.Sprint(write)
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: SourceWindows, Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.s("Windows recorded uncorrected drive errors", "Windows ha registrato errori del disco non corretti"),
			Detail:   b.s("The Windows storage provider reports uncorrected operations. Its counters do not identify unique blocks, affected files or when the errors occurred.", "Il provider di archiviazione Windows riporta operazioni non corrette. I suoi contatori non identificano blocchi univoci, file coinvolti o momento degli errori."),
			Action:   b.s("Verify backups and compare the counters on a later scan. If they rise or data is unreadable, copy important files before intensive checks.", "Verifica i backup e confronta i contatori con una scansione successiva. Se aumentano o i dati sono illeggibili, copia i file importanti prima dei controlli intensivi."),
			Evidence: evidence,
		})
	}
}

func ruleDiskWear(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		source, confidence := SourceWindows, ConfidenceLimited
		var used int
		switch {
		case nvmeReadings(d) != nil:
			source, confidence = SourceNVMe, ConfidenceHigh
			used = d.NVMe.PercentageUsedPct
		case d.NVMe == nil && d.WearPercent != nil && isSSD(d) && d.BusType != "USB":
			used = *d.WearPercent
		default:
			continue
		}
		if used < 100 || used > 255 {
			continue
		}
		display := fmt.Sprintf("%d%%", used)
		if source == SourceNVMe && used == 255 {
			display = b.s("at least 255%", "almeno il 255%")
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: source, Observation: ObservationCurrent, Confidence: confidence,
			Title:    b.f("Reported endurance used: %s", "Consumo di resistenza dichiarato: %s", display),
			Detail:   b.s("The reported endurance estimate has reached or exceeded 100%. It does not determine when the drive will fail or whether it has become read-only.", "La stima di resistenza dichiarata ha raggiunto o superato il 100%. Non indica quando il disco si guasterà o se sia passato in sola lettura."),
			Action:   b.s("Verify backups, confirm the estimate with the manufacturer's documentation and plan replacement according to the workload.", "Verifica i backup, conferma la stima con la documentazione del produttore e pianifica la sostituzione in funzione del carico."),
			Evidence: map[string]string{"percentageUsed": fmt.Sprint(used)},
		})
	}
}

// With no device-defined thresholds, elevated temperatures are screening
// signals. Device temperature reporting and limits vary by model.
func ruleDiskTemperature(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		if d.TemperatureC == nil || !isHDD(d) && !isSSD(d) {
			continue
		}
		h := nvmeReadings(d)
		t := *d.TemperatureC
		if t > 150 || (d.NVMe != nil && h == nil) || (d.SMART != nil && smartReadings(d) == nil) || (h != nil && h.TemperatureAlarm()) {
			continue
		}
		warn := 80
		if isHDD(d) {
			warn = 60
		}
		if t < warn {
			continue
		}
		var source EvidenceSource
		switch {
		case h != nil && (h.CompositeTempReported || d.HealthAvailability == "") && h.CompositeTempC == t:
			source = SourceNVMe
		case d.SMART != nil:
			// The snapshot has no per-field provenance for this fallback.
		default:
			source = SourceWindows
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaTermica(b.l),
			Source: source, Observation: ObservationCurrent, Confidence: ConfidenceLimited,
			Title:    b.f("Drive at %d °C", "Disco a %d °C", t),
			Detail:   b.f("The temperature exceeds this tool's screening level of %d °C. The manufacturer's limit depends on the model and sensor.", "La temperatura supera il livello di attenzione di %d °C usato da Diskseer. Il limite del produttore dipende dal modello e dal sensore.", warn),
			Action:   b.s("Check ventilation and compare with the manufacturer's temperature range. Confirm an unexpected reading before changing hardware.", "Controlla la ventilazione e confronta il valore con l'intervallo del produttore. Conferma una lettura inattesa prima di intervenire sull'hardware."),
			Evidence: map[string]string{"temperatureC": fmt.Sprint(t), "screeningLevelC": fmt.Sprint(warn)},
		})
	}
}

func ruleDiskPeakTemperature(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		if d.TemperatureMaxC == nil || !isSSD(d) {
			continue
		}
		peak := *d.TemperatureMaxC
		if peak < 80 || peak > 150 || d.TemperatureC != nil && peak < *d.TemperatureC {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaTermica(b.l),
			Source: SourceWindows, Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.f("Reported temperature peak of %d °C", "Picco di temperatura riportato di %d °C", peak),
			Detail:   b.s("This historical peak can guide thermal investigation. The reading gives no duration or evidence of performance throttling.", "Questo picco storico può orientare un'indagine termica. La lettura non indica la durata né dimostra una riduzione delle prestazioni."),
			Action:   b.s("Check current cooling conditions and compare readings under ordinary workloads with the manufacturer's limits.", "Controlla il raffreddamento attuale e confronta le letture con i limiti del produttore durante il normale utilizzo."),
			Evidence: map[string]string{"temperatureMaxC": fmt.Sprint(peak)},
		})
	}
}
