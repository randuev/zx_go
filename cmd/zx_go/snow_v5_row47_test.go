package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowRow47(t *testing.T) {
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
	frame := 0
	events := 0
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if events > 400 || frame < 300 || frame > 700 {
			return
		}
		// y=47 row bytes: $47A0..$47BF; also catch y45-49 rows
		if addr >= 0x4700 && addr <= 0x47FF {
			ra := uint16(emu.mem.Read(emu.cpu.SP+2)) | uint16(emu.mem.Read(emu.cpu.SP+3))<<8
			mo := emu.mem.Read(0x8C9A)
			fmt.Printf("f=%d addr=$%04X val=%02X pc=$%04X ret=$%04X mode=%02X A=%02X E=%02X BC=%04X IX=%04X HL=%04X\n",
				frame, addr, val, emu.cpu.PC, ra, mo, emu.cpu.A, emu.cpu.E, emu.cpu.BC(), emu.cpu.IX, emu.cpu.HL())
			events++
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()
	for f := 1; f <= 700; f++ {
		frame = f
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	fmt.Println("events:", events)
}
