package betadisk

import (
	"fmt"
	"log/slog"
	"os"
)

// betaTrace logs every Beta register access with the full FDC state after the
// access — the protocol-level witness for TR-DOS boot debugging. Env-gated:
// ZX_BETA_TRACE=1. The partner DOS's retry loops are invisible to PC/step
// sampling; the port+state stream is the only honest witness of what the FDC
// answers and what the DOS is waiting for.
var betaTrace = os.Getenv("ZX_BETA_TRACE") == "1"

func (it *Interface) trace(dir string, port byte, val byte) {
	if !betaTrace {
		return
	}
	f := it.FDC
	pc := uint16(0)
	if it.pcFn != nil {
		pc = it.pcFn()
	}
	// slog.Info — NOT Debug: nothing lowers the global slog level below INFO
	// in this app, so Debug here was a silent no-op (2026-11-19).
	slog.Info("beta", "pc", fmt.Sprintf("$%04X", pc), "dir", dir, "port", "$"+hex8(uint16(port)), "val", "$"+hex8(uint16(val)),
		"status", "$"+hex8(uint16(f.statusReg)), "intrq", f.intrq, "drq", f.Drq(),
		"headLoad", f.headLoad, "drive", f.drive, "side", f.side,
		"track", f.trackReg, "sector", f.sectorReg,
		"bufPos", f.bufPos, "bufLen", len(f.buf), "writing", f.writing,
		"cmdType1", f.cmdType1, "stickyType1", f.statusType1,
		"motor", f.motorOn, "idx", f.idxHigh, "idxNextT", f.idxNextT)
}

func hex8(v uint16) string {
	const hexDigits = "0123456789ABCDEF"
	b := []byte{hexDigits[(v>>4)&0xF], hexDigits[v&0xF]}
	return string(b)
}

// Interface is the Beta Disk hardware: it decodes the I/O ports that front the
// WD1793 and translates the $FF "system register" into drive/side selection and
// controller reset. The five registers respond on the exact low byte, so they
// never collide with the SpecDrum/Covox/Kempston-mouse ports ($DF/$FB).
//
//	$1F  command (write) / status (read)
//	$3F  track register
//	$5F  sector register
//	$7F  data register
//	$FF  system register (write: drive/side/reset/density;
//	     read: bit7 = INTRQ, bit6 = DRQ)
type Interface struct {
	FDC    *FDC
	sysReg byte
	hlt    bool // Fuse beta_sp_write: 0x08 block-HLT bit (beta.c:358)
	dden   bool // Fuse beta_sp_write: 0x20 density bit — MFM when set (beta.c:362)
	pcFn   func() uint16
}

// SetPCGetter wires the CPU PC into the env-gated port trace so each Beta
// access is attributable to the ROM instruction that issued it.
func (it *Interface) SetPCGetter(f func() uint16) { it.pcFn = f }

// NewInterface returns a Beta interface with a fresh, diskless WD1793.
func NewInterface() *Interface {
	if betaTrace {
		slog.Info("beta trace ON (ZX_BETA_TRACE=1)")
	}
	return &Interface{FDC: NewFDC()}
}

// SetClock wires the machine T-states clock into the FDC's index-pulse model
// (frameT = one frame length in the same units). Without it the Index status
// bit stays on the legacy head-load mirror.
func (it *Interface) SetClock(clk func() uint64, frameT uint64) { it.FDC.SetClock(clk, frameT) }

// DiskPresent reports whether the selected drive holds a disk. The ULA uses
// it to decide whether to answer the Beta registers while a non-TR-DOS ROM
// pages $0000 — real fitted hardware answers the moment a disk is mounted,
// which is how the Pentagon boot menu detects the disk before paging TR-DOS.
func (it *Interface) DiskPresent() bool { return it.FDC.DiskPresent() }

// Handles reports whether the given I/O port is one of the Beta registers.
func (it *Interface) Handles(port uint16) bool {
	switch byte(port & 0xFF) {
	case 0x1F, 0x3F, 0x5F, 0x7F, 0xFF:
		return true
	}
	return false
}

// ReadPort returns the value for a Beta register read. Tick first: every port
// access is an event boundary, so a completion armed at command issue (Fuse's
// step/verify event) becomes visible here — the partner DOS's IN $FF poll is
// what catches the re-armed INTRQ.
func (it *Interface) ReadPort(port uint16) byte {
	it.FDC.Tick()
	var v byte
	switch byte(port & 0xFF) {
	case 0x1F:
		v = it.FDC.ReadStatus()
	case 0x3F:
		v = it.FDC.ReadTrackReg()
	case 0x5F:
		v = it.FDC.ReadSectorReg()
	case 0x7F:
		v = it.FDC.ReadData()
	case 0xFF:
		if it.FDC.Intrq() {
			v |= 0x80
		}
		if it.FDC.Drq() {
			v |= 0x40
		}
	default:
		v = 0xFF
	}
	it.trace("IN", byte(port&0xFF), v)
	return v
}

// WritePort applies a Beta register write. Tick first — event boundary, as
// ReadPort.
func (it *Interface) WritePort(port uint16, val byte) {
	it.FDC.Tick()
	switch byte(port & 0xFF) {
	case 0x1F:
		it.FDC.WriteCommand(val)
	case 0x3F:
		it.FDC.WriteTrackReg(val)
	case 0x5F:
		it.FDC.WriteSectorReg(val)
	case 0x7F:
		it.FDC.WriteData(val)
	case 0xFF:
		it.writeSystemRegister(val)
	}
	it.trace("OUT", byte(port&0xFF), val)
}

// writeSystemRegister decodes the $FF system register (Beta 128), mirroring
// Fuse's beta_sp_write (beta.c:340-353):
//   - bits 0-1: drive select
//   - bit 3:    block-HLT (set normally; controls the HLT trigger)
//   - bit 4:    side select, inverted (set → side 0, clear → side 1)
//   - bit 5:    density (MFM when set)
//
// Fuse performs NO controller reset from this register — the WD1793 is
// master-reset only at machine reset (beta_reset → wd_fdc_master_reset).
// (An earlier fork version reset the controller on a cleared bit 2; that
// behaviour is not in Fuse and TR-DOS does not use it, so it is removed.)
func (it *Interface) writeSystemRegister(val byte) {
	it.sysReg = val
	it.FDC.SelectDrive(int(val & 0x03))
	it.hlt = val&0x08 != 0 // Fuse: wd_fdc_set_hlt(beta_fdc, b & 0x08)
	if val&0x10 != 0 {
		it.FDC.SetSide(0)
	} else {
		it.FDC.SetSide(1)
	}
	it.dden = val&0x20 != 0 // Fuse: beta_fdc->dden = b & 0x20 (MFM when set)
}
