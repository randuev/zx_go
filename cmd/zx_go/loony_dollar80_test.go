package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

// TestLoonyDollar80 — catch who paints uniform $80 into display RAM.
// Seva's v14.7 frozen frame decoded to EVERY display byte = $80.
// Hook every byte write to physical display banks (5/7); log value=$80
// writers with PC; also watch for the fatal moment: display going all-$80.
func TestLoonyDollar80(t *testing.T) {
	if os.Getenv("LOONY80") == "" {
		t.Skip("set LOONY80=1")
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

	type w80 struct {
		pc   uint16
		bank int
		addr uint16
	}
	var ring80 []w80
	pcHist := map[uint16]int{}
	armed := false
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		if !armed {
			return
		}
		if (bank == 5 || bank == 7) && addr < 0x1800 {
			if val == 0x80 {
				if len(ring80) < 200000 {
					ring80 = append(ring80, w80{pc: emu.cpu.PC, bank: bank, addr: addr})
					pcHist[emu.cpu.PC]++
				}
			}
		}
	})

	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			armed = true
			t.Logf("LAND f=%d", f)
		}
	}
	if !landed {
		t.Fatal("native land never happened")
	}

	// run 20 seconds of ZX time; per-frame check display-window uniform-$80 fraction
	for fr := 0; fr < 1000; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC < 0x8000 {
			t.Fatalf("ESCAPE f=%d pc=$%04X", fr, emu.cpu.PC)
		}
		if fr%100 == 0 {
			c80, tot := 0, 0
			for i := 0; i < 0x1800; i++ {
				v := emu.mem.Read(uint16(0x4000 + i))
				tot++
				if v == 0x80 {
					c80++
				}
			}
			fmt.Printf("f=%d pc=$%04X display80=%d/%d ring80=%d\n", fr, emu.cpu.PC, c80, tot, len(ring80))
		}
	}
	fmt.Printf("TOTAL $80-writes=%d distinct-PCs=%d\n", len(ring80), len(pcHist))
	for pc, n := range pcHist {
		name := "?"
		for s, v := range syms {
			if v == pc {
				name = s
				break
			}
		}
		fmt.Printf("  pc=$%04X (%s) n=%d\n", pc, name, n)
	}
	c80 := 0
	for i := 0; i < 0x1800; i++ {
		if emu.mem.Read(uint16(0x4000+i)) == 0x80 {
			c80++
		}
	}
	fmt.Printf("END display80=%d/6144 writes_ring=%d\n", c80, len(ring80))
}
