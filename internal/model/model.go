// Package model contiene i tipi condivisi fra raccolta dati e motore di regole.
//
// Regola di progetto: ogni valore che il sistema può non fornire è un
// puntatore. Un contatore a zero descrive soltanto la misura raccolta.
package model

import (
	"fmt"
	"strings"
	"time"
)

type Snapshot struct {
	SchemaVersion   int       `json:"schemaVersion,omitempty"`
	Redacted        bool      `json:"redacted,omitempty"`
	CollectionNotes []string  `json:"collectionNotes,omitempty"`
	Time            time.Time `json:"time"`
	Elevated        bool      `json:"elevated"`
	System          System    `json:"system"`
	Disks           []Disk    `json:"disks"`
	Volumes         []Volume  `json:"volumes"`
	Battery         *Battery  `json:"battery,omitempty"`
	Thermals        []Thermal `json:"thermals,omitempty"`
}

const SnapshotSchema = 2

// HealthAvailability describes acquisition of the direct device telemetry.
// An empty value represents a snapshot from an older version.
type HealthAvailability string

const (
	HealthAvailable       HealthAvailability = "available"
	HealthUnsupported     HealthAvailability = "unsupported"
	HealthAccessDenied    HealthAvailability = "access_denied"
	HealthInvalidResponse HealthAvailability = "invalid_response"
	HealthTemporaryError  HealthAvailability = "temporary_error"
	HealthUnavailable     HealthAvailability = "unavailable"
	HealthStale           HealthAvailability = "stale"
)

type System struct {
	Manufacturer string    `json:"manufacturer"`
	Model        string    `json:"model"`
	OS           string    `json:"os"`
	OSVersion    string    `json:"osVersion"`
	CPU          string    `json:"cpu"`
	Cores        int       `json:"cores"`
	Threads      int       `json:"threads"`
	RAMBytes     uint64    `json:"ramBytes"`
	Chassis      string    `json:"chassis"`
	LastBoot     time.Time `json:"lastBoot"`
}

type Disk struct {
	ProbeIdentity      [16]byte           `json:"-"` // In-memory continuity check for live device handles.
	HealthAvailability HealthAvailability `json:"healthAvailability,omitempty"`
	HealthSource       string             `json:"healthSource,omitempty"`
	ReadError          string             `json:"readError,omitempty"`
	DeviceID           string             `json:"deviceId"`
	Model              string             `json:"model"`
	MediaType          string             `json:"mediaType"` // HDD, SSD, Unspecified
	BusType            string             `json:"busType"`   // SATA, NVMe, USB
	HealthStatus       string             `json:"healthStatus"`
	SizeBytes          uint64             `json:"sizeBytes"`
	IsSystemDisk       bool               `json:"isSystemDisk"`

	// Contatori di affidabilità: richiedono privilegi di amministratore.
	// Restano nil quando il tool gira senza elevazione.
	TemperatureC     *int    `json:"temperatureC,omitempty"`
	TemperatureMaxC  *int    `json:"temperatureMaxC,omitempty"`
	WearPercent      *int    `json:"wearPercent,omitempty"`
	PowerOnHours     *uint64 `json:"powerOnHours,omitempty"`
	StartStopCycles  *uint64 `json:"startStopCycles,omitempty"`
	ReadErrorsTotal  *uint64 `json:"readErrorsTotal,omitempty"`
	ReadErrorsUncorr *uint64 `json:"readErrorsUncorrected,omitempty"`
	WriteErrTotal    *uint64 `json:"writeErrorsTotal,omitempty"`
	WriteErrUncorr   *uint64 `json:"writeErrorsUncorrected,omitempty"`

	// NVMe è popolato solo per i dischi NVMe interrogati con successo.
	NVMe *NVMeHealth `json:"nvme,omitempty"`

	// SMART è popolato solo per i dischi SATA interrogati con successo.
	SMART *SMARTData `json:"smart,omitempty"`
}

type Volume struct {
	ProbeIdentity string `json:"-"` // Local mount continuity check. Never a snapshot identifier.
	ReadError     string `json:"readError,omitempty"`
	DriveLetter   string `json:"driveLetter"`
	FileSystem    string `json:"fileSystem"`
	HealthStatus  string `json:"healthStatus"`
	// OperationalStatus dice *quale* riparazione serve: e' la differenza fra
	// segnalare un problema e saper dire cosa farci.
	OperationalStatus string `json:"operationalStatus,omitempty"`
	SizeBytes         uint64 `json:"sizeBytes"`
	FreeBytes         uint64 `json:"freeBytes"`
}

