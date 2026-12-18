package rules

import (
	"fmt"
	"math"

	"github.com/shad272/diskseer/internal/model"
)

// NVMe Base Specification 2.3, SMART / Health Information log (02h).
const nvmePersistentMemoryWarning = 1 << 5

func nvmeReadings(d model.Disk) *model.NVMeHealth {
	if d.NVMe == nil || !directTelemetryUsable(d) || !validNVMeSaturation(d.NVMe) {
		return nil
	}
	return d.NVMe
}

func validNVMeSaturation(h *model.NVMeHealth) bool {
	if len(h.SaturatedCounters) > 7 {
		return false
	}
	for _, counter := range h.SaturatedCounters {
		var value uint64
		switch counter {
		case "dataUnitsRead":
			value = h.DataUnitsRead
		case "dataUnitsWritten":
			value = h.DataUnitsWritten
		case "powerCycles":
			value = h.PowerCycles
		case "powerOnHours":
			value = h.PowerOnHours
		case "unsafeShutdowns":
			value = h.UnsafeShutdowns
		case "mediaErrors":
			value = h.MediaErrors
		case "errorLogEntries":
			value = h.ErrorLogEntries
		}
		if value != math.MaxUint64 {
			return false
		}
	}
	return true
}

func ruleNVMeCriticalWarning(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		h := nvmeReadings(d)
		if h == nil || h.CriticalWarning == 0 {
			continue
		}
		add := func(sev Severity, title, detail, action string) {
			b.addDisk(d, Finding{
				Severity: sev, Area: areaDisco(b.l), Title: title, Detail: detail, Action: action,
				Source: SourceNVMe, Observation: ObservationCurrent, Confidence: ConfidenceHigh,
				Evidence: map[string]string{"criticalWarning": fmt.Sprintf("0x%02X", h.CriticalWarning)},
			})
		}
		if h.ReadOnly() {
			add(SevCritical,
				b.s("The drive reports read-only media", "Il disco segnala il supporto in sola lettura"),
				b.s("The NVMe controller reports that the media has entered read-only mode. File readability and the cause still need verification.", "Il controller NVMe segnala che il supporto è passato in sola lettura. La leggibilità dei file e la causa vanno verificate."),
				b.s("Copy readable data to another device now. Verify the copy, then arrange service or replacement.", "Copia subito i dati leggibili su un altro dispositivo. Verifica la copia, poi valuta l'assistenza o la sostituzione."))
		}
		if h.ReliabilityDegraded() {
			add(SevCritical,
				b.s("The drive reports degraded reliability", "Il disco segnala affidabilità degradata"),
				b.s("The controller reports a significant media or internal reliability issue.", "Il controller segnala un problema rilevante del supporto o di affidabilità interna."),
				b.s("Verify backups immediately and arrange service or replacement.", "Verifica subito i backup e valuta l'assistenza o la sostituzione."))
		}
		if h.SpareBelowThreshold() && validSpare(h) && h.AvailableSparePct < h.AvailableSpareThreshPct {
			add(SevCritical,
				b.s("Available spare capacity below the device threshold", "Capacità di riserva sotto la soglia del dispositivo"),
				b.s("The NVMe controller raised its low-spare warning. The reserve may still have capacity.", "Il controller NVMe ha alzato l'allarme di riserva bassa. La riserva può avere ancora capacità."),
				b.s("Verify backups now and plan service or replacement.", "Verifica subito i backup e pianifica l'assistenza o la sostituzione."))
		}
		if h.TemperatureAlarm() {
			add(SevWarn,
				b.s("The drive reports a temperature alarm", "Il disco segnala un allarme di temperatura"),
				b.s("A controller temperature sensor is outside its configured range. The flag covers both upper and lower thresholds.", "Un sensore del controller è fuori dall'intervallo configurato. Il bit copre sia la soglia superiore sia quella inferiore."),
				b.s("Check current temperatures, operating conditions and the device documentation.", "Controlla le temperature attuali, le condizioni operative e la documentazione del dispositivo."))
		}
		if h.BackupFailed() {
			add(SevWarn,
				b.s("The drive reports volatile-memory backup failure", "Il disco segnala un guasto alla protezione della memoria volatile"),
				b.s("Data held in volatile memory may be lost during a power interruption.", "I dati nella memoria volatile potrebbero andare persi durante un'interruzione dell'alimentazione."),
				b.s("Verify a separate backup and consult the manufacturer about the device's power-loss protection.", "Verifica un backup separato e consulta il produttore sulla protezione dalle interruzioni di alimentazione."))
		}
		if h.CriticalWarning&nvmePersistentMemoryWarning != 0 {
			add(SevWarn,
				b.s("Persistent memory region reports a warning", "La regione di memoria persistente segnala un avviso"),
				b.s("The controller reports an unreliable or read-only persistent memory region.", "Il controller segnala una regione di memoria persistente inaffidabile o in sola lettura."),
				b.s("Check workloads using the persistent memory region and verify backups before servicing the device.", "Controlla le attività che usano la regione di memoria persistente e verifica i backup prima di intervenire sul dispositivo."))
		}
		if unknown := h.CriticalWarning & 0xc0; unknown != 0 {
			b.addDisk(d, Finding{
				Severity: SevInfo, Area: areaDiagnosi(b.l), SuiLimiti: true,
				Source: SourceNVMe, Observation: ObservationCurrent, Confidence: ConfidenceLimited,
				Title:    b.s("NVMe warning contains unrecognized flags", "L'avviso NVMe contiene bit non riconosciuti"),
				Detail:   b.s("The meaning of these warning bits is unavailable to this version of Diskseer.", "Il significato di questi bit di avviso è indisponibile in questa versione di Diskseer."),
				Action:   b.s("Check the firmware documentation or confirm with another diagnostic tool.", "Consulta la documentazione del firmware o verifica con un altro strumento diagnostico."),
				Evidence: map[string]string{"criticalWarning": fmt.Sprintf("0x%02X", h.CriticalWarning)},
			})
		}
	}
}

