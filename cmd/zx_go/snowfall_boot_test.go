package main

// snowfall_boot — runs SnowFall's extracted boot.bin ($5CCB origin, 7424 B)
// directly on the +2 core with the Beta interface mounted, so its TR-DOS
// trap calls ($3D13/$3D2F) reach the WD1793 and its sector loads land in
// RAM — the live load-witness for the scroller origin hunt (2026-11-17).
// The Pentagon path cannot work yet: the fork maps ROM over $4000-$7FFF on
// Pentagon, so the boot menu's flag byte $5C3B is a ROM constant whose bit 5
// never latches (the menu gate spins forever).
//
// Run: SNOWBOOT=1 go test ./cmd/zx_go -run TestSnowFallBootDirect -count=1 -v
// Then LOOK at /tmp/snowab/sf_frame*.png and the PC histogram.

import (
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowFallBootDirect(t *testing.T) {
	if os.Getenv("SNOWBOOT") != "1" {
		t.Skip("SNOWBOOT=1 required")
	}
	prev := cliFlagsActive
	nf := cliFlags{}
	nf.noSound = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()

	bin, err := os.ReadFile("/root/nerve-workspace/demos/snowfall/boot.bin")
	if err != nil {
		t.Fatal(err)
	}
	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatal(err)
	}
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true
	// Boot +2 out of © into the 128 editor first (proven rig preamble).
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	// Install TR-DOS ROM + Beta port routing with the real disk mounted.
	if err := emu.mountTRD(0, "/root/nerve-workspace/demos/snowfall/snow.trd"); err != nil {
		t.Fatal(err)
	}
	// Land boot.bin at its native origin.
	for i, v := range bin {
		emu.mem.Write(uint16(0x5CCB+i), v)
	}
	emu.cpu.SP = 0x05E0
	emu.cpu.PC = 0x5CCB
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1

	frames := 3000
	fmt.Sscanf(os.Getenv("SNOWBOOTFRAMES"), "%d", &frames)
	if frames <= 0 {
		frames = 3000
	}
	hist := map[uint16]int{}
	writes := map[uint16]int{}
	emu.cpu.AddPreFetchHook("sf", func(pc uint16) {
		hist[pc]++
	})
	// Sector-load witness: RAM writes in the load windows.
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if (addr >= 0x4000 && addr < 0x8000) || addr >= 0xC000 {
			writes[addr]++
		}
	}
	for f := 0; f < frames; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if f%600 == 599 {
			p := fmt.Sprintf("/tmp/snowab/sf_frame%d.png", f+1)
			_ = savePNGAtomic(p, emu.lastFrame())
			intrq, drq := emu.betaDisk.FDC.Intrq(), emu.betaDisk.FDC.Drq()
			fmt.Printf("f=%d pc=$%04X intrq=%v drq=%v writes=%d\n", f+1, emu.cpu.PC, intrq, drq, len(writes))
		}
	}
	keys := make([]uint16, 0, len(hist))
	for k := range hist {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return hist[keys[i]] > hist[keys[j]] })
	fmt.Println("TOP PC (exec counts):")
	for i, k := range keys {
		if i >= 25 {
			break
		}
		fmt.Printf("  $%04X %d\n", k, hist[k])
	}
	wk := make([]uint16, 0, len(writes))
	for k := range writes {
		wk = append(wk, k)
	}
	sort.Slice(wk, func(i, j int) bool { return writes[wk[i]] > writes[wk[j]] })
	fmt.Println("TOP WRITE addr:")
	for i, k := range wk {
		if i >= 20 {
			break
		}
		fmt.Printf("  $%04X %d\n", k, writes[k])
	}
	fmt.Printf("fdc intrq=%v drq=%v track=%d sector=%d\n",
		emu.betaDisk.FDC.Intrq(), emu.betaDisk.FDC.Drq(), emu.betaDisk.FDC.ReadTrackReg(), emu.betaDisk.FDC.ReadSectorReg())
}
