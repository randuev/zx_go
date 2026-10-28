package main

// loony_strict_test.go — LOONYSTRICT=1: native tape-boot WITHOUT the
// HaltWakeOnInt fake — faithful IFF-gated wake only. This is what Fuse and
// real +2 do. If v14 halts with IFF1=0, it freezes here exactly like Seva's
// screenshot. Log the halt/wake telemetry: PC, IFF1, IM, I, t, each wake.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyStrict(t *testing.T) {
	if os.Getenv("LOONYSTRICT") == "" {
		t.Skip("set LOONYSTRICT=1")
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
	// STRICT: do NOT set HaltWakeOnInt — faithful wake.
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			fmt.Printf("landed f=%d PC=$%04X IFF1=%v IM=%d I=$%02X\n",
				f, emu.cpu.PC, emu.cpu.IFF1, emu.cpu.IM, emu.cpu.I)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	loopPC := syms["loop"]
	halts := 0
	steps := 0
	loopHits := 0
	isrHits := 0
	isr := syms["isr"]
	tSym := syms["t"]
	tPrev := emu.mem.Read(tSym)
	wakes := 0
	for steps < 3000000 && wakes < 8 {
		pc := emu.cpu.PC
		if pc == loopPC {
			loopHits++
			tt := emu.mem.Read(tSym)
			if tt != tPrev {
				wakes++
				fmt.Printf("LOOP%02d t=%d PC=$%04X IFF1=%v halted=%v IM=%d I=$%02X\n",
					loopHits, tt, pc, emu.cpu.IFF1, emu.cpu.Halted, emu.cpu.IM, emu.cpu.I)
				tPrev = tt
			}
		}
		if pc == isr {
			isrHits++
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
		if emu.cpu.Halted && halts == 0 {
			// record first park state
			fmt.Printf("HALT parked PC=$%04X IFF1=%v IM=%d I=$%02X steps=%d\n",
				emu.cpu.PC, emu.cpu.IFF1, emu.cpu.IM, emu.cpu.I, steps)
			halts++
		}
	}
	fmt.Printf("STRICT loop_hits=%d t=%d isr_hits=%d wakes=%d halted=%v IFF1=%v PC=$%04X\n",
		loopHits, emu.mem.Read(tSym), isrHits, wakes, emu.cpu.Halted, emu.cpu.IFF1, emu.cpu.PC)
}
