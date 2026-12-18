//go:build windows

package collect

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"syscall"

	"github.com/shad272/diskseer/internal/model"
)

// Lettura diretta della pagina di salute di un disco NVMe.
//
// Perché serve: Windows, tramite Get-StorageReliabilityCounter, per gli NVMe
// non restituisce né le ore di accensione né i contatori di errore. Sono i due
// dati che dicono se un disco sta morendo, e sono proprio quelli che mancano.
// L'unico modo di averli è chiederli al disco.
//
// Come funziona: si apre il disco come se fosse un file (\\.\PhysicalDrive1),
// e gli si manda un "comando di controllo" — DeviceIoControl. Windows non ha
// una funzione per ogni cosa che un dispositivo sa fare: ha una porta di
// servizio unica, dove passi un numero che dice cosa vuoi e un blocco di byte
// costruito secondo un formato preciso. Se sbagli un byte di posizione, non
// ricevi un errore: ricevi dati sbagliati. Per questo ogni offset qui sotto è
// annotato.

const (
	// Il numero del comando. Non è arbitrario: Windows lo compone da
	// dispositivo, funzione e metodo di trasferimento. Questo vale
	// "interroga una proprietà di un dispositivo di archiviazione".
	ioctlStorageQueryProperty = 0x2D1400

	// Cosa chiediamo: dati specifici del protocollo del dispositivo.
	propStorageDeviceProtocolSpecific = 50
	queryTypeStandard                 = 0

	// Il protocollo è NVMe e vogliamo una pagina di log.
	protocolTypeNVMe    = 3
	nvmeDataTypeLogPage = 2

	// Pagina 0x02: "SMART / Health Information". Sempre 512 byte.
	nvmeLogPageHealthInfo = 0x02
	nvmeHealthLogSize     = 512

	// Dimensioni delle strutture Windows, che determinano tutti gli offset.
	sizeProtocolSpecificData   = 40 // STORAGE_PROTOCOL_SPECIFIC_DATA
	sizeProtocolDataDescriptor = 48 // STORAGE_PROTOCOL_DATA_DESCRIPTOR
)

func leggiPaginaSalute(h syscall.Handle, deviceID string) (*model.NVMeHealth, error) {
	path := `\\.\PhysicalDrive` + deviceID

	// Un unico blocco di memoria fa sia da domanda sia da risposta: prima
	// contiene la richiesta, dopo la chiamata contiene i dati del disco.
	buf := make([]byte, sizeProtocolDataDescriptor+nvmeHealthLogSize)

	// STORAGE_PROPERTY_QUERY: cosa vogliamo sapere.
	binary.LittleEndian.PutUint32(buf[0:], propStorageDeviceProtocolSpecific)
	binary.LittleEndian.PutUint32(buf[4:], queryTypeStandard)

	// STORAGE_PROTOCOL_SPECIFIC_DATA, che parte dal byte 8.
	binary.LittleEndian.PutUint32(buf[8:], protocolTypeNVMe)
	binary.LittleEndian.PutUint32(buf[12:], nvmeDataTypeLogPage)
	binary.LittleEndian.PutUint32(buf[16:], nvmeLogPageHealthInfo)
	binary.LittleEndian.PutUint32(buf[20:], 0) // sotto-valore, non usato qui
	// Dove Windows dovrà scrivere i 512 byte del disco, contati a partire
	// dall'inizio di questa struttura (byte 8): 8 + 40 = 48.
	binary.LittleEndian.PutUint32(buf[24:], sizeProtocolSpecificData)
	binary.LittleEndian.PutUint32(buf[28:], nvmeHealthLogSize)

	var returned uint32
	err := syscall.DeviceIoControl(
		h, ioctlStorageQueryProperty,
		&buf[0], uint32(len(buf)), // domanda
		&buf[0], uint32(len(buf)), // risposta, stesso blocco
		&returned, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("interrogazione NVMe di %s: %w", path, err)
	}

	// Windows dice dove ha messo i dati invece di darlo per scontato: si
	// rilegge da lui, non si assume che sia dove l'abbiamo chiesto.
	return parseNVMeResponse(buf, returned)
}

