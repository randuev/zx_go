package main

// loony_flipblank_test.go — LOONYFLIP=1: the flip-inside-blank LAW GATE.
//
// Root cause under test (loony v14.7, real +2 "nothing renders correctly"):
// the v14.7 loop flips the $4000 display bank (pg $0D <-> $07) AFTER
// paintbuf, ~14k T after vsync = inside the ACTIVE DISPLAY. Real ULA
// fetches display RAM per scanline, so every frame shows bank(from) for
// rows above the flip row and bank(to) below — a horizontal seam marching
// at a fixed row (~60), with half the picture one frame late. The classic
// repository law (loony.zasm header): PA flip INSIDE vertical blank only.
//
// Emulator blindness this gate repairs: zx_go render() historically
// snapshotted GetPage(ScreenPage) once at frame end, so mid-frame flips
// were invisible BY CONSTRUCTION — every census/video gate stayed green on
// broken hardware behaviour. The fidelity patch (Memory.SetScreenFlipObserver
// + ULA flip journal + per-row bank split in Render) makes the emulator
// agree with the hardware; THIS gate asserts the law: ZERO display-bank
// flips may land on raster rows 0..191.
//
// Boots loony.tap NATIVELY through the tape trap (same path as Seva's +2).
// Negative control: the shipped v14.7 tap MUST fail this gate.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyFlipBlank(t *testing.T) {
	if os.Getenv("LOONYFLIP") == "" {
		t.Skip("set LOONYFLIP=1")
	}
	tap := os.Getenv("LOONYFLIP_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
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
	emu.cpu.HaltWakeOnInt = true // v14 law: INT must wake halt in headless rigs
	if err := loadTapeFile(emu, tap); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)

	// native boot: ENTER choreography identical to loony_native_test
	landed := false
	for f := 0; f < 3000 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		if f == 80 {
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
		if f == 160 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		if f == 200 {
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		emu.ula.Render() // consume journal during boot
		// LAND LAW: IM2 with I=$BE — byte-at-$8000 matching is a
		// boot-ROM false positive (128 editor HALTs at $80F3 itself).
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			t.Logf("LANDED at frame %d pc=$%04X", f, emu.cpu.PC)
		}
	}
	if !landed {
		t.Fatal("native land never happened (IM2/I=$BE never reached)")
	}

	// observe 30 demo frames; render each so the journal timestamps are
	// per-frame (anchor resets at every render)
	var violations []string
	var seen [200]string
	nObs := 0
	for f := 0; f < 30; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		evs := emu.ula.ScreenFlipJournal()
		for _, ev := range evs {
			nObs++
			line := fmt.Sprintf("frame %d: flip %d->%d at T=%d row=%d", f, ev.From, ev.To, ev.TStatesInFrame, ev.Row)
			if nObs < 200 {
				seen[nObs-1] = line
			}
			if ev.Row >= 0 && ev.Row < 192 {
				violations = append(violations, line)
			}
		}
		img := emu.ula.Render()
		if f == 29 {
			if err := savePNGAtomic("/tmp/loony_flipblank_frame.png", img); err != nil {
				t.Logf("png: %v", err)
			}
		}
	}
	fmt.Printf("flip journal: %d flips over 30 observed frames\n", nObs)
	for i := 0; i < nObs && i < 12; i++ {
		fmt.Println(" ", seen[i])
	}
	if len(violations) > 0 {
		// document the seam: banks actually differ at the flip row?
		b5 := emu.mem.RAM8KPage(10) // bank5 first 8K (law: 10=bank5)
		b7 := emu.mem.RAM8KPage(14) // bank7 first 8K (law: 14=bank7)
		r := 0
		diffRows := 0
		for y := 0; y < 192; y++ {
			d := false
			for x := 0; x < 32; x++ {
				off := canonicalOff(y, x)
				if b5[off] != b7[off] {
					d = true
				}
			}
			if d {
				diffRows++
				if r == 0 {
					r = y
				}
			}
		}
		fmt.Printf("banks 5/7 differ on %d/192 rows (first=%d) — seam is a REAL visible tear, not cosmetic\n", diffRows, r)
		t.Errorf("LAW VIOLATION: %d display-bank flips landed INSIDE active display rows 0..191 (first: %s) — flip must be inside vertical blank", len(violations), violations[0])
	}
	if nObs == 0 {
		t.Errorf("no flips observed in 30 frames — scroll/flip dead, gate cannot prove the law")
	}
}

// canonicalOff maps (y,x byte) to the classic ULA screen offset inside the
// $4000 window (bank-relative): third*0x800 + pixelRow*0x100 +
// charRow*0x20 + c.
func canonicalOff(y, x int) int {
	return (y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20 + x
}
