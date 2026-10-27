package main

// loony_probe_test.go — LOONYPROBE=1: v14 loop-liveness probe. After native
// land, step and report every visit to loop/haltRet/quit/kflag-set until 40
// loop iterations or 12M steps. Finds why the budget gate saw 0 iterations.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyProbe(t *testing.T) {
	if os.Getenv("LOONYPROBE") == "" {
		t.Skip("set LOONYPROBE=1")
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
	emu.cpu.HaltWakeOnInt = true // v14 halt-first loop needs INT wake in direct-step rigs
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		if f == 80 {
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
		if f == 160 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no native land")
	}
	loopPC := syms["loop"]
	quitPC := syms["quit"]
	kflag := syms["kflag"]
	mile := syms["mile"]
	tSym := syms["t"]
	bb := syms["bbk"]
	sb := syms["scrbase"]
	fmt.Printf("probe loop=$%04X quit=$%04X pc=$%04X\n", loopPC, quitPC, emu.cpu.PC)
	prevK := uint8(0)
	loopHits := 0
	lastReportPC := uint16(0)
	stuck := uint16(0)
	stuckN := 0
	for steps := 0; steps < 12000000; steps++ {
		pc := emu.cpu.PC
		if pc == loopPC {
			loopHits++
			if loopHits <= 8 || loopHits%10 == 0 {
				fmt.Printf("loop hit %d t=%d mile=%d bbk=%d scrbase=%d pc=$%04X\n",
					loopHits, emu.mem.Read(tSym), emu.mem.Read(mile), emu.mem.Read(bb), emu.mem.Read(sb), pc)
			}
			if loopHits >= 40 {
				fmt.Println("PROBE OK: 40 loop iterations")
				return
			}
		}
		if pc == quitPC {
			fmt.Printf("QUIT seen at step %d loopHits=%d\n", steps, loopHits)
			return
		}
		k := emu.mem.Read(kflag)
		if k != prevK {
			fmt.Printf("kflag %d->%d at step %d pc=$%04X\n", prevK, k, steps, pc)
			prevK = k
		}
		if pc == stuck {
			stuckN++
			if stuckN == 200000 {
				fmt.Printf("STUCK at pc=$%04X (200k steps) mile=%d t=%d\n", pc, emu.mem.Read(mile), emu.mem.Read(tSym))
				return
			}
		} else {
			if stuckN > 100000 && stuck != 0 {
				fmt.Printf("left $%04X after %d steps -> $%04X\n", stuck, stuckN, pc)
			}
			stuck = pc
			stuckN = 1
		}
		lastReportPC = pc
		emu.cpu.StepInstructionWithIRQ()
	}
	fmt.Printf("probe end: loopHits=%d lastpc=$%04X\n", loopHits, lastReportPC)
}
