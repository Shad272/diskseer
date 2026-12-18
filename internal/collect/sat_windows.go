//go:build windows

package collect

import (
	"context"
	"encoding/binary"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"github.com/shad272/diskseer/internal/model"
)

// Lettura SMART attraverso un ponte USB-SATA (traduzione SCSI-ATA, "SAT").
//
// Un disco dentro un box esterno non è raggiungibile con i comandi ATA usati
// per i dischi interni: fra il computer e il disco c'è un ponte che parla
// SCSI da un lato e ATA dall'altro. Il comando ATA va quindi imbustato dentro
// un comando SCSI — è letteralmente una busta dentro un'altra busta — e il
// ponte lo srotola e lo consegna al disco.
//
// Funziona solo se il ponte implementa la traduzione. Molti box economici non
// la implementano affatto e restituiscono un rifiuto, alcuni fingono di
// accettarla e rispondono con dati vuoti: per questo il risultato va sempre
// controllato prima di crederci.
//
// Esistono due formati di busta, da 12 e da 16 byte. Nessuno dei due è
// universale: alcuni ponti supportano solo il primo, altri solo il secondo.
// Si provano entrambi.

const (
	// Comando di Windows per inoltrare un comando SCSI a un dispositivo.
	//
	// Esiste anche una variante "DIRECT", più efficiente perché il buffer dei
	// dati resta dove sta. Qui si usa quella normale, che porta i dati dentro
	// lo stesso blocco: la variante diretta richiederebbe di mettere un
	// puntatore a memoria Go dentro una struttura passata al sistema, cosa che
	// le regole di Go sui puntatori sconsigliano.
	ioctlScsiPassThrough = 0x0004D004

	pointerSize         = int(unsafe.Sizeof(uintptr(0)))
	sizeScsiPassThrough = 44 + (pointerSize-4)*3 // 44 on x86, 56 on x64/ARM64
	satBufferField      = 20 + (pointerSize - 4) // ULONG_PTR alignment
	satSenseField       = satBufferField + pointerSize
	satCDBField         = satSenseField + 4
	senseBufferSize     = 32 // dove il dispositivo scrive il motivo di un rifiuto
	senseBufferOffset   = sizeScsiPassThrough
	satDataOffset       = sizeScsiPassThrough + senseBufferSize
	satDataSize         = 512

	scsiDataIn    = 1 // i dati vengono dal dispositivo verso di noi
	satTimeoutSec = 10

	// I due formati di busta previsti dallo standard SAT.
	opAtaPassThrough16 = 0x85
	opAtaPassThrough12 = 0xA1
)

// cdbAtaPassThrough16 costruisce la busta da 16 byte.
//
// I campi sono sparsi in modo poco intuitivo perché lo standard prevede
// registri a 16 bit per la compatibilità con i dischi moderni, e ne mette la
// metà alta prima della metà bassa. Per un comando SMART la metà alta è sempre
// zero, ma va comunque riservata.
func cdbAtaPassThrough16() []byte {
	cdb := make([]byte, 16)
	cdb[0] = opAtaPassThrough16
	cdb[1] = 4 << 1 // protocollo 4: il disco ci manda dati
	// Direzione dal dispositivo, trasferimento a blocchi, lunghezza indicata
	// dal contatore di settori.
	cdb[2] = 0x08 | 0x04 | 0x02
	cdb[4] = smartReadAttributes // registro Features, metà bassa
	cdb[6] = 1                   // un settore
	cdb[8] = 1                   // LBA basso
	cdb[10] = smartCylinderLow   // firma obbligatoria del comando SMART
	cdb[12] = smartCylinderHigh
	cdb[13] = ataDriveHeadDefault
	cdb[14] = ataCmdSMART
	return cdb
}

// cdbAtaPassThrough12 costruisce la busta da 12 byte, che ha gli stessi campi
// senza le metà alte dei registri.
func cdbAtaPassThrough12() []byte {
	cdb := make([]byte, 12)
	cdb[0] = opAtaPassThrough12
	cdb[1] = 4 << 1
	cdb[2] = 0x08 | 0x04 | 0x02
	cdb[3] = smartReadAttributes
	cdb[4] = 1
	cdb[5] = 1
	cdb[6] = smartCylinderLow
	cdb[7] = smartCylinderHigh
	cdb[8] = ataDriveHeadDefault
	cdb[9] = ataCmdSMART
	return cdb
}

func readSMARTOnSAT(ctx context.Context, h syscall.Handle) (*model.SMARTData, error) {
	// Share the command budget across both formats. Windows SCSI pass-through
	// is synchronous and the driver owns the timeout once a call starts.
	ctx, cancel := context.WithTimeout(ctx, satTimeoutSec*time.Second)
	defer cancel()
	var failed error
	// Bridges may implement just one of the two CDB formats.
	for _, cdb := range [][]byte{cdbAtaPassThrough16(), cdbAtaPassThrough12()} {
		timeout := satCommandTimeout(ctx, time.Now())
		if timeout == 0 {
			if failed != nil {
				return nil, failed
			}
			return nil, telemetryError{"temporary_error", "collection cancelled"}
		}
		s, err := inviaComandoSAT(h, cdb, timeout)
		if err == nil {
			return s, nil
		}
		if !canTryAlternateHealthCommand(err) {
			return nil, err
		}
		failed = moreSpecificHealthError(failed, err)
	}
	return nil, failed
}