func ruleNVMeMediaErrors(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		h := nvmeReadings(d)
		if h == nil || h.MediaErrors == 0 {
			continue
		}
		n := h.MediaErrors
		count, saturated := nvmeCount(h, "mediaErrors", n)
		logEntries, _ := nvmeCount(h, "errorLogEntries", h.ErrorLogEntries)
		title := b.n(n, "recorded media or data integrity error", "recorded media or data integrity errors", "errore storico del supporto o di integrità dei dati", "errori storici del supporto o di integrità dei dati")
		if saturated {
			title = b.s("Media or integrity counter exceeds the display range", "Il contatore degli errori di supporto o integrità supera il limite di visualizzazione")
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: SourceNVMe, Observation: ObservationHistorical, Confidence: ConfidenceHigh,
			Title:    title,
			Detail:   b.s("The controller has recorded unrecovered integrity errors. This count supplies neither the time nor the affected files. A rise between comparable readings indicates new recorded errors.", "Il controller ha registrato errori di integrità non recuperati. Il contatore non indica quando si sono verificati o quali file siano coinvolti. Un aumento tra letture comparabili indica nuovi errori registrati."),
			Action:   b.s("Verify backups now. If the count rises or reads fail, copy important data before running intensive checks.", "Verifica subito i backup. Se il contatore cresce o le letture falliscono, copia i dati importanti prima dei controlli intensivi."),
			Evidence: map[string]string{"mediaErrors": count, "errorLogEntries": logEntries},
		})
	}
}

func nvmeCount(h *model.NVMeHealth, key string, n uint64) (string, bool) {
	for _, name := range h.SaturatedCounters {
		if name == key {
			return fmt.Sprintf(">%d", n), true
		}
	}
	return fmt.Sprint(n), false
}

func validSpare(h *model.NVMeHealth) bool {
	return h.AvailableSparePct >= 0 && h.AvailableSparePct <= 100 && h.AvailableSpareThreshPct >= 0 && h.AvailableSpareThreshPct <= 100
}

