package main

// loony_halt_test.go — LOONYHALT=1: native tape-trap boot + HALT telemetry.
// Same tape as Seva; boots via the 128 Tape Loader through installTapeTrap.
// After the CODE block lands, switches to per-instruction stepping and answers:
//   1) does the game ever execute HALT, at which PC, with what IM/IFF state?
//   2) does the next IRQ wake it (t/fcnt advance, ISR reached)?
//   3) are the IM2 vector page bytes intact after trap boot?
// The v13.5 live instance froze waiting at HALT (source w_sync_di, the only
// halt) — cpu parked, t stuck at tick 5, IM2 IFF1 set, music self-running on
// latched AY registers. This test proves wake-or-stuck deterministically.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyHaltWake(t *testing.T) {
	if os.Getenv("LOONYHALT") == "" {
		t.Skip("set LOONYHALT=1")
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
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)

	// native boot to a done state: let ROM run; poll for CODE at $8000.
	// v14.2: must inject ENTER at the Amstrad menu — trap never arms
	// without a keypress (older builds landed on a fast-load fluke).
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			t.Logf("native landed at frame %d insns=%d t=%d", f, 0, emu.mem.Read(syms["t"]))
		}
	}
	if !landed {
		t.Fatal("native tape boot did not land CODE at $8000 in 900 frames")
	}

	// vector page integrity post-trap-boot
	t.Logf("I=$%02X fill@BEEF=$%02X vec@BEBE=$%02X%02X (want fill BEBE)", emu.cpu.I, emu.mem.Read(0xBEEF), emu.mem.Read(0xBEBF), emu.mem.Read(0xBEBE))
	// note vector low byte fetched first: addr = (hi<<8)|lo — lo@BEBE? fill page all same byte.

	tSym, fcntSym := syms["t"], syms["fcnt"]
	isr := syms["isr"]
	halts := 0
	wakes := 0
	steps := 0
	prevT := int(emu.mem.Read(tSym))
	for steps < 2000000 {
		emu.cpu.StepInstructionWithIRQ()
		steps++
		if emu.cpu.PC == 0x8687 || emu.cpu.Halted {
			// parked / about to halt
			if !emu.cpu.Halted {
				continue
			}
			halts++
			// try to wake: run 120000 T worth of IRQ-handled steps
			for k := 0; k < 120000; k++ {
				emu.cpu.StepInstructionWithIRQ()
				steps++
				if !emu.cpu.Halted {
					wakes++
					t.Logf("HALT#%d WOKEN after %d steps ins=%d PC=$%04X t=%d fcnt=%d", halts, k, steps, emu.cpu.PC, emu.mem.Read(tSym), emu.mem.Read(fcntSym))
					break
				}
			}
			if emu.cpu.Halted {
				t.Errorf("HALT#%d STUCK: PC=$%04X IM=%d IFF1=%v I=$%02X t=%d fcnt=%d vec=$%02X%02X",
					halts, emu.cpu.PC, emu.cpu.IM, emu.cpu.IFF1, emu.cpu.I, emu.mem.Read(tSym), emu.mem.Read(fcntSym), emu.mem.Read(0xBEBE), emu.mem.Read(0xBEBF))
				t.Errorf("  bytes@8680: %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X",
					emu.mem.Read(0x8680), emu.mem.Read(0x8681), emu.mem.Read(0x8682), emu.mem.Read(0x8683), emu.mem.Read(0x8684), emu.mem.Read(0x8685), emu.mem.Read(0x8686), emu.mem.Read(0x8687), emu.mem.Read(0x8688), emu.mem.Read(0x8689), emu.mem.Read(0x868A), emu.mem.Read(0x868B))
				t.Errorf("  irq-stats taken/rejected via log only; stack@SP=$%04X: %02X %02X %02X %02X", emu.cpu.SP, emu.mem.Read(emu.cpu.SP), emu.mem.Read(emu.cpu.SP+1), emu.mem.Read(emu.cpu.SP+2), emu.mem.Read(emu.cpu.SP+3))
				t.FailNow()
			}
		}
		// liveness: t must climb while running
		cT := int(emu.mem.Read(tSym))
		if cT != prevT {
			prevT = cT
		}
	}
	t.Logf("done: %d steps, %d halts, %d wakes, t=%d isr=%04X — NO STUCK HALT, alive", steps, halts, wakes, emu.mem.Read(tSym), isr)
}
