package rules

import (
	"strings"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
)

// Coverage describes the direct data used in the diagnosis, independently of
// findings. Verified means the expected data was read, not that a disk is safe.
type Coverage string

const (
	CoverageVerified    Coverage = "verified"
	CoveragePartial     Coverage = "partial"
	CoverageUnverified  Coverage = "unverified"
	CoverageUnsupported Coverage = "unsupported"
	CoverageDenied      Coverage = "access_denied"
	CoverageInvalid     Coverage = "invalid_response"
	CoverageTemporary   Coverage = "temporary_error"
	CoverageStale       Coverage = "stale"
)

func (c Coverage) Label(l i18n.Lingua) string {
	switch c {
	case CoverageVerified:
		return l.S("Telemetry verified", "Telemetria verificata")
	case CoveragePartial:
		return l.S("Partial telemetry", "Telemetria parziale")
	case CoverageUnsupported:
		return l.S("Direct telemetry unsupported", "Telemetria diretta non supportata")
	case CoverageDenied:
		return l.S("Access denied", "Accesso negato")
	case CoverageInvalid:
		return l.S("Invalid response", "Risposta non valida")
	case CoverageTemporary:
		return l.S("Temporary read error", "Errore temporaneo di lettura")
	case CoverageStale:
		return l.S("Previous readings only", "Solo letture precedenti")
	default:
		return l.S("Unverified", "Non verificato")
	}
}

func StorageCoverage(d model.Disk) Coverage {
	if d.ReadError != "" && (d.HealthAvailability == "" || d.HealthAvailability == model.HealthAvailable) {
		return CoverageStale
	}
	switch d.HealthAvailability {
	case model.HealthStale:
		return CoverageStale
	case model.HealthUnsupported:
		return CoverageUnsupported
	case model.HealthAccessDenied:
		return CoverageDenied
	case model.HealthInvalidResponse:
		return CoverageInvalid
	case model.HealthTemporaryError:
		return CoverageTemporary
	case model.HealthUnavailable:
		return CoverageUnverified
	case "", model.HealthAvailable:
		// Check the evidence below.
	default:
		return CoverageInvalid
	}
	if !consistentHealthSource(d) {
		return CoverageInvalid
	}
	if h := d.NVMe; h != nil {
		if !validSpare(h) || h.PercentageUsedPct < 0 || h.PercentageUsedPct > 255 || !validNVMeSaturation(h) {
			return CoverageInvalid
		}
		below := h.AvailableSparePct < h.AvailableSpareThreshPct
		sparse := h.CriticalWarning == 0 && h.AvailableSparePct == 0 && h.AvailableSpareThreshPct == 0 && h.PowerOnHours == 0 && h.PowerCycles == 0 && h.MediaErrors == 0 && h.PercentageUsedPct == 0
		if h.CriticalWarning&0xc0 != 0 || below != h.SpareBelowThreshold() || sparse {
			return CoveragePartial
		}
		return CoverageVerified
	}
	if d.SMART != nil && len(d.SMART.Attributes) > 0 {
		if !validSMART(d.SMART) {
			return CoverageInvalid
		}
		_, reallocated := d.SMART.Raw(model.SMARTReallocatedSectors)
		_, pending := d.SMART.Raw(model.SMARTPendingSectors)
		_, offline := d.SMART.Raw(model.SMARTOfflineUncorrect)
		if isHDD(d) && reallocated && pending && offline {
			return CoverageVerified
		}
		return CoveragePartial
	}
	return CoverageUnverified
}

func consistentHealthSource(d model.Disk) bool {
	if d.NVMe != nil && d.SMART != nil {
		return false
	}
	switch d.HealthSource {
	case "":
		return true
	case string(SourceNVMe):
		return d.SMART == nil
	case string(SourceATA), string(SourceSAT):
		return d.NVMe == nil
	default:
		return false
	}
}

// Previous, internally consistent data can still explain earlier findings.
// Collector failure states disqualify direct readings attached to the record.
func directTelemetryUsable(d model.Disk) bool {
	switch d.HealthAvailability {
	case "", model.HealthAvailable, model.HealthStale:
		return consistentHealthSource(d)
	default:
		return false
	}
}

func HasIncompleteCoverage(s model.Snapshot) bool {
	if len(s.Disks) == 0 || len(s.CollectionNotes) > 0 {
		return true
	}
	for _, d := range s.Disks {
		if StorageCoverage(d) != CoverageVerified {
			return true
		}
	}
	for _, v := range s.Volumes {
		if v.ReadError != "" || v.SizeBytes == 0 || v.FreeBytes > v.SizeBytes {
			return true
		}
		level, uncertain := volumeRepairStatus(v)
		if uncertain {
			return true
		}
		switch strings.ToLower(v.HealthStatus) {
		case "healthy", "warning", "unhealthy":
			continue
		}
		if level == volumeRepairUnknown {
			return true
		}
	}
	return false
}

func ruleStorageCoverage(s model.Snapshot, b *builder) {
	for _, d := range s.Disks {
		coverage := StorageCoverage(d)
		if coverage == CoverageVerified || coverage == CoverageStale {
			continue
		}

		action := b.s("Verify missing checks separately with a supported connection or the manufacturer's diagnostic tool.", "Verifica i controlli mancanti separatamente con un collegamento supportato o lo strumento diagnostico del produttore.")
		if coverage == CoverageDenied && !s.Elevated {
			action = b.s("If firmware telemetry is needed, retry from a terminal you opened as administrator.", "Se ti serve la telemetria del dispositivo, riprova da un terminale aperto come amministratore.")
		}
		if coverage == CoverageTemporary {
			action = b.s("Retry the scan and check whether Windows still lists the device.", "Ripeti la scansione e controlla se Windows elenca ancora il dispositivo.")
		}
		b.addDisk(d, Finding{
			Severity: SevInfo, Area: areaDiagnosi(b.l), SuiLimiti: true,
			Source: SourceCollection, Observation: ObservationUnavailable,
			Title:    coverage.Label(b.l),
			Detail:   b.s("Some direct storage checks could not be completed. Findings use the available measurements.", "Alcuni controlli diretti del dispositivo sono rimasti incompleti. Le segnalazioni usano le misure disponibili."),
			Action:   action,
			Evidence: map[string]string{"coverage": string(coverage)},
		})
	}
}
