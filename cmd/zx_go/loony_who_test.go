// loony_who_test.go — LOONYWHO=1: after native land, NOP each wheel stamp
// call site (CD lo hi -> 00 00 00) one at a time and re-scan the wheel box
// rows148..163 cols3..7 for residual non-snap bytes. A residual that
// survives NOPing the wheel stamp at curX=24 (bx3) means SOMETHING ELSE
// paints into the box (the bit7 garbage seen in loony_whbox_test).
package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyWho(t *testing.T) {
	if os.Getenv("LOONYWHO") == "" {
		t.Skip("set LOONYWHO=1")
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
	// wheel wrapper call sites: scan code window for CD <lo> <hi>
	findCalls := func(target uint16) []uint16 {
		var out []uint16
		lo, hi := byte(target), byte(target>>8)
		for a := uint16(0x8000); a < 0x8700; a++ {
			if emu.mem.Read(a) == 0xCD && emu.mem.Read(a+1) == lo && emu.mem.Read(a+2) == hi {
				out = append(out, a)
			}
		}
		return out
	}
	c8 := findCalls(syms["whl8_call"])
	c4 := findCalls(syms["whl4_call"])
	c6 := findCalls(syms["whl6_call"])
	fmt.Printf("CALLS whl8=%v whl4=%v whl6=%v\n", c8, c4, c6)
	off := func(y, c int) uint16 {
		return uint16((y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20) + uint16(c)
	}
	loopPC := syms["loop"]
	snap0 := syms["SNAP0"]
	// scan helper: box bytes minus snap, nonzero count
	boxDiff := func() int {
		n := 0
		idx := 0
		for y := 148; y < 164; y++ {
			for c := 3; c <= 7; c++ {
				l := emu.mem.Read(0x4000 + off(y, c))
				s := emu.mem.Read(snap0 + uint16(idx))
				if l != s {
					n++
				}
				idx++
			}
		}
		return n
	}
	runLoops := func(n int) {
		hits := 0
		steps := 0
		for hits < n && steps < 2000000 {
			if emu.cpu.PC == loopPC {
				hits++
			}
			emu.cpu.StepInstructionWithIRQ()
			steps++
		}
	}
	runLoops(6)
	fmt.Printf("ALL wheels live: boxDiff=%d\n", boxDiff())
	// global stamp-off: make stamp immediately RET — display = statics +
	// restores only; box must then equal snap exactly.
	stPC := syms["stamp"]
	fmt.Printf("stamp@%04X opcode=%02X\n", stPC, emu.mem.Read(stPC))
	emu.mem.Write(stPC, 0xC9)
	a1 := 0x4000 + off(148, 3)
	a2 := 0x4000 + off(152, 3)
	prevObs := emu.mem.WriteObserver
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if prevObs != nil {
			prevObs(addr, val, 0)
		}
		if addr == a1 || addr == a2 {
			fmt.Printf("W $%04X=%02X pc=$%04X snap148=%02X snap152=%02X\n",
				addr, val, emu.cpu.PC,
				emu.mem.Read(snap0+0), emu.mem.Read(snap0+20))
		}
	}
	runLoops(3)
	n := boxDiff()
	fmt.Printf("STAMP-OFF: boxDiff=%d\n", n)
	if n > 0 {
		idx := 0
		for y := 148; y < 164; y++ {
			for c := 3; c <= 7; c++ {
				l := emu.mem.Read(0x4000 + off(y, c))
				s := emu.mem.Read(snap0 + uint16(idx))
				if l != s {
					fmt.Printf("  RES y=%d c=%d snap=%02X live=%02X\n", y, c, s, l)
				}
				idx++
			}
		}
	}
	// NOP the two whl8 call sites
	for _, a := range c8 {
		emu.mem.Write(a, 0x00)
		emu.mem.Write(a+1, 0x00)
		emu.mem.Write(a+2, 0x00)
	}
	runLoops(6)
	fmt.Printf("NOP whl8: boxDiff=%d (residual = whl4/whl6 or stranger)\n", boxDiff())
	// restore whl8 calls fully, NOP whl4
	c8t := syms["whl8_call"]
	for _, a := range c8 {
		emu.mem.Write(a, 0xCD)
		emu.mem.Write(a+1, byte(c8t))
		emu.mem.Write(a+2, byte(c8t>>8))
	}
	for _, a := range c4 {
		emu.mem.Write(a+1, 0x00)
		emu.mem.Write(a+2, 0x00)
	}
	// careful: keep CD and disable differently — set hi byte to something safe
	// simpler: NOP whole instruction back properly
	for _, a := range c4 {
		emu.mem.Write(a, 0x00)
		emu.mem.Write(a+1, 0x00)
		emu.mem.Write(a+2, 0x00)
	}
	runLoops(6)
	fmt.Printf("NOP whl4: boxDiff=%d\n", boxDiff())
}