func (v Volume) FreePercent() float64 {
	if v.SizeBytes == 0 {
		return 0
	}
	return float64(v.FreeBytes) / float64(v.SizeBytes) * 100
}

type Battery struct {
	Name           string `json:"name"`
	ChargePercent  *int   `json:"chargePercent,omitempty"`
	DesignCapacity *int   `json:"designCapacity,omitempty"`
	FullCapacity   *int   `json:"fullCapacity,omitempty"`
	CycleCount     *int   `json:"cycleCount,omitempty"`
}

// HealthPercent restituisce la capacità residua rispetto a quella di
// progetto, e false se i dati non bastano a calcolarla.
func (b Battery) HealthPercent() (float64, bool) {
	if b.DesignCapacity == nil || b.FullCapacity == nil || *b.DesignCapacity <= 0 {
		return 0, false
	}
	return float64(*b.FullCapacity) / float64(*b.DesignCapacity) * 100, true
}

type Thermal struct {
	Name    string  `json:"name"`
	Celsius float64 `json:"celsius"`
}

// NVMeHealth è la pagina di log 0x02 "SMART / Health Information", letta
// parlando direttamente al disco.
//
// Windows, tramite Get-StorageReliabilityCounter, per gli NVMe non fornisce
// né ore di accensione né contatori di errore: proprio i due dati che dicono
// se un disco sta morendo. Questa struttura li recupera alla fonte.
//
// Counters exceeding the JSON model's uint64 range are saturated and marked
// in SaturatedCounters. Such a value must not be used to calculate a delta.
type NVMeHealth struct {
	SaturatedCounters []string `json:"saturatedCounters,omitempty"`
	// CriticalWarning contains the active conditions reported by the controller.
	CriticalWarning uint8 `json:"criticalWarning"`

	CompositeTempC          int  `json:"compositeTempC"`
	CompositeTempReported   bool `json:"compositeTempReported,omitempty"`
	AvailableSparePct       int  `json:"availableSparePct"`
	AvailableSpareThreshPct int  `json:"availableSpareThresholdPct"`
	PercentageUsedPct       int  `json:"percentageUsedPct"`

	DataUnitsRead    uint64 `json:"dataUnitsRead"`
	DataUnitsWritten uint64 `json:"dataUnitsWritten"`
	PowerCycles      uint64 `json:"powerCycles"`
	PowerOnHours     uint64 `json:"powerOnHours"`
	UnsafeShutdowns  uint64 `json:"unsafeShutdowns"`

	// MediaErrors counts unrecovered integrity errors over the controller's life.
	MediaErrors     uint64 `json:"mediaErrors"`
	ErrorLogEntries uint64 `json:"errorLogEntries"`

	// Time above the reported temperature thresholds, in minutes.
	WarningTempTimeMin  uint32 `json:"warningTempTimeMinutes"`
	CriticalTempTimeMin uint32 `json:"criticalTempTimeMinutes"`
}

// I bit di CriticalWarning, come definiti dallo standard NVMe.
const (
	nvmeWarnSpareBelowThreshold = 1 << 0
	nvmeWarnTemperature         = 1 << 1
	nvmeWarnReliabilityDegraded = 1 << 2
	nvmeWarnReadOnly            = 1 << 3
	nvmeWarnBackupFailed        = 1 << 4
)

func (h NVMeHealth) SpareBelowThreshold() bool {
	return h.CriticalWarning&nvmeWarnSpareBelowThreshold != 0
}
func (h NVMeHealth) TemperatureAlarm() bool { return h.CriticalWarning&nvmeWarnTemperature != 0 }
func (h NVMeHealth) ReliabilityDegraded() bool {
	return h.CriticalWarning&nvmeWarnReliabilityDegraded != 0
}
func (h NVMeHealth) ReadOnly() bool     { return h.CriticalWarning&nvmeWarnReadOnly != 0 }
func (h NVMeHealth) BackupFailed() bool { return h.CriticalWarning&nvmeWarnBackupFailed != 0 }

// TerabyteScritti converte le "unità dati" NVMe in terabyte.
// Lo standard fissa un'unità a 1000 blocchi da 512 byte.
func (h NVMeHealth) TerabyteScritti() float64 {
	return float64(h.DataUnitsWritten) * 512 * 1000 / 1e12
}

