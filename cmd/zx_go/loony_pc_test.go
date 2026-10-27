package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyPC(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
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
	emu.cpu.HaltWakeOnInt = true // v14 law: INT must wake halt in headless rigs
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
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
 	loopPC := syms["loop"]
	reachI := -1
	for i := 0; i < 4000000; i++ {
		if emu.cpu.PC == loopPC {
			reachI = i
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	fmt.Printf("reached loop at step %d PC=$%04X\n", reachI, emu.cpu.PC)
	// now run 60k instrs, histogram PC
	hist := map[uint16]int{}
	minPC, maxPC := uint16(0xFFFF), uint16(0)
	stuck := uint16(0)
	lastPC := emu.cpu.PC
	sameCnt := 0
	for i := 0; i < 60000; i++ {
		emu.cpu.StepInstructionWithIRQ()
		pc := emu.cpu.PC
		hist[pc>>8&0xF0]++
		if pc < minPC {
			minPC = pc
		}
		if pc > maxPC {
			maxPC = pc
		}
		if pc == lastPC {
			sameCnt++
			if sameCnt > 50 {
				stuck = pc
				break
			}
		} else {
			sameCnt = 1
		}
		lastPC = pc
	}
	fmt.Printf("PC range $%04X..$%04X stuck=$%04X\n", minPC, maxPC, stuck)
	for k, v := range hist {
		fmt.Printf("page %02X: %d\n", k, v)
	}
	// dump bytes at stuck addr
	if stuck != 0 {
		fmt.Printf("CODE@stuck:")
		for j := 0; j < 16; j++ {
			fmt.Printf(" %02X", emu.mem.Read(uint16(int(stuck)+j-3)))
		}
		fmt.Printf(" (SP=%04X A=%02X HL=%04X DE=%04X BC=%04X)\n", emu.cpu.SP, emu.cpu.A, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC())
	}
	fmt.Printf("t=%d tx=%d skyX=%d\n", emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["skyX"]))
}
