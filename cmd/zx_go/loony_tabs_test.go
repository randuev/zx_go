package main

// loony_tabs_test.go — LOONYTABS=1: the v14.4 kill-zone gate.
// v14.0..v14.3 booted with `ldir $C000→relay($9680), 8K` that copied the
// editor's post-RAM-test ZERO scratch over our own baked fixed-bank-2
// tables — melTab($968F), blinkTab($970F) and the data tail($9716) —
// killing the music and corrupting smoke/blink choreo (Seva 2026-10-29:
// "music is now gone as well"). v14.4 deleted the relay save. This gate
// PROVES it: native tape-boot of the shipped loony.tap, then every byte of
// melTab+blinkTab in RAM must equal the same bytes inside the CODE block of
// that very tape (Seva directive: same tape, same core).
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyTabsIntact(t *testing.T) {
	if os.Getenv("LOONYTABS") == "" {
		t.Skip("set LOONYTABS=1")
	}
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
	}
	tapRaw, err := os.ReadFile("/root/nerve-workspace/demos/loony/loony.tap")
	if err != nil {
		t.Fatal(err)
	}
	var code []byte
	var codeStart uint16
	for _, b := range parseTap(tapRaw) {
		if d, ok := b[1].([]byte); ok && len(d) > 0x100 {
			codeStart = b[0].(uint16)
			code = d
		}
	}
	if codeStart == 0 || code == nil {
		t.Fatal("no CODE data block in tap")
	}
	fmt.Printf("tap CODE block: start=$%04X len=%d\n", codeStart, len(code))
	if codeStart != 0x8000 {
		t.Fatalf("unexpected CODE start $%04X", codeStart)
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
	// melTab($968F)..blinkTab($970F)..dataEnd($9716) all sit in FIXED
	// bank 2 = pages 4 ($8000-$9FFF) / 5 ($A000-$BFFF).
	p4 := emu.mem.RAM8KPage(4)
	p5 := emu.mem.RAM8KPage(5)
	rd := func(i int) byte {
		if i < 0x2000 {
			return p4[i]
		}
		return p5[i-0x2000]
	}
	mel, blink := syms["melTab"], syms["blinkTab"]
	if mel == 0 || blink == 0 {
		t.Fatal("syms missing")
	}
	melOff := int(mel - codeStart)
	blinkOff := int(blink - codeStart)
	end := len(code)
	mism := 0
	for _, rng := range [][2]int{{melOff, blinkOff}, {blinkOff, end}} {
		for i := rng[0]; i < rng[1] && i < end; i++ {
			if rd(i) != code[i] {
				mism++
				if mism <= 12 {
					fmt.Printf("  mismatch $%04X ram=%02X tap=%02X\n", codeStart+uint16(i), rd(i), code[i])
				}
			}
		}
	}
	nz := 0
	for i := melOff; i < end; i++ {
		if rd(i) != 0 {
			nz++
		}
	}
	fmt.Printf("melTab[$%04X]+blinkTab[$%04X]..$%04X: %d bytes checked, mismatches=%d, non-zero=%d\n",
		mel, blink, codeStart+uint16(end), end-melOff, mism, nz)
	if mism != 0 {
		t.Fatalf("BAKED TABLES CORRUPTED — relay kill-zone still live (%d mismatches)", mism)
	}
	if nz == 0 {
		t.Fatal("melTab/blinkTab all zeros — music data gone")
	}
	fmt.Println("v14.4 tabs intact: melTab+blinkTab byte-identical to tape block, music data alive")
}