// SMARTAttribute è un singolo attributo SMART di un disco SATA.
//
// A differenza degli NVMe, dove ogni contatore sta in una posizione fissa
// definita dallo standard, i dischi SATA espongono una lista di attributi
// numerati. Il significato dei valori e dell'identificativo dipende dal modello.
type SMARTAttribute struct {
	ID   uint8  `json:"id"`
	Name string `json:"name"`

	// Current è il valore normalizzato: parte da 100 (o 200) su disco nuovo e
	// scende avvicinandosi al guasto. È il costruttore a decidere la scala,
	// quindi confrontarlo fra dischi diversi non ha senso.
	Current uint8 `json:"current"`
	Worst   uint8 `json:"worst"`

	// Raw contiene il valore fornito dal firmware, con codifica del produttore.
	Raw uint64 `json:"raw"`
}

type SMARTData struct {
	Attributes []SMARTAttribute `json:"attributes"`
}

// Raw restituisce il conteggio grezzo di un attributo, e false se il disco non
// espone quell'attributo. Ancora una volta: assente e zero non sono la stessa
// cosa, e qui la differenza è fra "nessun settore danneggiato" e "questo disco
// non sa dirci se ha settori danneggiati".
func (s SMARTData) Raw(id uint8) (uint64, bool) {
	for _, a := range s.Attributes {
		if a.ID == id {
			return a.Raw, true
		}
	}
	return 0, false
}

func (s SMARTData) Get(id uint8) (SMARTAttribute, bool) {
	for _, a := range s.Attributes {
		if a.ID == id {
			return a, true
		}
	}
	return SMARTAttribute{}, false
}

// Gli identificativi degli attributi che contano per la diagnosi.
const (
	SMARTReallocatedSectors = 5   // settori già sostituiti con quelli di scorta
	SMARTStartStopCount     = 4   // avvii e arresti del motore
	SMARTPowerOnHours       = 9   // ore di funzionamento
	SMARTSpinRetry          = 10  // tentativi falliti di avviare la rotazione
	SMARTPowerCycles        = 12  // accensioni
	SMARTReportedUncorrect  = 187 // errori che il disco non ha corretto
	SMARTCommandTimeout     = 188 // comandi scaduti senza risposta
	SMARTAirflowTemp        = 190 // temperatura del flusso d'aria
	SMARTLoadCycles         = 193 // parcheggi delle testine
	SMARTTemperature        = 194 // temperatura
	SMARTPendingSectors     = 197 // settori illeggibili in attesa di rimappatura
	SMARTOfflineUncorrect   = 198 // settori illeggibili e non rimappabili
	SMARTCRCErrors          = 199 // errori di trasmissione sul cavo
)

