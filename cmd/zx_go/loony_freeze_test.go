package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

// TestLoonyFreezeWatch — v14.7 BLACK-FREEZE hunt (Seva's Fuse .mov: animates
// ~8 s, then pitch-black screen + frozen border ⇒ a cleared bank reached the
// display). Skeleton = proven loony_video_test rig (native tape boot, land on
// IM2+I=$BE, halt-park every frame). At EVERY wake census the DISPLAY bank
// THROUGH THE LIVE $4000 WINDOW (display bank = 5 if bbk bit3=1 else 7) and
// the scratch bank, with the pre-park screenshot already in memory. When a
// wake shows display-lit==0 after painted wakes ⇒ flip landed an erased bank:
// log the tail (t, bbk, PC history), screenshot it, and stop.
func TestLoonyFreezeWatch(t *testing.T) {
	if os.Getenv("LOONYFREEZE") == "" {
		t.Skip("set LOONYFREEZE=1")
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
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			t.Logf("LAND f=%d", f)
		}
	}
	if !landed {
		t.Fatal("native land never happened")
	}
	lp := syms["loop"]
	paintbuf := syms["paintbuf"]
	flipnow := syms["flipnow"]
	bbk := syms["bbk"]
	tg := syms["t"]

	// displayed bank via live window: peek a few sentinel sprite bytes through
	// $4000 (bank decode handled by MMU) — lit census over whole window's
	// bitmap 0x1800 + attrs 0x300 belongs to the displayed bank.
	litWindow := func() int {
		n := 0
		for i := 0; i < 0x1800; i++ {
			if emu.mem.Read(uint16(0x4000+i)) != 0 {
				n++
			}
		}
		return n
	}

	wakes := 0
	prevLit := -1
	for fr := 0; fr < 4000 && !t.Failed(); fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		haltPC := uint16(0xFFFF)
		for o := 0; o < 0x24; o++ {
			if emu.mem.Read(lp+uint16(o)) == 0x76 {
				haltPC = lp + uint16(o) + 1
				break
			}
		}
		if !(emu.cpu.PC == haltPC && emu.cpu.Halted && emu.cpu.I == 0xBE) {
			continue
		}
		wakes++
		bbkv := emu.mem.Read(bbk)
		dbank := 7
		if bbkv&8 != 0 {
			dbank = 5
		}
		lit := litWindow()
		tv := uint16(emu.mem.Read(tg)) | uint16(emu.mem.Read(tg+1))<<8
		mark := ""
		if lit == 0 && wakes > 6 {
			mark = "  <<<<<< BLACK DISPLAY BANK — FLIP LANDED A CLEAR"
		}
		if wakes <= 12 || wakes%20 == 0 || lit == 0 || lit < prevLit-200 {
			t.Logf("WAKE f=%d t=%d bbk=%02X dbank=%d lit=%d%s", fr, tv, bbkv, dbank, lit, mark)
		}
		if lit == 0 && wakes > 6 {
			// catch the paint tail: single-step from here one loop, log PCs at
			// stage landmarks to see whether stamps run and where flip lands
			for o := 0; o < 3000; o++ {
				runOneFrameHeadless(emu, roms.ModelPlus2)
				if emu.cpu.PC == paintbuf {
					t.Logf("T018 PC=$%04X (paintbuf)  bbk=%02X", emu.cpu.PC, emu.mem.Read(bbk))
					break
				}
			}
			for o := 0; o < 3000; o++ {
				runOneFrameHeadless(emu, roms.ModelPlus2)
				if emu.cpu.PC == flipnow {
					t.Logf("T018b PC=$%04X (flipnow) A=%02X", emu.cpu.PC, emu.cpu.A)
					break
				}
			}
			t.Fatalf("BLACK-FREEZE reproduced f=%d t=%d bbk=%02X dbank=%d", fr, tv, bbkv, dbank)
		}
		prevLit = lit
	}
	t.Logf("done wakes=%d (no black freeze reproduced)", wakes)
}