func satCommandTimeout(ctx context.Context, now time.Time) uint32 {
	if ctx.Err() != nil {
		return 0
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := deadline.Sub(now)
		if remaining < time.Second {
			return 0
		}
		if remaining < satTimeoutSec*time.Second {
			return uint32(remaining / time.Second)
		}
	}
	return satTimeoutSec
}

func inviaComandoSAT(h syscall.Handle, cdb []byte, timeout uint32) (*model.SMARTData, error) {
	buf := make([]byte, satDataOffset+satDataSize)

	binary.LittleEndian.PutUint16(buf[0:], uint16(sizeScsiPassThrough))
	buf[6] = byte(len(cdb))                              // CdbLength
	buf[7] = senseBufferSize                             // SenseInfoLength
	buf[8] = scsiDataIn                                  // DataIn
	binary.LittleEndian.PutUint32(buf[12:], satDataSize) // DataTransferLength
	binary.LittleEndian.PutUint32(buf[16:], timeout)     // TimeOutValue in seconds
	// DataBufferOffset è uno scostamento dall'inizio di questa struttura, non
	// un puntatore: è il motivo per cui questa variante è più semplice da usare
	// da Go in sicurezza.
	if pointerSize == 8 {
		binary.LittleEndian.PutUint64(buf[satBufferField:], uint64(satDataOffset))
	} else {
		binary.LittleEndian.PutUint32(buf[satBufferField:], uint32(satDataOffset))
	}
	binary.LittleEndian.PutUint32(buf[satSenseField:], uint32(senseBufferOffset))
	copy(buf[satCDBField:satCDBField+16], cdb)

	var returned uint32
	err := syscall.DeviceIoControl(
		h, ioctlScsiPassThrough,
		&buf[0], uint32(len(buf)),
		&buf[0], uint32(len(buf)),
		&returned, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("comando SAT (%d byte) rifiutato: %w", len(cdb), err)
	}
	return parseSATResponse(buf, returned)
}

func parseSATResponse(buf []byte, returned uint32) (*model.SMARTData, error) {
	if returned < uint32(sizeScsiPassThrough) || uint64(returned) > uint64(len(buf)) ||
		binary.LittleEndian.Uint16(buf) != uint16(sizeScsiPassThrough) {
		return nil, telemetryError{"invalid_response", "invalid SAT response header length"}
	}

	// ScsiStatus diverso da zero significa che il ponte o il disco hanno
	// rifiutato il comando. Windows in questo caso non segnala alcun errore:
	// la chiamata riesce, ed è la struttura a contenere il rifiuto.
	if stato := buf[2]; stato != 0 {
		return nil, satStatusError(buf[:int(returned)], stato)
	}

	offset := uint64(binary.LittleEndian.Uint32(buf[satBufferField:]))
	if pointerSize == 8 {
		offset = binary.LittleEndian.Uint64(buf[satBufferField:])
	}
	if binary.LittleEndian.Uint32(buf[12:]) != satDataSize ||
		offset != uint64(satDataOffset) || uint64(returned) < offset+satDataSize {
		return nil, telemetryError{"invalid_response", "invalid SAT response payload bounds"}
	}
	return parseSMARTPage(buf[satDataOffset : satDataOffset+satDataSize])
}

func satStatusError(buf []byte, status byte) error {
	state := model.HealthAvailability("unavailable")
	switch status {
	case 0x08, 0x28: // BUSY, TASK SET FULL
		state = "temporary_error"
	case 0x02: // CHECK CONDITION
		offset := uint64(binary.LittleEndian.Uint32(buf[satSenseField:]))
		length := uint64(buf[7])
		if offset >= uint64(sizeScsiPassThrough) && length != 0 && offset+length <= uint64(len(buf)) {
			sense := buf[int(offset):int(offset+length)]
			var key, code, qualifier byte
			switch sense[0] & 0x7f {
			case 0x70, 0x71: // fixed format sense
				if len(sense) >= 14 && sense[7] >= 6 {
					key, code, qualifier = sense[2]&0xf, sense[12], sense[13]
				}
			case 0x72, 0x73: // descriptor format sense
				if len(sense) >= 8 {
					key, code, qualifier = sense[1]&0xf, sense[2], sense[3]
				}
			}
			switch {
			case key == 0x05 && qualifier == 0 && (code == 0x20 || code == 0x24):
				state = "unsupported"
			case key == 0x02 || key == 0x06 || key == 0x0b: // NOT READY, UNIT ATTENTION, ABORTED COMMAND
				state = "temporary_error"
			}
		}
	}
	return telemetryError{state, fmt.Sprintf("SAT command rejected (SCSI status 0x%02x)", status)}
}
