package main

// loony_row_test.go — LOONYROW=1: step underband/u_row directly and watch
// ry byte (global $8935) after every INC (HL) executed inside u_row.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyRow(t *testing.T) {
	if os.Getenv("LOONYROW") == "" {
		t.Skip("set LOONYROW=1")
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
	emu.cpu.HaltWakeOnInt = true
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
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	ry := syms["ry"]
	ry2 := syms["ry2"]
	uRow := syms["u_row"]
	loopPC := syms["loop"]
	// stop at first u_row hit after a loop head
	hits := 0
	steps := 0
	verbose := false
	for steps < 2000000 {
		if emu.cpu.PC == loopPC {
			hits++
			if hits == 2 {
				verbose = true
			}
		}
		if verbose && emu.cpu.PC == uRow {
			fmt.Printf("U_ROW entry ry=%d ry2=%d\n", emu.mem.Read(ry), emu.mem.Read(ry2))
		}
		pc := emu.cpu.PC
		emu.cpu.StepInstructionWithIRQ()
		steps++
		if verbose && pc == uRow+16 { // INC (HL) at $82EA per byte dump
			fmt.Printf("  after INC ry=%d hl=$%04X\n", emu.mem.Read(ry), emu.cpu.HL())
		}
		if verbose && pc == uRow+21 { // JR c taken?
			fmt.Printf("  after CP/JR ry=%d PC=$%04X\n", emu.mem.Read(ry), emu.cpu.PC)
		}
		if verbose && emu.cpu.PC == syms["whl8_call"] {
			fmt.Printf("  -> wheels reached, ry=%d\n", emu.mem.Read(ry))
			break
		}
	}
}