func parseNVMeResponse(buf []byte, returned uint32) (*model.NVMeHealth, error) {
	if returned < sizeProtocolDataDescriptor || uint64(returned) > uint64(len(buf)) {
		return nil, telemetryError{"invalid_response", "incomplete NVMe descriptor"}
	}
	if binary.LittleEndian.Uint32(buf) != sizeProtocolDataDescriptor ||
		binary.LittleEndian.Uint32(buf[4:]) != sizeProtocolDataDescriptor ||
		binary.LittleEndian.Uint32(buf[8:]) != protocolTypeNVMe ||
		binary.LittleEndian.Uint32(buf[12:]) != nvmeDataTypeLogPage {
		return nil, telemetryError{"invalid_response", "unexpected NVMe descriptor version, size or protocol"}
	}
	offset := uint64(binary.LittleEndian.Uint32(buf[24:]))
	length := uint64(binary.LittleEndian.Uint32(buf[28:]))
	start := uint64(8) + offset
	end := start + length
	if offset < sizeProtocolSpecificData || length < nvmeHealthLogSize || end > uint64(returned) {
		return nil, telemetryError{"invalid_response", "invalid NVMe response bounds"}
	}
	return parseHealthLog(buf[int(start) : int(start)+nvmeHealthLogSize])
}

// parseHealthLog legge i 512 byte della pagina di salute.
//
// Gli offset vengono dallo standard NVMe e non sono negoziabili: il byte 5 è
// la percentuale di vita consumata, punto. Ogni riga qui sotto riporta la
// posizione, perché è l'unica documentazione che conta quando un valore esce
// sbagliato.
func parseHealthLog(b []byte) (*model.NVMeHealth, error) {
	if len(b) != nvmeHealthLogSize || b[3] > 100 || b[4] > 100 {
		return nil, telemetryError{"invalid_response", "invalid NVMe health log length or spare percentage"}
	}
	// Reserved bytes alone do not attest that the device returned any metrics.
	var zero [168]byte
	if bytes.Equal(b[:6], zero[:6]) && bytes.Equal(b[32:200], zero[:]) {
		return nil, telemetryError{"invalid_response", "empty NVMe health log"}
	}
	h := &model.NVMeHealth{
		CriticalWarning: b[0], // byte 0: guasti dichiarati dal disco

		AvailableSparePct:       int(b[3]), // byte 3: celle di riserva rimaste
		AvailableSpareThreshPct: int(b[4]), // byte 4: soglia di allarme
		PercentageUsedPct:       int(b[5]), // byte 5: vita consumata
		WarningTempTimeMin:      binary.LittleEndian.Uint32(b[192:]),
		CriticalTempTimeMin:     binary.LittleEndian.Uint32(b[196:]),
	}
	// Preserve the existing 64-bit JSON fields. Saturate and annotate a
	// wider value so it stays visible and cannot wrap into a small count.
	u128 := func(off int, name string) uint64 {
		if binary.LittleEndian.Uint64(b[off+8:]) != 0 {
			h.SaturatedCounters = append(h.SaturatedCounters, name)
			return math.MaxUint64
		}
		return binary.LittleEndian.Uint64(b[off:])
	}
	h.DataUnitsRead = u128(32, "dataUnitsRead")
	h.DataUnitsWritten = u128(48, "dataUnitsWritten")
	h.PowerCycles = u128(112, "powerCycles")
	h.PowerOnHours = u128(128, "powerOnHours")
	h.UnsafeShutdowns = u128(144, "unsafeShutdowns")
	h.MediaErrors = u128(160, "mediaErrors")
	h.ErrorLogEntries = u128(176, "errorLogEntries")

	// Zero Kelvin means unavailable. Ignore corrupted thermal readings beyond
	// the physical operating range while preserving the other log fields.
	if k := binary.LittleEndian.Uint16(b[1:]); k >= 223 && k <= 423 {
		h.CompositeTempC = int(k) - 273
		h.CompositeTempReported = true
	}
	return h, nil
}
