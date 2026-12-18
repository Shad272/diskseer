package report

import (
	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
)

// statoDisco usa le regole della diagnosi: il giudizio generico di Windows
// non deve nascondere gli allarmi letti direttamente dal dispositivo.
func statoDisco(d model.Disk, l i18n.Lingua) (string, rules.Severity) {
	fs := rules.Run(model.Snapshot{Elevated: true, Disks: []model.Disk{d}}, l)
	sev := rules.Overall(fs)
	coverage := rules.StorageCoverage(d)
	if sev >= rules.SevWarn {
		if coverage == rules.CoverageStale {
			return sev.Label(l) + " · " + coverage.Label(l), sev
		}
		return sev.Label(l), sev
	}
	if coverage != rules.CoverageVerified {
		return coverage.Label(l), rules.SevInfo
	}
	return l.S("No active warnings", "Nessun avviso attivo"), rules.SevOK
}
