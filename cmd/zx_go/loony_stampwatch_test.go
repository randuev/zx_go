package main

// loony_stampwatch_test.go — LOONYSTAMP=1 THROWAWAY: ride-boot loB (st_row
// → rowcalc), hook the RAM write stream, report every store whose PC is
// inside the stamp body (stamp..st_byte+0x20) landing OUTSIDE the scratch
// display bank, with full register context. Finds the first poison write.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyStampWatch(t *testing.T) {
	if os.Getenv("LOONYSTAMP") == "" {
		t.Skip("set LOONYSTAMP=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/tmp/loB/loony.tap"
	}
	tapRaw, _ := os.ReadFile(tap)
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
	}
	blocks := balParseTapBlocks(t, tapRaw)
	var coreData []byte
	var coreAddr uint16
	for i := range blocks {
		b := blocks[i]
		if b.hdr && b.typ == 3 && trimName(b.name) == "LOONY" && i+1 < len(blocks) {
			coreData, coreAddr = blocks[i+1].data, b.start
		}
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
	emu.cpu.HaltWakeOnInt = true
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range coreData {
		emu.mem.Write(coreAddr+uint16(i), v)
	}
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.cpu.SP = 0xFF56
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	curFr := 0
	
	bad := 0
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		pc := emu.cpu.PC
		// byte-blit store only: `ld (hl),a` (opcode 77) at PC+1
		if emu.mem.Read(pc+1) != 0x77 || emu.mem.Read(pc) != 0xB6 {
			return
		}
		if addr <= 0x1BFF {
			return
		}
		bad++
		if bad <= 10 {
			fmt.Printf("POISON f=%d pc=$%04X bank=%d off=$%04X val=$%02X HL=$%04X DE=$%04X BC=%02X%02X IX=$%04X SP=$%04X A=$%02X curY=%d curX=%d swb=%d sht=%d\n",
				curFr, pc, bank, addr, val, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.B, emu.cpu.C, emu.cpu.IX, emu.cpu.SP, emu.cpu.A,
				emu.mem.Read(syms["curY"]), emu.mem.Read(syms["curX"]), emu.mem.Read(syms["swb"]), emu.mem.Read(syms["sht"]))
		}
	})
	for f := 0; f < 140; f++ {
		curFr = f
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	fmt.Printf("stamp poison-stores=%d endpc=$%04X t=%d\n", bad, emu.cpu.PC, emu.mem.Read(syms["t"]))
}
