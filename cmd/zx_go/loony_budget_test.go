package main

// loony_budget_test.go — LOONY=1: T-state budget gauge. Boot the demo, then
// manually step ~40 main-loop iterations recording T-states at loop head,
// paintbuf entry, post-paint (PC just past the halt opcode, pre-di) and the
// IM2 ISR. ISR entries between paintbuf and post-paint prove paint overran a
// vsync (frame budget busted => bank flip mid-paint => doubled-train
// flicker on real +2, invisible in single-shot captures). Seva video
// 2026-10-25.
import (
	"fmt"
	"sort"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyBudget(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
	}
	tapPath := "/root/nerve-workspace/demos/loony/loony.tap"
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
	// NATIVE tape-boot (injection boot never reaches v13.x loop — the old
	// gate measured 0/0 iterations = guarded nothing; negative-control law).
	if err := loadTapeFile(emu, tapPath); err != nil {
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
		t.Fatal("native land never happened")
	}

	loopPC := syms["loop"]
	pbPC := syms["paintbuf"]
	// halt arrival: scan the loop window for the HALT opcode (0x76) in RAM
	// instead of trusting a fixed offset — a previous +21 assumption was a
	// stale v12 constant; parked PC $8165 = loop+0x3B in v13.6.
	// v14: paint END = EI immediately after `call paintbuf` (CD lo hi FB).
	// The old "first HALT in window" is the loop-head HALT which now
	// PRECEDES paintbuf -> tPost < tPaint -> underflow garbage.
	pbLo := byte(pbPC & 0xFF)
	pbHi := byte(pbPC >> 8)
	paintEnd := uint16(0)
	for a := loopPC; a < loopPC+0x80-3; a++ {
		if emu.mem.Read(a) == 0xCD && emu.mem.Read(a+1) == pbLo &&
			emu.mem.Read(a+2) == pbHi {
			// v14 has the milestone OUT blocks between the call and EI;
			// forward-scan for the first EI (0xFB) after the call.
			for b := a + 3; b < loopPC+0x80; b++ {
				if emu.mem.Read(b) == 0xFB {
					paintEnd = b
					break
				}
			}
			break
		}
	}
	if paintEnd == 0 {
		t.Fatal("call paintbuf + ei not found in loop window")
	}
	haltRet := paintEnd
	isrPC := syms["isr"]
	txSym := syms["tx"]

	var tLoop, tPaint, tPost uint64
	var paintT, totalT, overrunCnt, iters uint64
	var isrTS []uint64
	var isrPeriodSum, isrCnt uint64
	steps := 0
	pcHist := map[uint16]int{}
	for iters < 40 && steps < 12000000 {
		steps++
		pc := emu.cpu.PC
		if pc >= 0x8000 && pc < 0x87FF {
			pcHist[pc]++
		}
		if pc == loopPC {
			if tLoop != 0 && tPost != 0 {
				if iters > 0 {
					isrInPaint := 0
					for _, ts := range isrTS {
						if ts > tPaint && ts < tPost {
							isrInPaint++
						}
					}
					if isrInPaint > 0 {
						overrunCnt++
					}
					fmt.Printf("it%02d tx=%3d paint=%6d total=%6d isrDuringPaint=%d\n",
						iters, emu.mem.Read(txSym), tPost-tPaint, emu.cpu.Tstates()-tLoop, isrInPaint)
					paintT += tPost - tPaint
					totalT += emu.cpu.Tstates() - tLoop
				}
				iters++
			}
			tLoop = emu.cpu.Tstates()
			tPaint, tPost = 0, 0
		}
		if pc == pbPC && tPaint == 0 {
			tPaint = emu.cpu.Tstates()
		}
		if pc == haltRet {
			// NOTE: at HALT wake-up the core parks PC at halt+1 with
			// Halted still true for one step — requiring !Halted here
			// meant tPost never got set and the gate armed nothing.
			tPost = emu.cpu.Tstates()
		}
		if pc == isrPC {
			t := emu.cpu.Tstates()
			if len(isrTS) > 0 && len(isrTS)%2 == 0 && len(isrTS) >= 2 {
				prev := isrTS[len(isrTS)-2]
				if t > prev && t-prev < 100000 {
					isrPeriodSum += t - prev
					isrCnt++
				}
			}
			// track only entry times every other visit (entry vs exit same PC)
			if len(isrTS) == 0 || t-isrTS[len(isrTS)-1] > 1000 {
				isrTS = append(isrTS, t)
			}
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	if len(pcHist) > 0 {
		type kv struct{k uint16; v int}
	type kv2 struct{k string; v int}
		var all []kv
		for k, v := range pcHist { all = append(all, kv{k, v}) }
		sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
		// attribute PCs to enclosing function label
		names := []string{}
		for n := range syms {
			if syms[n] >= 0x8000 && syms[n] < 0x8800 {
				names = append(names, n)
			}
		}
		sort.Slice(names, func(i, j int) bool { return syms[names[i]] < syms[names[j]] })
		owner := func(pc uint16) string {
			cur := "?"
			for _, n := range names {
				if syms[n] <= pc {
					cur = n
				} else {
					break
				}
			}
			return cur
		}
		funcT := map[string]int{}
		for pc, v := range pcHist {
			funcT[owner(pc)] += v
		}
		var fa []kv2
		for k, v := range funcT { fa = append(fa, kv2{k, v}) }
		sort.Slice(fa, func(i, j int) bool { return fa[i].v > fa[j].v })
		fmt.Printf("FUNC PC-HIST (steps=%d):\n", steps)
		for i, e := range fa {
			if i >= 18 { break }
			fmt.Printf("  %-14s %8d\n", e.k, e.v)
		}
		_ = all
		fmt.Printf("PC HIST top30 (of %d distinct, steps=%d):\n", len(pcHist), steps)
		for i, e := range all {
			if i >= 30 { break }
			fmt.Printf("  $%04X: %d\n", e.k, e.v)
		}
	}
	fmt.Printf("=== paint avg=%d T, iteration avg=%d T, overruns=%d/%d\n",
		paintT/maxu64(iters, 1), totalT/maxu64(iters, 1), overrunCnt, iters)
	if iters == 0 {
		t.Error("gate never armed — zero loop iterations measured (guards nothing)")
	}
	if overrunCnt > iters/4 {
		t.Errorf("paint overruns a vsync on %d/%d iterations — bank flip mid-paint = tearing on real HW", overrunCnt, iters)
	}
	if isrCnt > 0 {
		fmt.Printf("=== ISR period avg=%d T (frame budget)\n", isrPeriodSum/isrCnt)
	}
}

func maxu64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