func ruleNVMeAvailableSpare(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		h := nvmeReadings(d)
		if h == nil {
			continue
		}
		valid := validSpare(h)
		below := h.AvailableSparePct < h.AvailableSpareThreshPct
		if (valid && below == h.SpareBelowThreshold()) || (!valid && !h.SpareBelowThreshold()) {
			continue
		}
		title := b.f("Available spare capacity at %d%%", "Capacità di riserva al %d%%", h.AvailableSparePct)
		detail := b.f("The reported spare is below the device's %d%% threshold while the warning bit is clear. Verify this inconsistent reading.", "La riserva riportata è sotto la soglia del %d%% del dispositivo con il bit di avviso disattivato. Verifica questa lettura incoerente.", h.AvailableSpareThreshPct)
		if h.SpareBelowThreshold() {
			title = b.s("The drive raised a low-spare warning", "Il disco ha segnalato una riserva bassa")
			detail = b.s("The device raised the warning, but the reported spare and threshold do not corroborate it.", "Il disco ha alzato l’allarme, ma i valori riportati per riserva e soglia non lo confermano.")
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: SourceNVMe, Observation: ObservationCurrent, Confidence: ConfidenceLimited,
			Title:    title,
			Detail:   detail,
			Action:   b.s("Verify backups and confirm the reading with a new scan or the manufacturer's tool.", "Verifica i backup e conferma la lettura con una nuova scansione o con lo strumento del produttore."),
			Evidence: map[string]string{"availableSpare": fmt.Sprint(h.AvailableSparePct), "spareThreshold": fmt.Sprint(h.AvailableSpareThreshPct), "criticalWarning": fmt.Sprintf("0x%02X", h.CriticalWarning)},
		})
	}
}

func ruleNVMeUnsafeShutdowns(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		h := nvmeReadings(d)
		if h == nil || h.UnsafeShutdowns == 0 {
			continue
		}
		count, saturated := nvmeCount(h, "unsafeShutdowns", h.UnsafeShutdowns)
		cycles, _ := nvmeCount(h, "powerCycles", h.PowerCycles)
		title := b.n(h.UnsafeShutdowns, "recorded unsafe shutdown", "recorded unsafe shutdowns", "spegnimento anomalo registrato", "spegnimenti anomali registrati")
		if saturated {
			title = b.s("Unsafe shutdown counter exceeds the display range", "Il contatore degli spegnimenti anomali supera il limite di visualizzazione")
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaSistema(b.l),
			Source: SourceNVMe, Observation: ObservationHistorical, Confidence: ConfidenceHigh,
			Title:    title,
			Detail:   b.s("The controller recorded power losses without a shutdown notification. The count supplies no timestamps or evidence about active writes, a specific filesystem, or the cause.", "Il controller ha registrato perdite di alimentazione senza notifica di spegnimento. Il contatore non fornisce orari né evidenze su scritture in corso, uno specifico filesystem o la causa."),
			Action:   b.s("If the counter rises unexpectedly, compare it with the Windows system event log and check power or removal practices.", "Se il contatore aumenta senza spiegazione, confrontalo con il registro eventi di Windows e controlla l'alimentazione o le modalità di rimozione."),
			Evidence: map[string]string{"unsafeShutdowns": count, "powerCycles": cycles},
		})
	}
}

func ruleNVMeThermalHistory(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		h := nvmeReadings(d)
		if h == nil {
			continue
		}
		if h.CriticalTempTimeMin == 0 && h.WarningTempTimeMin == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaTermica(b.l),
			Source: SourceNVMe, Observation: ObservationHistorical, Confidence: ConfidenceHigh,
			Title:    b.s("Time recorded above a thermal threshold", "Tempo registrato sopra la soglia termica"),
			Detail:   b.f("The NVMe log records %d minutes in the warning range and %d minutes in the critical range. The counters measure thermal exposure. Performance throttling needs separate evidence.", "Il log NVMe riporta %d minuti nell'intervallo di avviso e %d minuti nell'intervallo critico. I contatori misurano l'esposizione termica. Per verificare una riduzione delle prestazioni servono altre evidenze.", h.WarningTempTimeMin, h.CriticalTempTimeMin),
			Action:   b.s("Check current temperatures and cooling if the counters increase.", "Controlla le temperature attuali e il raffreddamento se i contatori aumentano."),
			Evidence: map[string]string{"warningTempTimeMinutes": fmt.Sprint(h.WarningTempTimeMin), "criticalTempTimeMinutes": fmt.Sprint(h.CriticalTempTimeMin)},
		})
	}
}
