package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
)

// Vista tecnica: i contatori grezzi, disco per disco.
//
// Il referto normale nasconde questi numeri di proposito — chi porta il
// computer in assistenza non deve leggere una tabella SMART per sapere se il
// disco va sostituito. Ma il numero grezzo serve a due persone: a chi vuole
// controllare su cosa si basa il verdetto, e a chi deve confrontare la stessa
// macchina a distanza di mesi.
//
// Sono gli stessi dati che il programma ha già letto per decidere: qui non si
// interroga niente di nuovo, si mostra ciò che è già in memoria.

const larghezzaEtichetta = 24

func (p Printer) PrintDetails(s model.Snapshot) {
	l := p.Lang

	fmt.Fprintln(p.W)
	fmt.Fprintf(p.W, "  %s\n", p.c(bold, l.S("DRIVE DETAILS", "DETTAGLI DEI DISCHI")))

	if len(s.Disks) == 0 {
		fmt.Fprintf(p.W, "  %s\n\n", p.c(dim, l.S("no drives detected", "nessun disco rilevato")))
		return
	}

	for _, d := range s.Disks {
		p.intestazioneDisco(d)
		switch {
		case d.NVMe != nil:
			p.dettagliNVMe(*d.NVMe)
		case d.SMART != nil:
			p.dettagliSMART(*d.SMART)
		default:
			fmt.Fprintf(p.W, "    %s\n", p.c(dim, rules.StorageCoverage(d).Label(l)))
		}
	}
	fmt.Fprintln(p.W)
}

func (p Printer) intestazioneDisco(d model.Disk) {
	l := p.Lang
	media := d.MediaType
	if media == "" || media == "Unspecified" {
		media = "?"
	}

	segno := "  "
	if d.IsSystemDisk {
		segno = p.c(blue, "▸ ")
	}

	fmt.Fprintln(p.W)
	fmt.Fprintf(p.W, "  %s%s\n", segno, p.c(bold, d.Model))
	fmt.Fprintf(p.W, "    %s\n", p.c(dim, fmt.Sprintf("%s · %s · %.1f GiB · %s %s · %s",
		media, d.BusType, float64(d.SizeBytes)/(1024*1024*1024),
		l.S("device", "dispositivo"), d.DeviceID, rules.StorageCoverage(d).Label(l))))
	fmt.Fprintln(p.W)
}

// riga stampa un'etichetta e il suo valore incolonnati.
func (p Printer) riga(etichetta, valore string) {
	fmt.Fprintf(p.W, "      %-*s %s\n", larghezzaEtichetta, etichetta, valore)
}

func (p Printer) dettagliNVMe(h model.NVMeHealth) {
	l := p.Lang
	fmt.Fprintf(p.W, "    %s\n", p.c(dim, l.S("NVMe health log (page 0x02)",
		"registro di salute NVMe (pagina 0x02)")))

	p.riga(l.S("Critical warning", "Allarme critico"), p.allarmiNVMe(h))
	temperature := l.S("not reported", "non riportata")
	if h.CompositeTempReported || h.CompositeTempC != 0 {
		temperature = fmt.Sprintf("%d °C", h.CompositeTempC)
	}
	p.riga(l.S("Temperature", "Temperatura"), temperature)
	p.riga(l.S("Available spare", "Riserva disponibile"),
		fmt.Sprintf("%d %% (%s %d %%)", h.AvailableSparePct,
			l.S("threshold", "soglia"), h.AvailableSpareThreshPct))
	wear := fmt.Sprintf("%d %%", h.PercentageUsedPct)
	if h.PercentageUsedPct == 255 {
		wear = "≥255 %"
	}
	p.riga(l.S("Endurance used", "Endurance consumata"), wear)
	p.riga(l.S("Power-on hours", "Ore di accensione"), displayNVMeCounter(h, "powerOnHours", h.PowerOnHours))
	p.riga(l.S("Power cycles", "Accensioni"), displayNVMeCounter(h, "powerCycles", h.PowerCycles))
	p.riga(l.S("Unsafe shutdowns", "Spegnimenti bruschi"), displayNVMeCounter(h, "unsafeShutdowns", h.UnsafeShutdowns))

	p.riga(l.S("Media errors", "Errori di integrità"), displayNVMeCounter(h, "mediaErrors", h.MediaErrors))
	p.riga(l.S("Error log entries", "Voci nel registro errori"), displayNVMeCounter(h, "errorLogEntries", h.ErrorLogEntries))

	dataSize := func(key string, units uint64) string {
		if units == 0 {
			return l.S("not reported", "non riportati")
		}
		return counterPrefix(h, key) + fmt.Sprintf("%.2f TB", float64(units)*512*1000/1e12)
	}
	p.riga(l.S("Data written", "Dati scritti"), dataSize("dataUnitsWritten", h.DataUnitsWritten))
	p.riga(l.S("Data read", "Dati letti"), dataSize("dataUnitsRead", h.DataUnitsRead))

	p.riga(l.S("Above warning temp", "Sopra la soglia di avviso"),
		p.minuti(uint64(h.WarningTempTimeMin), yellow))
	p.riga(l.S("Above critical temp", "Sopra la soglia critica"),
		p.minuti(uint64(h.CriticalTempTimeMin), red))
}

