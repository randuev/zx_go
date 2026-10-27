package main

// LOONY=1: step-mode ride — BREAKPOINTCheck counts loop-head entries, breaks
// loop if stamp-entry HL lands in code page ($80-$BF) and prints caller.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyRideB(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
	}
	tapRaw, _ := os.ReadFile("/root/nerve-workspace/demos/loony/loony.tap")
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
	emu.cpu.HaltWakeOnInt = true // v14 law: INT must wake halt in headless rigs
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range coreData {
		emu.mem.Write(coreAddr+uint16(i), v)
	}
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	loopPC, stampE := syms["loop"], syms["stamp"]
	looped, badStamps := 0, 0
	done := false
	emu.cpu.BreakpointCheck = func(pc uint16) bool {
		if pc == loopPC {
			looped++
			if looped > 60 {
				done = true
				return true
			}
		}
		if pc == stampE {
			if hh := byte(emu.cpu.HL() >> 8); hh >= 0x80 && hh < 0xC0 {
				badStamps++
				s0 := emu.cpu.SP
				fmt.Printf("BADSTAMP loops=%d HL=$%04X caller=$%04X de=$%04X ix=$%04X t=%d swb=%d sht=%d\n",
					looped, emu.cpu.HL(), uint16(emu.mem.Read(s0))|uint16(emu.mem.Read(s0+1))<<8,
					emu.cpu.DE(), emu.cpu.IX, emu.mem.Read(syms["t"]),
					emu.mem.Read(syms["swb"]), emu.mem.Read(syms["sht"]))
				done = true
				return true
			}
		}
		return false
	}
	for fr := 0; fr < 90000 && !done; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	fmt.Printf("rideb: loops=%d badStamps=%d pc=$%04X t=%d\n", looped, badStamps, emu.cpu.PC, emu.mem.Read(syms["t"]))
	if badStamps == 0 && looped >= 60 {
		fmt.Printf("RIDE-B VERDICT: CLEAN — 60 loop passes, no code-page stamp dest\n")
	}
}