// Anonimizza removes identifying text and precise timestamps. The remaining
// measurements and inventory can still be used to fingerprint a system.
func (s *Snapshot) Anonimizza() {
	s.Redacted = true
	s.Time = time.Time{}
	if len(s.CollectionNotes) > 0 {
		s.CollectionNotes = []string{"partial_inventory"}
	}

	s.System.Manufacturer = "ANONIMO"
	s.System.Model = "MACCHINA ANONIMA"
	s.System.CPU = fmt.Sprintf("CPU %d core / %d thread", s.System.Cores, s.System.Threads)
	s.System.LastBoot = time.Time{}
	s.System.OS = ""
	s.System.OSVersion = ""
	s.System.Chassis = known(s.System.Chassis, "Desktop", "Laptop", "Tablet", "Server", "Unknown")

	for i := range s.Disks {
		d := &s.Disks[i]
		d.ProbeIdentity = [16]byte{}
		d.DeviceID = fmt.Sprint(i)
		d.MediaType = known(d.MediaType, "HDD", "SSD", "SCM", "Unspecified")
		d.BusType = known(d.BusType, "SATA", "ATA", "NVMe", "USB", "SCSI", "SAS", "RAID", "Spaces", "Virtual", "SD", "MMC", "iSCSI", "File Backed Virtual", "Unknown")
		d.HealthStatus = known(d.HealthStatus, "Healthy", "Warning", "Unhealthy", "Unknown")
		if d.HealthSource != "" && known(d.HealthSource, "nvme", "ata_smart", "sat_smart") == "" {
			d.HealthSource = ""
			d.HealthAvailability = HealthInvalidResponse
		}
		availability := d.HealthAvailability
		d.HealthAvailability = HealthAvailability(known(string(d.HealthAvailability), string(HealthAvailable),
			string(HealthUnsupported), string(HealthAccessDenied), string(HealthInvalidResponse),
			string(HealthTemporaryError), string(HealthUnavailable), string(HealthStale)))
		if availability != "" && d.HealthAvailability == "" {
			d.HealthAvailability = HealthInvalidResponse
		}
		d.ReadError = redactedError(d.ReadError)
		d.Model = fmt.Sprintf("%s %s #%d", d.MediaType, d.BusType, i)
		if d.SMART != nil {
			attrs := append([]SMARTAttribute(nil), d.SMART.Attributes...)
			for j := range attrs {
				attrs[j].Name = fmt.Sprintf("SMART %d", attrs[j].ID)
			}
			d.SMART = &SMARTData{Attributes: attrs}
		}
		if d.NVMe != nil {
			nvme := *d.NVMe
			nvme.SaturatedCounters = nil
			for _, name := range d.NVMe.SaturatedCounters {
				if known(name, "dataUnitsRead", "dataUnitsWritten", "powerCycles", "powerOnHours", "unsafeShutdowns", "mediaErrors", "errorLogEntries") != "" {
					nvme.SaturatedCounters = append(nvme.SaturatedCounters, name)
				}
			}
			d.NVMe = &nvme
		}
	}
	for i := range s.Volumes {
		v := &s.Volumes[i]
		v.ProbeIdentity = ""
		if len(v.DriveLetter) != 1 || v.DriveLetter[0] < 'A' || v.DriveLetter[0] > 'Z' {
			v.DriveLetter = ""
		}
		v.FileSystem = known(v.FileSystem, "NTFS", "FAT", "FAT32", "exFAT", "ReFS", "UDF", "RAW", "Unknown")
		v.HealthStatus = safeVolumeStatus(v.HealthStatus)
		v.OperationalStatus = safeVolumeStatus(v.OperationalStatus)
		v.ReadError = redactedError(v.ReadError)
	}

	if s.Battery != nil {
		s.Battery.Name = "BATTERIA"
	}
	for i := range s.Thermals {
		s.Thermals[i].Name = fmt.Sprintf("ZONA TERMICA %d", i+1)
	}
}

// A provider can return several statuses. Keep individual recognized warnings
// even if a different token contains private or vendor-specific text.
func safeVolumeStatus(value string) string {
	var result []string
	for _, status := range strings.Split(value, ",") {
		for _, allowed := range []string{"Healthy", "Warning", "Unhealthy", "Unknown", "OK", "Spot Fix Needed", "Full Repair Needed", "Scan Needed", "In Service"} {
			if strings.EqualFold(strings.TrimSpace(status), allowed) {
				result = append(result, allowed)
				break
			}
		}
	}
	return strings.Join(result, ", ")
}

func known(value string, allowed ...string) string {
	for _, candidate := range allowed {
		if value == candidate {
			return value
		}
	}
	return ""
}

func redactedError(value string) string {
	if value != "" {
		return "unavailable"
	}
	return ""
}

// Clona restituisce una copia su cui si può scrivere senza toccare l'originale.
//
// Serve soprattutto ad Anonimizza, che modifica sul posto. Senza una copia,
// esportare una versione anonima dei dati significherebbe cancellare marca e
// modello anche dalla diagnosi che si sta guardando in quel momento: uno
// Snapshot contiene fette e puntatori, e assegnarlo a un'altra variabile copia
// solo l'intestazione, lasciando i due esemplari a condividere gli stessi
// elementi.
//
// Sono duplicate le parti che qualcuno modifica: le fette e la batteria. I
// puntatori numerici dentro Disk restano condivisi, e va bene così: nel
// programma non viene mai scritto il valore puntato, viene sostituito il
// puntatore — che è un'operazione sulla copia e non si vede dall'altra parte.
func (s Snapshot) Clona() Snapshot {
	c := s

	c.Disks = append([]Disk(nil), s.Disks...)
	c.Volumes = append([]Volume(nil), s.Volumes...)
	c.Thermals = append([]Thermal(nil), s.Thermals...)

	if s.Battery != nil {
		b := *s.Battery
		c.Battery = &b
	}
	return c
}
