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
	// v14.5 regression hunter: who zeroes melTab head?
	type zw struct {
		pc, addr uint16
		val      byte
		landed   bool
		fr       int
		hl, ix   uint16
		e, b     byte
		note     string
	}
	var zeros []zw
	landSeen := false
	curFrame := 0
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr == 0x8A25 || addr == 0x8A26 {
			fmt.Printf("SNAPP-W pc=$%04X addr=$%04X val=$%02X ix=$%04X hl=$%04X ry=%02X ry2=%02X passI=%02X u_nb=%02X\n", emu.cpu.PC, addr, val, emu.cpu.IX, emu.cpu.HL(), emu.mem.Read(0x8943), emu.mem.Read(0x8944), emu.mem.Read(0x8A27), emu.mem.Read(0x8A28))
		}
		if addr >= 0x9690 && addr <= 0x9717 && len(zeros) < 4000 {
			w := zw{pc: emu.cpu.PC, addr: addr, val: val, landed: landSeen, fr: curFrame, hl: emu.cpu.HL(), ix: emu.cpu.IX, e: emu.cpu.E, b: emu.cpu.B}
			if addr >= 0x9680 && addr <= 0x96B0 {
				w.note = fmt.Sprintf("snapP=%02X%02X passI=%02X u_nb=%02X ry=%02X ry2=%02X sp=%04X scrbase=%02X",
					emu.mem.Read(0x8A26), emu.mem.Read(0x8A25), emu.mem.Read(0x8A27),
					emu.mem.Read(0x8A28), emu.mem.Read(0x8A41), emu.mem.Read(0x8A42), emu.cpu.SP, emu.mem.Read(0x8A2B))
			}
			zeros = append(zeros, w)
		}
	}
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		curFrame = f
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			landSeen = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		for _, z := range zeros {
			fmt.Printf("ZWR pc=$%04X addr=$%04X val=$%02X\n", z.pc, z.addr, z.val)
		}
		t.Fatal("no land")
	}
	nl := 0
	for _, z := range zeros {
		if z.landed {
			nl++
			if nl <= 40 {
				fmt.Printf("POST pc=$%04X addr=$%04X val=$%02X\n", z.pc, z.addr, z.val)
			}
		}
	}
	fmt.Printf("post-land writes to table window: %d (log=%d)\n", nl, len(zeros))
	for _, z := range zeros {
		if z.addr >= 0x969C && z.addr <= 0x96AC {
			if z.note != "" {
				fmt.Printf("CAP f=%d pc=$%04X hl=$%04X ix=$%04X b=%02X %s\n", z.fr, z.pc, z.hl, z.ix, z.b, z.note)
			}
		}
	}
	fmt.Printf("RAM@land $969C..$96AB: ")
	for a := 0x969C; a <= 0x96AB; a++ {
		fmt.Printf("%02X ", emu.mem.Read(uint16(a)))
	}
	fmt.Println()
	// keep watching through gameplay — the zeroer may strike post-land
	for f := 0; f < 40; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	emu.mem.WriteObserver = nil
	fmt.Printf("table-window writes total (pre+post land): %d\n", len(zeros))
	for _, z := range zeros {
		fmt.Printf("  pc=$%04X addr=$%04X val=$%02X\n", z.pc, z.addr, z.val)
	}
	// v14.4 tabs lived in FIXED bank 2; with v14.5 double-buffer the $8000
	// slot is STILL fixed bank 2, but read through the live window so the
	// comparison cannot be fooled by physical-page indexing.
	rd := func(i int) byte { return emu.mem.Read(uint16(codeStart) + uint16(i)) }
	mel, blink := syms["melTab"], syms["blinkTab"]
	if mel == 0 || blink == 0 {
		t.Fatal("syms missing")
	}
	fmt.Printf("land mmu: $8000slot=%02X $C000slot=%02X\n", emu.mem.GetMMU(4), emu.mem.GetMMU(6))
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
