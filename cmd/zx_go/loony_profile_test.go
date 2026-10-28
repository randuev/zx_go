package main

// loony_profile_test.go — LOONYPROFILE=1: step the production loop and
// segment T-spent by PC bands of paintbuf stages (entry PCs from syms).
// Answers WHERE the 128k/frame paint budget goes: sleepers/underband/
// cars/smoke/sky. Target: every stage sum < ~50k, paint < 1 frame.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyProfile(t *testing.T) {
	if os.Getenv("LOONYPROFILE") == "" {
		t.Skip("set LOONYPROFILE=1")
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
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	// PC-segment T histogram while running frames
	segs := []struct {
		name  string
		lo,hi uint16
	}{
		{"stamp", syms["stamp"], syms["stamp"] + 0x60},
		{"paintbuf", syms["paintbuf"], syms["paintbuf"] + 0x60},
		{"shift_row", syms["shift_row"], syms["shift_row"] + 0x40},
		{"scroll_sky", syms["scroll_sky"], syms["scroll_sky"] + 0x80},
		{"scroll_sleep", syms["scroll_sleep"], syms["scroll_sleep"] + 0x80},
		{"underband", syms["underband"], syms["underband"] + 0x60},
		{"u_pass", syms["u_pass"], syms["u_pass"] + 0x80},
		{"calc_row", syms["calc_row"], syms["calc_row"] + 0x30},
		{"smoke", syms["smoke"], syms["smoke"] + 0x80},
		{"paint_static", syms["paint_static"], syms["paint_static"] + 0x40},
		{"rect_e", syms["rect_e"], syms["rect_e"] + 0x30},
	}
	stepsAt := map[string]int64{}
	calls := map[string]int{}
	loopPC := syms["loop"]
	loopWraps := 0
	steps := 0
	frameTarget := 12
	prevPC := emu.cpu.PC
	for loopWraps < frameTarget && steps < 40000000 {
		pc := emu.cpu.PC
		if pc == prevPC {
			// halted/repoll — skip attribution
		} else {
			for _, s := range segs {
				if pc >= s.lo && pc < s.hi {
					stepsAt[s.name]++
				}
			}
			for _, s := range segs {
				if pc == s.lo {
					calls[s.name]++
				}
			}
		}
		prevPC = pc
		emu.cpu.HaltWakeOnInt = true
		emu.cpu.StepInstructionWithIRQ()
		steps++
		if pc == loopPC {
			loopWraps++
		}
	}
	fmt.Printf("profiled iterations=%d steps=%d\n", loopWraps, steps)
	names := []string{"shift_row", "scroll_sleep", "underband", "u_pass", "smoke", "scroll_sky", "stamp", "paintbuf", "calc_row", "rect_e", "paint_static"}
	for _, n := range names {
		if _, ok := syms[n]; !ok {
			continue
		}
		fmt.Printf("%-12s calls=%6d steps=%8d (~%dkT, ~%dkT/it @3.7T)\n", n, calls[n], stepsAt[n], stepsAt[n]*37/10000, stepsAt[n]*37/10000/int64(max(loopWraps,1)))
	}
}
