package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

// TestLoonyRedHand — catch the display-memory killer RED-HANDED.
// Native tape boot (video-rig skeleton). Post-land, hook the physical RAM
// write hook: every store into bank 5/7 display RAM with PC captured via
// cpu.PC (SetRAMWriteHook gives bank+addr+val; PC from CPU closure).
// Run 3000 frames; ESCAPE (pc<0x8000) or frames exhausted. Then classify:
// writer PC histogram with zero-writes, last 40 writes, paging.
func TestLoonyRedHand(t *testing.T) {
	if os.Getenv("LOONYRED") == "" {
		t.Skip("set LOONYRED=1")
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

	type wrec struct {
		pc   uint16
		bank int
		addr uint16
		val  byte
	}
	var ring []wrec
	type seenrec struct{ bank int; pc uint16; addr uint16; val byte }
	var seen []seenrec
	armed := false
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		if !armed {
			return
		}
		if bank == 5 || bank == 7 {
			if len(ring) < 60000 {
				ring = append(ring, wrec{pc: emu.cpu.PC, bank: bank, addr: addr, val: val})
			}
		}
		{
			seen = append(seen, seenrec{bank: bank, pc: emu.cpu.PC, addr: addr, val: val})
			if len(seen) > 6000 {
				seen = seen[len(seen)-3000:]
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

	escape := false
	firstPaint := 0
	seenIter := 0
	prevCount := 0
	for fr := 0; fr < 3000 && !escape; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC < 0x8000 {
			escape = true
			t.Fatalf("ESCAPE f=%d pc=$%04X", fr, emu.cpu.PC)
		}
		// one full loop iteration = observed every time PC passes loop head
		// haltonpc loop address is fragile; instead every 16 frames snapshot:
		if fr%16 == 0 {
			n := len(seen)
			if prevCount > n { // ring trimmed since last snapshot
				prevCount = n
			}
			chunk := seen[prevCount:]
			prevCount = n
			seenIter++
			if seenIter <= 30 {
				var b5, b7 int
				var zeros, paints int
				pcs := map[uint16]int{}
				for _, w := range chunk {
					if w.bank == 5 {
						b5++
					} else {
						b7++
					}
					if w.val == 0 {
						zeros++
					} else {
						paints++
					}
					pcs[w.pc]++
				}
				// sample first 6 + last 6
				s := ""
				for i, w := range chunk {
					if i >= 6 && i < len(chunk)-6 {
						continue
					}
					s += fmt.Sprintf(" b%d$%04X<=%02X@%04X", w.bank, w.addr, w.val, w.pc)
				}
				fmt.Printf("ITER%02d f=%d n=%d b5=%d b7=%d zeros=%d paints=%d%s\n", seenIter, fr, len(chunk), b5, b7, zeros, paints, s)
			}
		}
		_ = firstPaint
	}
	// END census THROUGH THE LIVE MMU WINDOW (RAM8KPage takes an 8K-page
	// index, not the 16K bank number — reading it produced the false
	// bank5lit=0 census; live window at known slot state is ground truth).
	litBmp, litAttr := 0, 0
	for i := 0; i < 0x1800; i++ {
		if emu.mem.Read(uint16(0x4000+i)) != 0 {
			litBmp++
		}
	}
	for i := 0; i < 0x300; i++ {
		if emu.mem.Read(uint16(0x5800+i)) != 0 {
			litAttr++
		}
	}
	bbkv := emu.mem.Read(syms["bbk"])
	dbank := 7
	if bbkv&8 != 0 {
		dbank = 5
	}
	t.Logf("END escape=%v displaybank=%d liveBmpLit=%d/6144 liveAttrLit=%d/768 writes=%d", escape, dbank, litBmp, litAttr, len(ring))

	byPC := map[uint16][2]int{}
	for _, w := range ring {
		e := byPC[w.pc]
		e[0]++
		if w.val == 0 {
			e[1]++
		}
		byPC[w.pc] = e
	}
	fmt.Printf("--- display-RAM writer PCs (bank5/7, post-land, %d writes) ---\n", len(ring))
	for pc, e := range byPC {
		fmt.Printf("  pc=$%04X writes=%6d zeros=%6d\n", pc, e[0], e[1])
	}
	fmt.Printf("--- last 48 display writes ---\n")
	for i := len(ring) - 48; i < len(ring); i++ {
		if i < 0 {
			continue
		}
		w := ring[i]
		fmt.Printf("  b%d $%04X<=$%02X pc=$%04X\n", w.bank, w.addr, w.val, w.pc)
	}
}

// reportSeen classifies physical $4000-window writes per iteration.
func reportSeenTB(t *testing.T, seen []struct {
	bank int
	pc   uint16
	addr uint16
	val  byte
}, first int) {
}
