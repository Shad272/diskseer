//go:build windows

package collect

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/shad272/diskseer/internal/model"
)

func TestRefreshRejectsRemappedVolume(t *testing.T) {
	volume := model.Volume{
		DriveLetter: "E", ProbeIdentity: "ORIGINAL-VOLUME", FileSystem: "NTFS",
		HealthStatus: "Warning", OperationalStatus: "Full Repair Needed", SizeBytes: 100, FreeBytes: 4,
	}
	if checkVolumeIdentity(&volume, "") || volume.ReadError != "unavailable" {
		t.Fatal("an unavailable volume was accepted")
	}
	if !checkVolumeIdentity(&volume, "original-volume") || volume.ReadError != "" {
		t.Fatal("the same Windows mount was not recognized")
	}
	if checkVolumeIdentity(&volume, "DIFFERENT-VOLUME") || volume.ReadError != "stale" ||
		volume.FileSystem != "" || volume.OperationalStatus != "" || volume.HealthStatus != "" ||
		volume.SizeBytes != 0 || volume.FreeBytes != 0 || volume.ProbeIdentity != "ORIGINAL-VOLUME" {
		t.Fatal("readings about the old volume were still attached to a reused drive letter")
	}
}

func TestSATCommandBudgetAndRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if got := satCommandTimeout(ctx, deadline.Add(-5*time.Second)); got != 5 {
		t.Fatalf("remaining budget = %d, want 5", got)
	}
	if got := satCommandTimeout(ctx, deadline.Add(-500*time.Millisecond)); got != 0 {
		t.Fatalf("SAT command sent with less than 1 second left: %d", got)
	}
	if got := satCommandTimeout(ctx, deadline.Add(-25*time.Second)); got != satTimeoutSec {
		t.Fatalf("SAT timeout beyond driver limit: %d", got)
	}
	if !canTryAlternateHealthCommand(telemetryError{model.HealthUnsupported, ""}) ||
		canTryAlternateHealthCommand(telemetryError{model.HealthTemporaryError, ""}) ||
		canTryAlternateHealthCommand(telemetryError{model.HealthInvalidResponse, ""}) {
		t.Fatal("unexpected SAT fallback decision")
	}
}

// Refresh esiste per una sola ragione: essere abbastanza veloce da poter
// girare in un ciclo di pochi secondi. Se non lo fosse, tanto varrebbe
// richiamare Collect e la funzione non avrebbe motivo di esistere.
//
// Spento di default perché tocca l'hardware di questa macchina:
//
//	DISKSEER_PROBE=1 go test ./internal/collect/ -run Velocita -v
func TestVelocitaDiRefresh(t *testing.T) {
	if os.Getenv("DISKSEER_PROBE") == "" {
		t.Skip("diagnostico disattivato: impostare DISKSEER_PROBE=1")
	}

	inizio := time.Now()
	snap, err := Collect()
	if err != nil {
		t.Fatalf("raccolta iniziale: %v", err)
	}
	raccolta := time.Since(inizio)

	inizio = time.Now()
	Refresh(&snap)
	aggiornamento := time.Since(inizio)

	t.Logf("Collect: %v", raccolta.Round(time.Millisecond))
	t.Logf("Refresh: %v", aggiornamento.Round(time.Millisecond))
	t.Logf("rapporto: %.0fx più veloce", float64(raccolta)/float64(aggiornamento))

	if aggiornamento > time.Second {
		t.Errorf("Refresh ha impiegato %v: troppo per un ciclo di pochi secondi",
			aggiornamento.Round(time.Millisecond))
	}
}
