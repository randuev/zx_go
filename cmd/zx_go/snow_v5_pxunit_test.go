package main

// snow_v5_pxunit — direct CALL probe of px(): for every row y 0..191 and
// sampled cols, call px in SET mode, record the (addr,val) it writes, and
// check the bit lands at the canonical ULA address. Halted=false per law.

import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowPxUnit(t *testing.T) {
	prev := cliFlagsActive
	nf := cliFlags{}
	if prev != nil {
		nf = *prev
	}
	nf.noSound = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()
	raw, _ := os.ReadFile(os.Getenv("SNOW_TAP"))
	var code []byte
	off := 0
	for off+2 <= len(raw) {
		n := int(raw[off]) | int(raw[off+1])<<8
		off += 2
		p := raw[off : off+n]
		off += n
		if p[0] == 0xFF && n > 5000 {
			code = p[1 : n-1]
		}
	}
	emu, _ := newEmulator(roms.ModelPlus2)
	emu.paused.Store(false)
	for i, v := range code {
		emu.mem.Write(uint16(0x8000+i), v)
	}
	// Re-baselined 2026-11-19 to snow.sym of the current code.tap
	// (md5 1ba5e818…, px: EQU 0x83AB). The old default $8393 predated
	// the v5.1 music-fix rebuild and stepped into mid-px garbage.
	px := uint16(0x83AB)
	if os.Getenv("SNOWPX") != "" {
		fmt.Sscanf(os.Getenv("SNOWPX"), "%x", &px)
	}
	var wAddr uint16
	var wVal byte
	nW := 0
	emu.mem.WriteObserver = func(a uint16, v byte, _ uint16) {
		if a >= 0x4000 && a <= 0x57FF {
			wAddr, wVal = a, v
			nW++
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()
	cols := []byte{0, 1, 7, 8, 63, 64, 128, 255}
	bad := 0
	for y := 0; y < 192; y++ {
		for _, x := range cols {
			wAddr, wVal, nW = 0, 0, 0
			emu.cpu.A = byte(y)
			emu.cpu.E = x
			emu.mem.Write(0x8C9A, 0xFF) // set mode
			emu.cpu.SP = 0xFFF0
			emu.mem.Write(0xFFF0, 0x76) // HALT sentinel at ret target
			emu.mem.Write(0xFFF1, 0x76)
			emu.cpu.PC = px
			emu.cpu.Halted = false
			steps := 0
			for nW == 0 && steps < 40 {
				emu.cpu.StepInstructionWithIRQ()
				steps++
			}
			if y==0 && x==0 {
				t.Logf("done steps=%d pc=$%04X halted=%v sp=$%04X A=%02X mem4000=%02X nW=%d", steps, emu.cpu.PC, emu.cpu.Halted, emu.cpu.SP, emu.cpu.A, emu.mem.Read(0x4000), nW)
			}
			wantOff := (y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20 + int(x)/8
			want := uint16(0x4000 + wantOff)
			bit := byte(0x80 >> (x & 7))
			if nW != 1 || wAddr != want || wVal&bit == 0 {
				t.Errorf("y=%d x=%d: wrote n=%d addr=$%04X val=%02X, want $%04X bit %02X", y, x, nW, wAddr, wVal, want, bit)
				bad++
			}
		}
	}
	if bad == 0 {
		fmt.Println("PX UNIT: all", 192*len(cols), "plots canonical")
	}
}