func counterPrefix(h model.NVMeHealth, key string) string {
	for _, counter := range h.SaturatedCounters {
		if counter == key {
			return "≥"
		}
	}
	return ""
}

func displayNVMeCounter(h model.NVMeHealth, key string, value uint64) string {
	return counterPrefix(h, key) + fmt.Sprint(value)
}

// minuti highlights accumulated exposure above an NVMe temperature threshold.
func (p Printer) minuti(m uint64, colore string) string {
	s := fmt.Sprintf("%d min", m)
	if m > 0 {
		return p.c(colore, s)
	}
	return s
}

func (p Printer) allarmiNVMe(h model.NVMeHealth) string {
	l := p.Lang
	var attivi []string
	if h.SpareBelowThreshold() {
		attivi = append(attivi, l.S("spare below threshold", "scorta sotto soglia"))
	}
	if h.TemperatureAlarm() {
		attivi = append(attivi, l.S("temperature", "temperatura"))
	}
	if h.ReliabilityDegraded() {
		attivi = append(attivi, l.S("reliability degraded", "affidabilità degradata"))
	}
	if h.ReadOnly() {
		attivi = append(attivi, l.S("read-only", "sola lettura"))
	}
	if h.BackupFailed() {
		attivi = append(attivi, l.S("volatile memory backup failed", "backup della memoria volatile non riuscito"))
	}
	if h.CriticalWarning&(1<<5) != 0 {
		attivi = append(attivi, l.S("persistent memory region", "area di memoria persistente"))
	}
	if unknown := h.CriticalWarning & 0xc0; unknown != 0 {
		attivi = append(attivi, l.F("unrecognized bits: 0x%02X", "bit non riconosciuti: 0x%02X", unknown))
	}
	if len(attivi) == 0 {
		return p.c(green, l.S("none", "nessuno"))
	}
	return p.c(red, strings.Join(attivi, ", "))
}

func (p Printer) dettagliSMART(s model.SMARTData) {
	l := p.Lang
	fmt.Fprintf(p.W, "    %s\n", p.c(dim, l.S("SMART attributes", "attributi SMART")))
	fmt.Fprintf(p.W, "      %s\n", p.c(dim, fmt.Sprintf("%-4s %-30s %5s %5s %14s",
		"ID", l.S("Attribute", "Attributo"), l.S("Cur", "Att"),
		l.S("Wst", "Peg"), l.S("Raw value", "Valore grezzo"))))

	// Ordinati per identificativo: la stessa macchina riletta fra sei mesi deve
	// produrre le righe nello stesso ordine, altrimenti confrontare due letture
	// diventa un lavoro manuale.
	attributi := append([]model.SMARTAttribute(nil), s.Attributes...)
	sort.Slice(attributi, func(i, j int) bool { return attributi[i].ID < attributi[j].ID })

	for _, a := range attributi {
		fmt.Fprintf(p.W, "      %-4d %-30s %5d %5d %14d\n",
			a.ID, trunc(a.Name, 30), a.Current, a.Worst, a.Raw)
	}
}
