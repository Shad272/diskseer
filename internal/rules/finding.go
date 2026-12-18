package rules

import (
	"fmt"
	"strconv"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
)

type Severity int

const (
	SevOK Severity = iota
	SevInfo
	SevWarn
	SevCritical
)

func (s Severity) Label(l i18n.Lingua) string {
	switch s {
	case SevCritical:
		return l.S("CRITICAL", "CRITICO")
	case SevWarn:
		return l.S("WARNING", "ATTENZIONE")
	case SevInfo:
		return l.S("INFO", "INFO")
	default:
		return l.S("OK", "OK")
	}
}

func (s Severity) String() string { return s.Label(i18n.EN) }

// Slug è la forma della severità utilizzabile come classe CSS.
func (s Severity) Slug() string {
	switch s {
	case SevCritical:
		return "critical"
	case SevWarn:
		return "warn"
	case SevInfo:
		return "info"
	default:
		return "ok"
	}
}

// Finding è un verdetto, non una misura. Ogni campo ha un compito preciso:
//
//	Title    -> cosa c'è che non va, in una riga
//	Detail   -> perché lo sappiamo, con i numeri dentro
//	Action   -> cosa deve fare chi legge
//	Evidence -> i dati grezzi, per chi vuole verificare
//
// Un verdetto senza Action non serve a niente: è quello che già fanno tutti
// gli altri programmi di diagnostica.
type Finding struct {
	Severity    Severity          `json:"severity"`
	Area        string            `json:"area"`
	Target      string            `json:"target"`
	Title       string            `json:"title"`
	Detail      string            `json:"detail"`
	Action      string            `json:"action"`
	Evidence    map[string]string `json:"evidence,omitempty"`
	Source      EvidenceSource    `json:"source,omitempty"`
	Observation Observation       `json:"observation,omitempty"`
	Confidence  Confidence        `json:"confidence,omitempty"`
	DeviceIndex *uint32           `json:"deviceIndex,omitempty"`

	// SuiLimiti distingue i verdetti che parlano della diagnosi stessa da
	// quelli che parlano della macchina. Serve a ordinarli, e sta qui invece
	// di essere dedotto dall'area perché l'area è un'etichetta tradotta:
	// confrontare testo mostrato all'utente per prendere decisioni è il modo
	// più rapido di rompere un programma il giorno che si cambia una parola.
	SuiLimiti bool `json:"limitation,omitempty"`
}

type EvidenceSource string

const (
	SourceWindows    EvidenceSource = "windows"
	SourceNVMe       EvidenceSource = "nvme"
	SourceATA        EvidenceSource = "ata_smart"
	SourceSAT        EvidenceSource = "sat_smart"
	SourceCollection EvidenceSource = "collection"
)

func (s EvidenceSource) Label(l i18n.Lingua) string {
	switch s {
	case SourceWindows:
		return "Windows"
	case SourceNVMe:
		return "NVMe SMART / Health"
	case SourceATA:
		return "ATA SMART"
	case SourceSAT:
		return "ATA SMART (SAT)"
	case SourceCollection:
		return l.S("Data collection", "Acquisizione dati")
	default:
		return ""
	}
}

type Observation string

const (
	ObservationCurrent     Observation = "current"
	ObservationHistorical  Observation = "historical"
	ObservationContext     Observation = "context"
	ObservationUnavailable Observation = "unavailable"
	ObservationStale       Observation = "stale"
)

func (o Observation) Label(l i18n.Lingua) string {
	switch o {
	case ObservationCurrent:
		return l.S("Current reading", "Lettura attuale")
	case ObservationHistorical:
		return l.S("Historical counter", "Contatore storico")
	case ObservationContext:
		return l.S("Context", "Contesto")
	case ObservationUnavailable:
		return l.S("Unavailable", "Dati indisponibili")
	case ObservationStale:
		return l.S("Previous reading", "Lettura precedente")
	default:
		return ""
	}
}

type Confidence string

const (
	ConfidenceHigh    Confidence = "high"
	ConfidenceLimited Confidence = "limited"
)

func (c Confidence) Label(l i18n.Lingua) string {
	switch c {
	case ConfidenceHigh:
		return l.S("High confidence", "Affidabilità alta")
	case ConfidenceLimited:
		return l.S("Limited confidence", "Affidabilità limitata")
	default:
		return ""
	}
}

func (f Finding) String() string {
	return fmt.Sprintf("[%s] %s - %s", f.Severity, f.Area, f.Title)
}

// builder raccoglie i verdetti e porta con sé la lingua, così ogni regola può
// scrivere le proprie frasi senza doversela passare in giro.
type builder struct {
	out []Finding
	l   i18n.Lingua
}

func (b *builder) add(f Finding) { b.out = append(b.out, f) }

func (b *builder) addDisk(d model.Disk, f Finding) {
	f.Target = d.Model
	if d.DeviceID != "" {
		if index, err := strconv.ParseUint(d.DeviceID, 10, 32); err == nil {
			value := uint32(index)
			f.DeviceIndex = &value
		}
	}
	if (d.ReadError != "" || d.HealthAvailability == model.HealthStale) && f.Observation == ObservationCurrent {
		f.Observation = ObservationStale
		f.Confidence = ConfidenceLimited
	}
	b.add(f)
}

func ataSource(d model.Disk) EvidenceSource {
	if d.HealthSource == string(SourceSAT) || (d.HealthSource == "" && d.BusType == "USB") {
		return SourceSAT
	}
	return SourceATA
}

// Scorciatoie perché le regole restino leggibili: b.s, b.f e b.n al posto di
// b.l.S, b.l.F e b.l.N.
func (b *builder) s(en, it string) string { return b.l.S(en, it) }

func (b *builder) f(en, it string, args ...any) string { return b.l.F(en, it, args...) }

func (b *builder) n(v uint64, enSing, enPlur, itSing, itPlur string) string {
	return b.l.N(v, enSing, enPlur, itSing, itPlur)
}
