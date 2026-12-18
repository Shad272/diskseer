//go:build windows

package collect

import (
	"context"
	"os"
	"syscall"
	"testing"

	"github.com/shad272/diskseer/internal/model"
)

// Diagnostico, non collaudo: interroga i dischi veri di questa macchina e
// riporta cosa risponde ognuno. Serve quando una lettura fallisce e bisogna
// capire a che livello — apertura, permessi, rifiuto del disco.
//
// È spento di default perché avvia PowerShell e tocca l'hardware: un test che
// dipende dalla macchina su cui gira non può stare nella suite normale.
//
//	DISKSEER_PROBE=1 go test ./internal/collect/ -run Probe -v
func TestProbeSMART(t *testing.T) {
	if os.Getenv("DISKSEER_PROBE") == "" {
		t.Skip("diagnostico disattivato: impostare DISKSEER_PROBE=1 per eseguirlo")
	}

	snap, err := collect()
	if err != nil {
		t.Fatalf("raccolta fallita: %v", err)
	}
	vie := []struct {
		nome string
		fn   func(syscall.Handle, string) (*model.SMARTData, error)
	}{
		{"ATA diretto", leggiAttributiSMART},
		{"SAT (ponte USB)", func(h syscall.Handle, _ string) (*model.SMARTData, error) {
			return readSMARTOnSAT(context.Background(), h)
		}},
	}

	for _, d := range snap.Disks {
		t.Logf("=== disco %s: %s [%s] ===", d.DeviceID, d.Model, d.BusType)
		for _, via := range vie {
			var data *model.SMARTData
			err := withDevice(d.DeviceID, passThroughAccess, func(h syscall.Handle) error {
				var probeErr error
				data, probeErr = via.fn(h, d.DeviceID)
				return probeErr
			})
			if err != nil {
				t.Logf("  %-16s FALLITO: %v", via.nome, err)
				continue
			}
			t.Logf("  %-16s OK: %d attributi", via.nome, len(data.Attributes))
			for _, a := range data.Attributes {
				t.Logf("      %3d  %-42s cur=%3d worst=%3d raw=%d",
					a.ID, a.Name, a.Current, a.Worst, a.Raw)
			}
			break
		}
	}
}
