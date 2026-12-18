package rules

import (
	"fmt"

	"github.com/shad272/diskseer/internal/model"
)

func validSMART(s *model.SMARTData) bool {
	if len(s.Attributes) > 30 {
		return false
	}
	var seen [256]bool
	for _, a := range s.Attributes {
		if a.ID == 0 || a.Raw >= 1<<48 || seen[a.ID] {
			return false
		}
		seen[a.ID] = true
	}
	return true
}

func smartReadings(d model.Disk) *model.SMARTData {
	if d.SMART == nil || !directTelemetryUsable(d) || !validSMART(d.SMART) {
		return nil
	}
	return d.SMART
}

// ATA does not standardize the meanings and encodings of raw SMART attributes.
// These common HDD interpretations do not extend to SSDs or unclassified media.
func conventionalHDDAttr(d model.Disk, id uint8) (uint64, bool) {
	if !isHDD(d) {
		return 0, false
	}
	data := smartReadings(d)
	if data == nil {
		return 0, false
	}
	return data.Raw(id)
}

func ruleSMARTPendingSectors(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		n, ok := conventionalHDDAttr(d, model.SMARTPendingSectors)
		if !ok || n == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevCritical, Area: areaDisco(b.l),
			Source: ataSource(d), Observation: ObservationCurrent, Confidence: ConfidenceLimited,
			Title:    b.n(n, "sector reported pending reallocation", "sectors reported pending reallocation", "settore segnalato in attesa di rimappatura", "settori segnalati in attesa di rimappatura"),
			Detail:   b.s("On conventional HDDs, SMART attribute 197 reports sectors awaiting re-evaluation after read errors. The layout is vendor-specific, and the count cannot identify affected files or predict failure.", "Sugli HDD convenzionali l'attributo SMART 197 indica settori in attesa di verifica dopo errori di lettura. Il formato dipende dal produttore e il conteggio non identifica file coinvolti né prevede il guasto."),
			Action:   b.s("Copy important data first. Verify the reading against model documentation before any full scan, defragmentation or repair.", "Copia prima i dati importanti. Verifica la lettura con la documentazione del modello prima di scansioni complete, deframmentazione o riparazioni."),
			Evidence: map[string]string{"attribute197": fmt.Sprint(n)},
		})
	}
}

func ruleSMARTOfflineUncorrectable(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		n, ok := conventionalHDDAttr(d, model.SMARTOfflineUncorrect)
		if !ok || n == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: ataSource(d), Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.n(n, "uncorrectable result recorded by offline checks", "uncorrectable results recorded by offline checks", "errore non corretto registrato durante controlli offline", "errori non corretti registrati durante controlli offline"),
			Detail:   b.s("On conventional HDDs, SMART attribute 198 commonly records sectors that an offline check could not read. Its meaning varies by model, and it may overlap with pending sectors.", "Sugli HDD convenzionali l'attributo SMART 198 indica di solito settori illeggibili durante un controllo offline. Il significato varia in base al modello e i settori possono coincidere con quelli in attesa."),
			Action:   b.s("Verify a separate backup and confirm the reading before intensive tests. Repeated read errors warrant prompt attention.", "Verifica un backup separato e conferma la lettura prima dei controlli intensivi. Errori ripetuti richiedono attenzione tempestiva."),
			Evidence: map[string]string{"attribute198": fmt.Sprint(n)},
		})
	}
}

func ruleSMARTReallocatedSectors(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		n, ok := conventionalHDDAttr(d, model.SMARTReallocatedSectors)
		if !ok || n == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevWarn, Area: areaDisco(b.l),
			Source: ataSource(d), Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.n(n, "reported reallocated sector", "reported reallocated sectors", "settore riallocato segnalato", "settori riallocati segnalati"),
			Detail:   b.s("On conventional HDDs, SMART attribute 5 commonly records sectors replaced with spares. The raw count alone gives neither remaining spare capacity nor the rate of deterioration.", "Sugli HDD convenzionali l'attributo SMART 5 indica di solito settori sostituiti con settori di riserva. Il valore grezzo da solo non indica la riserva rimanente né il ritmo di deterioramento."),
			Action:   b.s("Verify backups and compare with a later reading. If the count increases or reads fail, prioritize copying important data.", "Verifica i backup e confronta il conteggio con una lettura successiva. Se aumenta o si verificano errori di lettura, dai priorità alla copia dei dati importanti."),
			Evidence: map[string]string{"attribute5": fmt.Sprint(n)},
		})
	}
}

func ruleSMARTCRCErrors(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		data := smartReadings(d)
		if data == nil {
			continue
		}
		n, ok := data.Raw(model.SMARTCRCErrors)
		if !ok || n == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaCollegamento(b.l),
			Source: ataSource(d), Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.n(n, "historical transfer error reported", "historical transfer errors reported", "errore di trasmissione storico segnalato", "errori di trasmissione storici segnalati"),
			Detail:   b.s("SMART attribute 199 commonly records interface CRC errors. A cumulative value can include earlier connections and gives no evidence of when the errors occurred or which component caused them.", "L'attributo SMART 199 indica di solito errori CRC dell'interfaccia. Il totale può includere collegamenti precedenti e non indica quando si sono verificati né quale componente li abbia causati."),
			Action:   b.s("Compare the counter over time. If it rises or disconnections recur, check the cable, connector, port or adapter appropriate to the device.", "Confronta il contatore nel tempo. Se aumenta o le disconnessioni si ripetono, controlla cavo, connettore, porta o adattatore appropriati per il dispositivo."),
			Evidence: map[string]string{"attribute199": fmt.Sprint(n)},
		})
	}
}

func ruleSMARTSpinRetry(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		n, ok := conventionalHDDAttr(d, model.SMARTSpinRetry)
		if !ok || n == 0 {
			continue
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaDisco(b.l),
			Source: ataSource(d), Observation: ObservationHistorical, Confidence: ConfidenceLimited,
			Title:    b.n(n, "reported spin-up retry", "reported spin-up retries", "tentativo di avvio della rotazione ripetuto", "tentativi di avvio della rotazione ripetuti"),
			Detail:   b.s("SMART attribute 10 commonly records spin-up retries on HDDs. A rise may warrant checking the drive or its supply.", "Sugli HDD l'attributo SMART 10 indica di solito tentativi ripetuti di avvio della rotazione. Un aumento può giustificare un controllo del disco o dell'alimentazione."),
			Action:   b.s("Verify backups and compare this value over time, especially if the drive fails to start.", "Verifica i backup e confronta il valore nel tempo, soprattutto se il disco fatica ad avviarsi."),
			Evidence: map[string]string{"attribute10": fmt.Sprint(n)},
		})
	}
}
