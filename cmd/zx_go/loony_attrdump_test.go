package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyAttrDump(t *testing.T) {
	if os.Getenv("LOONYATTRDUMP") == "" {
		t.Skip("set LOONYATTRDUMP=1")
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
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	// run some frames so loop runs
	for f := 0; f < 30; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	hist := map[byte]int{}
	for i := 0; i < 768; i++ {
		hist[emu.mem.Read(uint16(0x5800+i))]++
	}
	fmt.Printf("displayed-attr histogram: %v\n", hist)
	fmt.Printf("slot4=%02X slot6=%02X\n", emu.mem.GetMMU(1), emu.mem.GetMMU(3))
	// also dump physical banks 5,7 attr areas directly
	for _, b := range []int{5, 7} {
		h := map[byte]int{}
		p := emu.mem.RAM8KPage(b)
		off := 0x1800
		if len(p) >= off+768 {
			for i := 0; i < 768; i++ {
				h[p[off+i]]++
			}
		}
		fmt.Printf("bank%d attrs: %v\n", b, h)
	}
}
