package main

// loony_crashwatch_test.go — LOONYSINGLE=1 THROWAWAY: boot like TestLoonyPlus2,
// step-run every instruction recording a ring of (PC,SP,HL,DE,A) while PC is in
// CODE; when PC escapes $8000-$8BFF (crash) or the trace window ends, dump the
// ring — the first divergent window localises the v14.12 fault.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyCrashWatch(t *testing.T) {
	if os.Getenv("LOONYSINGLE") == "" {
		t.Skip("set LOONYSINGLE=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
	}
	tapRaw, _ := os.ReadFile(tap)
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
	type rec struct {
		pc, sp, hl, de, ix uint16
		a                  byte
	}
	const RING = 40000
	ring := make([]rec, 0, RING)
	inCode := false
	escaped := false
	var steps uint64
	hist := map[uint16]int{}
	for steps < 6000000 && !escaped {
		pc := emu.cpu.PC
		if pc >= 0x8000 && pc < 0x8C00 {
			inCode = true
			hist[pc]++
			ring = append(ring, rec{pc, emu.cpu.SP, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.IX, emu.cpu.A})
			if len(ring) > RING {
				ring = ring[1:]
			}
		} else if inCode && (pc < 0x4000 || pc > 0xC000) {
			// crash into ROM / runaway RAM below — capture window
			if pc != sent {
				escaped = true
			}
		}
		if pc >= 0x4000 && pc < 0xC000 && pc < coreAddr {
			// inside display RAM or scratch as code — also a fault
			if emu.cpu.PC > 0x4000 && emu.cpu.PC < 0x8000 {
				escaped = true
			}
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
	names := []string{}
	for n := range syms {
		if syms[n] >= 0x8000 && syms[n] < 0x8C00 {
			names = append(names, n)
		}
	}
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
	if escaped {
		t.Errorf("PC escaped CODE at $%04X after %d steps", emu.cpu.PC, steps)
		lo := len(ring) - 240
		if lo < 0 {
			lo = 0
		}
		for _, r := range ring[lo:] {
			fmt.Printf("PC=$%04X(%s) SP=$%04X HL=$%04X DE=$%04X IX=$%04X A=$%02X\n",
				r.pc, owner(r.pc), r.sp, r.hl, r.de, r.ix, r.a)
		}
	} else {
		fmt.Printf("no escape in %d steps; pc=$%04X\n", steps, emu.cpu.PC)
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
		for k := 0; k < len(all) && k < 12; k++ {
			fmt.Printf("  $%04X %-14s %d\n", all[k].k, owner(all[k].k), all[k].v)
		}
	}
}
