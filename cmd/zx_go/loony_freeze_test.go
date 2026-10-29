package main

// loony_freeze_test.go — LOONYFREEZE=1: catch who overwrites the CODE page.
// Hardware + native-emulator reports: after a few frames the screen freezes
// (t stuck ~5) while ISR music plays. Live telnet on the frozen +2 instance
// proved loony.bin byte $8303 ($3C INC A in title's ttli loop) is REPLACED
// at runtime by stamp sprite bytes ($32,$FE,$88...) and title then spins.
// This guard boots by injection (deterministic), installs a WriteObserver over
// the whole code page ($8000-$87FF), and FAILS the moment any write lands in
// the code window — with PC, HL/DE/A, scrbase, curX/curY and swb live.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyFreeze(t *testing.T) {
	if os.Getenv("LOONYFREEZE") == "" {
		t.Skip("set LOONYFREEZE=1")
	}
	tapRaw, _ := os.ReadFile("/root/nerve-workspace/demos/loony/loony.tap")
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
	}
	blocks := balParseTapBlocks(t, tapRaw)
	var coreData []byte
	var coreAddr uint16
	for i := range blocks {
		b := blocks[i]
		if b.hdr && b.typ == 3 && i+1 < len(blocks) && trimName(b.name) == "LOONY" {
			coreData, coreAddr = blocks[i+1].data, b.start
		}
	}
	_ = coreAddr
	if coreData == nil {
		t.Fatal("LOONY code block not found")
	}
	prevFlags := cliFlagsActive
	nf := cliFlags{}
	nf.noSound = true
	nf.headless = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prevFlags }()
	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatal(err)
	}
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true // v14 law: INT must wake halt in headless rigs
	// NATIVE boot — injection never bites (established). Tape trap + held ENTER.
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	// v14.6 FINAL law (tabs/stab recipe): real land = IM2 + I=$BE (our ISR
	// install). Byte-at-loop matching and $F3-peek are boot-ROM transients —
	// v14.6 gates kept "landing" on the 128 editor's own RAM/halt.
	lp := syms["loop"]
	want1, want2 := coreData[lp-0x8000], coreData[lp+2-0x8000]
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
		t.Fatalf("native land never happened (loop@$%04X never showed tape bytes $%02X..$%02X)", lp, want1, want2)
	}
	t.Logf("native landed with tape loop prologue")
	sawHalt := false
	for o := 0; o < 0x24; o++ {
		if emu.mem.Read(lp+uint16(o)) == 0x76 {
			sawHalt = true
		}
	}
	if !sawHalt {
		t.Fatalf("no HALT($76) within loop+$0..$24 — wrong loop landing?")
	}

	var poisonPC uint16
	var poisonAddr uint16
	var poisonVal byte
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if addr >= 0x8000 && addr <= 0x87FF && poisonPC == 0 {
			poisonPC = emu.cpu.PC
			poisonAddr = addr
			poisonVal = val
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()

	// native boot timing matters: telnet live repro needs free-running
	// frames (real IRQ cadence), manual stepping never bites.
	mism := 0
	// v14.6 stability law: after land the CPU must PARK in the halt loop —
	// PC inside [loop, loop+0x24) with Halted set. While parked the code
	// bytes are compared to the tape every frame (the real invariant). If
	// PC leaves the loop range, land has been evicted (tape trap re-booted)
	// — fail loudly with live state.
	parked := false
	evicted := -1
	for fr := 0; fr < 200 && poisonPC == 0; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if parked && fr%10 == 0 {
			img := emu.ula.LastFrame()
			if img != nil {
				path := fmt.Sprintf("/tmp/loony_frz_%03d.png", fr)
				if err := savePNGAtomic(path, img); err != nil {
					t.Logf("png fail %s: %v", path, err)
				}
			}
		}
		b1 := emu.mem.Read(lp)
		b2 := emu.mem.Read(lp + 2)
		if parked && (b1 != want1 || b2 != want2) && mism == 0 && evicted < 0 {
			evicted = fr
			t.Errorf("CODE PAGE EVICTED at frame %d: loop=$%04X got $%02X $%02X (want $%02X $%02X) pc=$%04X IM=%d t=$%02X — land lost",
				fr, lp, b1, b2, want1, want2, emu.cpu.PC, emu.cpu.IM, emu.mem.Read(syms["t"]))
			mism++
		}
		if !parked {
			pc := emu.cpu.PC
			if pc >= lp && pc < lp+0x24 && emu.cpu.Halted && emu.cpu.IM == 2 {
				parked = true
				t.Logf("parked in halt loop at frame %d pc=$%04X t=$%02X", fr, pc, emu.mem.Read(syms["t"]))
			}
		}
	}
	if !parked {
		t.Errorf("CPU never parked in halt loop — land evicted? pc=$%04X halted=%v IM=%d t=$%02X",
			emu.cpu.PC, emu.cpu.Halted, emu.cpu.IM, emu.mem.Read(syms["t"]))
	}
	if poisonPC == 0 && mism == 0 && parked {
		t.Logf("stable: code page byte-identical to tape, parked in loop, t=$%02X", emu.mem.Read(syms["t"]))
		return
	}
	t.Errorf("CODE PAGE WRITE: $%04X <= $%02X from PC=$%04X", poisonAddr, poisonVal, poisonPC)
	t.Errorf("  AF=$%02X%02X BC=$%04X DE=$%04X HL=$%04X IX=$%04X IY=$%04X SP=$%04X",
		emu.cpu.A, emu.cpu.F, emu.cpu.BC(), emu.cpu.DE(), emu.cpu.HL(), emu.cpu.IX, emu.cpu.IY, emu.cpu.SP)
	t.Errorf("  scrbase=$%02X curX=$%02X curY=$%02X swb=$%02X sht=$%02X bx0=$%02X",
		emu.mem.Read(syms["scrbase"]), emu.mem.Read(syms["curX"]), emu.mem.Read(syms["curY"]),
		emu.mem.Read(syms["swb"]), emu.mem.Read(syms["sht"]), emu.mem.Read(syms["bx0"]))
	t.Errorf("  t=$%02X tx=$%02X ttli=$%02X fcnt=$%02X bbuf=$%02X bbk=$%02X",
		emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["ttli"]),
		emu.mem.Read(syms["fcnt"]), emu.mem.Read(syms["bbuf"]), emu.mem.Read(syms["bbk"]))
	t.Errorf("  mmu slots: $4000=%02X $6000=%02X $8000=%02X $A000=%02X $C000=%02X $E000=%02X",
		emu.mem.GetMMU(2), emu.mem.GetMMU(3), emu.mem.GetMMU(4), emu.mem.GetMMU(5), emu.mem.GetMMU(6), emu.mem.GetMMU(7))
	// disassemble around the writer PC from RAM
	t.Logf("bytes near writer PC:")
	for a := poisonPC & 0xFF80; a < poisonPC+0x40; a += 16 {
		line := ""
		for k := 0; k < 16; k++ {
			line += fmt.Sprintf("%02X ", emu.mem.Read(a+uint16(k)))
		}
		t.Logf("  $%04X: %s", a, line)
	}
}
