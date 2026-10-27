// loony_whbox_test.go — LOONYWHBOX=1: at loop heads, dump the wheel-box
// window (cols3..7 rows148..163) bytes and compare against offline-computed
// snap|wheel1@col3 OR wheel2@col5 merges for the CURRENT phase. Print the
// first mismatching row so we can see exactly which bits live has that the
// sprites do not provide (OR-accumulation = wheels never clear, freeze).
package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyWhBox(t *testing.T) {
	if os.Getenv("LOONYWHBOX") == "" {
		t.Skip("set LOONYWHBOX=1")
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
	loopPC := syms["loop"]
	snap0 := syms["SNAP0"]
	w8 := syms["WHL8_0"]
	off := func(y, c int) uint16 {
		return uint16((y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20) + uint16(c)
	}
	hits := 0
	steps := 0
	for hits < 16 && steps < 8000000 {
		if os.Getenv("LOONYWHPH0") != "" {
			// freeze phase: rig pokes wph=0 right before each wrapper runs
			if emu.cpu.PC == syms["whl8_call"] || emu.cpu.PC == syms["whl6_call"] || emu.cpu.PC == syms["whl4_call"] {
				emu.mem.Write(syms["wph"], 0)
			}
		}
		if emu.cpu.PC == loopPC {
			hits++
			ph := int(emu.mem.Read(syms["wph"])) & 7
			// expected = snap0 (80 bytes rows148..163 cols3..7)
			//            OR wheel1(raw@col3) OR wheel2(raw@col5)
			var bad int
			var badRow = -1
			var expRow, livRow string
			idx := 0
			for y := 148; y < 164; y++ {
				for c := 3; c <= 7; c++ {
					r := y - 148
					e := emu.mem.Read(snap0 + uint16(idx))
					// wheel1 byte0/1/2 at col 3/4/5 ; wheel2 at 5/6/7
					if c <= 5 {
						e |= emu.mem.Read(w8 + uint16(ph*51+r*3+(c-3)))
					}
					if c >= 5 {
						e |= emu.mem.Read(w8 + uint16(ph*51+r*3+(c-5)))
					}
					l := emu.mem.Read(0x4000 + off(y, c))
					if l != e {
						bad++
						if badRow < 0 {
							badRow = y
							expRow = fmt.Sprintf("%02X", e)
							livRow = fmt.Sprintf("%02X", l)
						}
					}
					idx++
				}
			}
			fmt.Printf("WHBOX f%02d ph=%d badbytes=%d", hits, ph, bad)
			if badRow >= 0 {
				fmt.Printf(" first@y=%d exp=%s live=%s", badRow, expRow, livRow)
			}
			fmt.Println()
			if hits == 10 {
				// re-walk printing every mismatch
				idx := 0
				for y := 148; y < 164; y++ {
					for c := 3; c <= 7; c++ {
						r := y - 148
						e := emu.mem.Read(snap0 + uint16(idx))
						if c <= 5 {
							e |= emu.mem.Read(w8 + uint16(ph*51+r*3+(c-3)))
						}
						if c >= 5 {
							e |= emu.mem.Read(w8 + uint16(ph*51+r*3+(c-5)))
						}
						l := emu.mem.Read(0x4000 + off(y, c))
						if l != e {
							fmt.Printf("  BAD y=%d c=%d exp=%02X live=%02X\n", y, c, e, l)
						}
						idx++
					}
				}
				fmt.Printf("WHBOX f%02d full live cols3..7:\n", hits)
				for y := 148; y < 164; y++ {
					fmt.Printf(" y%3d:", y)
					for c := 3; c <= 7; c++ {
						fmt.Printf(" %02X", emu.mem.Read(0x4000+off(y, c)))
					}
					fmt.Printf("  | ph%d %02X %02X %02X\n", ph,
						emu.mem.Read(w8+uint16(ph*51+(y-148)*3)),
						emu.mem.Read(w8+uint16(ph*51+(y-148)*3+1)),
						emu.mem.Read(w8+uint16(ph*51+(y-148)*3+2)))
				}
			}
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
}
