package report

import (
	"strings"
	"testing"

	"github.com/shad272/diskseer/internal/i18n"
	"github.com/shad272/diskseer/internal/model"
	"github.com/shad272/diskseer/internal/rules"
)

func TestDriveStatusUsesDiagnosticFindings(t *testing.T) {
	cases := []struct {
		name string
		disk model.Disk
		sev  rules.Severity
	}{
		{"pending sectors despite Windows Healthy", model.Disk{MediaType: "HDD", BusType: "SATA", HealthStatus: "Healthy", SMART: &model.SMARTData{Attributes: []model.SMARTAttribute{{ID: model.SMARTPendingSectors, Raw: 3}}}}, rules.SevCritical},
		{"NVMe historical media errors without warning bits", model.Disk{BusType: "NVMe", HealthStatus: "Healthy", NVMe: &model.NVMeHealth{MediaErrors: 5, AvailableSparePct: 100, AvailableSpareThreshPct: 10}}, rules.SevWarn},
		{"missing counters", model.Disk{HealthStatus: "Healthy"}, rules.SevInfo},
		{"empty SMART response", model.Disk{HealthStatus: "Healthy", SMART: &model.SMARTData{}}, rules.SevInfo},
		{"partial SMART", model.Disk{MediaType: "HDD", BusType: "SATA", HealthStatus: "Healthy", SMART: &model.SMARTData{Attributes: []model.SMARTAttribute{{ID: model.SMARTPendingSectors}}}}, rules.SevInfo},
	}
	for _, c := range cases {
		for _, l := range []i18n.Lingua{i18n.EN, i18n.IT} {
			t.Run(c.name+l.S("/en", "/it"), func(t *testing.T) {
				label, sev := statoDisco(c.disk, l)
				if sev != c.sev {
					t.Fatalf("status = %q (%v), want %v", label, sev, c.sev)
				}
				p := Printer{Lang: l}
				if got := p.saluteDisco(c.disk); got != label {
					t.Errorf("live status = %q, expected %q", got, label)
				}
			})
		}
	}
}

func TestStaleCriticalReadingsStayCriticalAndAreLabelled(t *testing.T) {
	d := model.Disk{ReadError: "unavailable", NVMe: &model.NVMeHealth{CriticalWarning: 4}}
	label, sev := statoDisco(d, i18n.EN)
	if sev != rules.SevCritical || !strings.Contains(label, "Previous readings") {
		t.Fatalf("misleading stale status %q %v", label, sev)
	}
	fs := rules.Run(model.Snapshot{Disks: []model.Disk{d}}, i18n.EN)
	if len(fs) == 0 || !fs[0].SuiLimiti {
		t.Fatal("stale readings limitation must precede diagnosis")
	}
}
