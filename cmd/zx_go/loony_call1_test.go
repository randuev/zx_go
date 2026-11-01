package main

// loony_call1_test.go — LOONYSINGLE=1 throwaway: land the demo, park at a
// loop halt, then CALL exactly one stage (LOONYSNAME=<label>) with Halted
// cleared (law: cpu.Halted persists) and a sentinel return. Isolates whether
// v14.12 table-calc_row melts a specific stage — no cross-stage state
// poisoning like the multi-stage rig suffered.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonySingleCall(t *testing.T) {
	if os.Getenv("LOONYSINGLE") == "" {
		t.Skip("set LOONYSINGLE=1")
	}
	name := os.Getenv("LOONYSNAME")
	if name == "" {
		t.Fatal("LOONYSNAME required")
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
	haltPC := uint16(0xFFFF)
	for o := 0; o < 0x24; o++ {
		if emu.mem.Read(syms["loop"]+uint16(o)) == 0x76 {
			haltPC = syms["loop"] + uint16(o) + 1
			break
		}
	}
	for fr := 0; fr < 400; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC == haltPC && emu.cpu.Halted && emu.cpu.IM == 2 {
			break
		}
	}
	t.Logf("parked: pc=$%04X halted=%v t=%d tx=%d", emu.cpu.PC, emu.cpu.Halted, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]))
	// single call
	sent2 := uint16(0x7C00)
	emu.mem.Write(sent2, 0x76)
	emu.cpu.SP -= 2
	emu.mem.Write(emu.cpu.SP, byte(sent2))
	emu.mem.Write(emu.cpu.SP+1, byte(sent2>>8))
	emu.cpu.Halted = false
	emu.cpu.PC = syms[name]
	var n uint64
	for n = 0; n < 600000; n++ {
		emu.cpu.StepInstructionWithIRQ()
		if emu.cpu.PC == sent2 {
			break
		}
	}
	t.Logf("STAGE %s steps=%d pc=$%04X t=%d", name, n, emu.cpu.PC, emu.mem.Read(syms["t"]))
	if n >= 599999 {
		t.Errorf("HANG in %s: pc=$%04X", name, emu.cpu.PC)
		hist := map[uint16]int{}
		for k := 0; k < 100000; k++ {
			hist[emu.cpu.PC]++
			emu.cpu.StepInstructionWithIRQ()
		}
		// dump top PCs
		type kv struct {
			k uint16
			v int
		}
		var all []kv
		for k, v := range hist {
			all = append(all, kv{k, v})
		}
		for i := 0; i < len(all); i++ {
			for j := i + 1; j < len(all); j++ {
				if all[j].v > all[i].v {
					all[i], all[j] = all[j], all[i]
				}
			}
		}
		for k := 0; k < len(all) && k < 10; k++ {
			t.Logf("  pc $%04X x%d", all[k].k, all[k].v)
		}
	}
}
