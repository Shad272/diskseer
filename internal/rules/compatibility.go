package rules

import "github.com/shad272/diskseer/internal/model"

func ruleCollectionNotes(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		if StorageCoverage(d) == CoverageStale {
			b.addDisk(d, staleFinding(b))
		}
	}
	for _, v := range s.Volumes {
		if v.ReadError != "" {
			f := staleFinding(b)
			f.Target = volumeTarget(b.l, v.DriveLetter)
			b.add(f)
		}
	}
	if len(s.CollectionNotes) == 0 {
		return
	}
	b.add(Finding{Severity: SevInfo, SuiLimiti: true, Area: areaDiagnosi(b.l), Target: "diskseer",
		Source: SourceCollection, Observation: ObservationUnavailable,
		Title:  b.s("Compatibility inventory: some checks are unavailable", "Inventario compatibile: alcuni controlli non sono disponibili"),
		Detail: b.s("Windows returned an incomplete inventory. WMI can supply basic device and volume data. Drive type, filesystem health and some counters may be unknown.", "Windows ha restituito un inventario incompleto. WMI può integrare i dati di base dei dispositivi e dei volumi. Tipo di disco, salute del filesystem e alcuni contatori possono restare sconosciuti."),
		Action: b.s("Use the available measurements and verify missing checks separately. Missing data does not indicate a healthy disk.", "Usa le misure disponibili e verifica separatamente i controlli mancanti. L'assenza di dati non indica un disco sano.")})
}

func staleFinding(b *builder) Finding {
	return Finding{Severity: SevInfo, SuiLimiti: true, Area: areaDiagnosi(b.l),
		Source: SourceCollection, Observation: ObservationStale,
		Title:  b.s("Refresh failed", "Aggiornamento fallito"),
		Detail: b.s("The current reading is unavailable. Some data and findings may refer to an earlier reading.", "La lettura attuale è indisponibile. Alcuni dati e segnalazioni possono riferirsi a una lettura precedente."),
		Action: b.s("Check the connection and run the diagnosis again.", "Controlla il collegamento e ripeti la diagnosi.")}
}
