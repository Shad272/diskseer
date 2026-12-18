package collect

import "github.com/shad272/diskseer/internal/model"

// Normalize elimina i falsi dati dai contatori grezzi.
//
// Windows non ha un modo per dire "questo contatore non lo so": per i valori
// che il driver non fornisce restituisce zero, esattamente come farebbe per
// un valore realmente pari a zero. Se lo prendessimo alla lettera, il
// programma direbbe "usura 0%, temperatura massima 0 C" su dischi che quei
// dati non li hanno mai comunicati — cioè proprio la bugia che questo
// progetto esiste per non raccontare.
//
// Qui si recupera l'informazione dove è recuperabile con certezza. Dove non
// lo è, il valore resta com'è e il limite va documentato: inventarsi una
// regola per indovinare sarebbe peggio del dato mancante.
func Normalize(s *model.Snapshot) {
	for i := range s.Disks {
		d := &s.Disks[i]

		// The Windows reliability provider uses zero for an unavailable peak.
		if d.TemperatureMaxC != nil && *d.TemperatureMaxC == 0 {
			d.TemperatureMaxC = nil
		}

		// L'usura misura il consumo delle celle di memoria flash: su un disco
		// meccanico non significa niente.
		if d.WearPercent != nil && !isFlash(*d) {
			d.WearPercent = nil
		}

		// Dietro un ponte USB il valore va scartato anche quando il disco è a
		// stato solido. Il motivo è che quel numero non arriva dal disco:
		// arriva dai contatori che Windows raccoglie sul *ponte*, e il ponte
		// non sa nulla dell'usura delle celle che ha dietro. Restituisce zero
		// perché è il riempitivo, non perché il disco sia nuovo.
		//
		// È una sottigliezza che il codice aveva perso nel momento in cui
		// isFlash ha imparato a riconoscere gli SSD dietro i ponti: da lì uno
		// zero privo di significato ha ricominciato a passare per una misura.
		if d.BusType == "USB" {
			d.WearPercent = nil
		}
	}
}

// Keep provider wear only when the transport or media type identifies flash.
// Vendor-specific SMART IDs cannot establish media type.
func isFlash(d model.Disk) bool {
	return d.MediaType == "SSD" || d.BusType == "NVMe"
}
