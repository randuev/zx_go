package main

// snow_v5_ramdiff — dump the whole displayed $4000..$57FF bank at park
// (f=700) to a file, for byte-level A/B between v4 and seedlock v5 taps.

import (
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowRamDump(t *testing.T) {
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
	emu.cpu.HaltWakeOnInt = true
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range code {
		emu.mem.Write(uint16(0x8000+i), v)
	}
	emu.cpu.SP = 0xFF00
	emu.mem.Write(0xFEFF, 0x00)
	emu.mem.Write(0xFEFE, 0x00)
	emu.cpu.PC = 0x8000
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	for f := 1; f <= 700; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	out := make([]byte, 0, 0x1800)
	for a := 0; a < 0x1800; a++ {
		out = append(out, emu.mem.Read(uint16(0x4000+a)))
	}
	os.WriteFile(os.Getenv("SNOWDUMP"), out, 0644)
	t.Logf("dumped %d bytes pc=$%04X", len(out), emu.cpu.PC)
}
