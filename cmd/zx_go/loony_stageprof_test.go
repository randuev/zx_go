package main

// loony_stageprof_test.go — LOONYSTAGEPROF=1: per-stage T cost of the
// paint pass (Seva 2026-11-01: loop paint measured 100-196k T/frame vs the
// ~50k single-frame budget -> animation crawls at 20fps while gates pass).
// Boots the demo (same tap, same rig path as TestLoonyPlus2), parks at the
// loop halt, then CALLs each paint stage directly with step-counted T and
// reports who eats the frame.

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyStageProf(t *testing.T) {
	if os.Getenv("LOONYSTAGEPROF") == "" {
		t.Skip("set LOONYSTAGEPROF=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
	}
	tapRaw, err := os.ReadFile(tap)
	if err != nil {
		t.Fatal(err)
	}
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
		if b.hdr && b.typ == 3 && trimName(b.name) == "LOONY" && i+1 < len(blocks) {
			coreData, coreAddr = blocks[i+1].data, b.start
		}
	}
	if coreData == nil {
		t.Fatal("LOONY CODE block missing")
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
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range coreData {
		emu.mem.Write(coreAddr+uint16(i), v)
	}
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.cpu.SP = 0xFF56
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	// run to first loop park (halt in loop, IM2)
	haltPC := uint16(0xFFFF)
	for o := 0; o < 0x24; o++ {
		if emu.mem.Read(syms["loop"]+uint16(o)) == 0x76 {
			haltPC = syms["loop"] + uint16(o) + 1
			break
		}
	}
	if haltPC == 0xFFFF {
		t.Fatal("no halt in loop prologue")
	}
	for fr := 0; fr < 400; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC == haltPC && emu.cpu.Halted && emu.cpu.IM == 2 {
			break
		}
	}
	emu.cpu.Halted = false
	// direct CALL stage-by-stage. push sentinel ret, set PC=syms[name],
	// step until PC==sentinel.
	callCost := func(name string) uint64 {
		sent2 := uint16(0x7C00)
		emu.mem.Write(sent2, 0x76)
		emu.cpu.SP -= 2
		emu.mem.Write(emu.cpu.SP, byte(sent2))
		emu.mem.Write(emu.cpu.SP+1, byte(sent2>>8))
		emu.cpu.Halted = false
					emu.cpu.PC = syms[name]
		var n uint64
		for n = 0; n < 4000000; n++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == sent2 {
				break
			}
		}
		emu.cpu.SP += 2
		return n
	}
	// per-stage measured twice for cache/paging stability
	one := os.Getenv("LOONYSTAGE")
	names := []string{"title_dyn", "scroll_sky", "scroll_sleep", "underband", "smoke"}
	if one != "" {
		names = []string{one}
	}
	for _, nm := range names {
		if syms[nm] == 0 {
			fmt.Printf("STAGE %-14s MISSING\n", nm)
			continue
		}
		a := callCost(nm)
		b := callCost(nm)
		fmt.Printf("STAGE %-14s steps=%7d | repaint steps=%7d\n", nm, a, b)
	}
	// PHASE profile: force t=0..3 and run the WHOLE paintbuf path, attributing
	// steps per stage by PC range between stage entry points. This is the
	// t≡3 spike hunt: budget rig saw it03≈196k vs it02≈103k.
	fullCost := func() uint64 {
		sent2 := uint16(0x7C00)
		emu.mem.Write(sent2, 0x76)
		emu.cpu.SP -= 2
		emu.mem.Write(emu.cpu.SP, byte(sent2))
		emu.mem.Write(emu.cpu.SP+1, byte(sent2>>8))
		emu.cpu.Halted = false
			emu.cpu.PC = syms["paint"]
		var n uint64
		for n = 0; n < 4000000; n++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == sent2 {
				break
			}
		}
		if n >= 3999999 {
			fmt.Printf("HANG: PC=$%04X SP=$%04X HL=$%04X\n", emu.cpu.PC, emu.cpu.SP, emu.cpu.HL())
			hist := map[uint16]int{}
			for k := 0; k < 200000; k++ {
				hist[emu.cpu.PC]++
				emu.cpu.StepInstructionWithIRQ()
				if emu.cpu.PC == sent2 {
					break
				}
			}
			var all []struct {
				k uint16
				v int
			}
			for k, v := range hist {
				all = append(all, struct {
					k uint16
					v int
				}{k, v})
			}
			for i := 0; i < len(all); i++ {
				for j := i + 1; j < len(all); j++ {
					if all[j].v > all[i].v {
						all[i], all[j] = all[j], all[i]
					}
				}
			}
			for k := 0; k < len(all) && k < 8; k++ {
				fmt.Printf("  hangPC $%04X x%d\n", all[k].k, all[k].v)
			}
			return n
		}
		emu.cpu.SP += 2
		return n
	}
	// per-call cost of one stage via sentinel, at current globals
	callOne := func(name string) uint64 {
		sent2 := uint16(0x7C00)
		emu.mem.Write(sent2, 0x76)
		emu.cpu.SP -= 2
		emu.mem.Write(emu.cpu.SP, byte(sent2))
		emu.mem.Write(emu.cpu.SP+1, byte(sent2>>8))
		emu.cpu.Halted = false
					emu.cpu.PC = syms[name]
		var n uint64
		for n = 0; n < 4000000; n++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == sent2 {
				break
			}
		}
		emu.cpu.SP += 2
		return n
	}
	if one == "" {
		names := []string{"title_dyn", "scroll_sky", "scroll_sleep", "underband", "smoke"}
		for ph := 0; ph < 4; ph++ {
			emu.mem.Write(syms["t"], byte(ph))
			var tot uint64
			var parts []string
			for _, nm := range names {
				c := callOne(nm)
				tot += c
				parts = append(parts, fmt.Sprintf("%s=%d", nm, c))
			}
			full := fullCost()
			fmt.Printf("PHASE t≡%d: full=%6d | %s\n", ph, full, strings.Join(parts, " "))
		}
	}
}
