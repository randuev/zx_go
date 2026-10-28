package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

// PROBESCR=1: at native land, report slot pages + write log of $7FFD pokes
// + where editor scratch bytes actually live. +2 grey classic paging truth.
func TestProbeScratchBank(t *testing.T) {
	if os.Getenv("PROBESCR") == "" {
		t.Skip("set PROBESCR=1")
	}
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
	}
	prev := cliFlagsActive
	nf := cliFlags{}
	nf.noSound = true
	nf.headless = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()
	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatal(err)
	}
	emu.paused.Store(false)
	// per-frame pre-land truth: C000 slot page + first bytes + $7FFD poke log
	prevPage := byte(0xFF)
	prevByte := byte(0xFF)
	pokeLog := map[uint16]int{}
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr == 0xC000 && pc >= 0x8000 {
			pokeLog[pc]++
		}
	}
	seen := false
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		_ = addr
		_ = val
	}
	// port observer? emulator port writes are not captured via WriteObserver;
	// poll GetMMU every frame + grab scratch region sample hash per frame.
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	for f := 0; f < 140; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		pg := emu.mem.GetMMU(6)
		b := emu.mem.Read(0xC000)
		if pg != prevPage || b != prevByte {
			fmt.Printf("f=%d $C000page=%02X byte=%02X PC=$%04X\n", f, pg, b, emu.cpu.PC)
			prevPage, prevByte = pg, b
		}
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			fmt.Printf("LAND f=%d mmu: $4000=%02X $6000=%02X $8000=%02X $A000=%02X $C000=%02X $E000=%02X scratch@C000=%02X relay@9680=%02X mel@968F=%02X blink@970F=%02X\n",
				f, emu.mem.GetMMU(2), emu.mem.GetMMU(3), emu.mem.GetMMU(4), emu.mem.GetMMU(5), emu.mem.GetMMU(6), emu.mem.GetMMU(7),
				emu.mem.Read(0xC000), emu.mem.Read(syms["relay"]), emu.mem.Read(0x968F), emu.mem.Read(0x970F))
			seen = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			break
		}
	}
	if !seen {
		t.Fatal("no land")
	}
	fmt.Printf("USRAfter pokes by demo @C000 region: %v\n", pokeLog)
}
