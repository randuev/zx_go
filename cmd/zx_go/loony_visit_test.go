package main

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyVisit(t *testing.T) {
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
	reach := -1
	for i := 0; i < 4000000; i++ {
		if emu.cpu.PC == loopPC {
			reach = i
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	labels := []string{"paint", "title", "statics", "stamp", "sky_stamp", "whl4_call", "car_at", "car_at2", "flipnow", "quit"}
	cnt := map[string]int{}
	prevPC := emu.cpu.PC
	stuckPC := uint16(0xFFFF)
	sameRun := 0
	passes := 0
	traceStart := 0
	spFirst := 0
	prevSamplePC := uint16(0)
	flow := []uint16{}
	for i := 0; i < 2000000; i++ {
		emu.cpu.StepInstructionWithIRQ()
		pc := emu.cpu.PC
		for _, l := range labels {
			if pc == syms[l] {
				cnt[l]++
			}
		}
		if pc == loopPC {
			passes++
			if passes == 3 {
				break
			}
		}
		if emu.cpu.SP < 0x9400 && spFirst == 0 {
			spFirst = 1
			fmt.Printf("SP-WENT-BAD SP=$%04X PC=$%04X prevPC=$%04X A=%02X HL=$%04X DE=$%04X BC=%04X\n", emu.cpu.SP, pc, prevSamplePC, emu.cpu.A, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC())
			fmt.Printf("CODE@:")
			for j := 0; j < 8; j++ {
				fmt.Printf(" %02X", emu.mem.Read(uint16(int(prevSamplePC)+j)))
			}
			fmt.Println()
		}
		prevSamplePC = pc
		if cnt["paint"] == 1 && i > traceStart {
			if len(flow) == 0 || flow[len(flow)-1] != pc {
				flow = append(flow, pc)
			}
		}
		if cnt["paint"] == 1 && traceStart == 0 {
			traceStart = i
		}
		if pc == stuckPC {
			sameRun++
		} else {
			sameRun = 1
			stuckPC = pc
		}
		if sameRun == 1 { // record longest straight-run for spin detection
		}
		_ = prevPC
	}
	fmt.Printf("reach=%d passes=%d t=%d tx=%d\n", reach, passes, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]))
	fmt.Printf("FLOW len=%d\n", len(flow))
	limit := len(flow)
	if limit > 90 {
		limit = 90
	}
	for _, pc := range flow[:limit] {
		fmt.Printf("%04X ", pc)
	}
	fmt.Println()
	// find first ROM entry + context
	for k := 0; k < len(flow); k++ {
		if flow[k] < 0x8000 {
			lo := k - 14
			if lo < 0 {
				lo = 0
			}
			for _, pc := range flow[lo:k+6] {
				fmt.Printf("CTX %04X ", pc)
			}
			fmt.Println()
			fmt.Printf("CRASH SP=$%04X A=%02X B=%02X HL=$%04X DE=$%04X IX=$%04X IY=$%04X IM=%d\n", emu.cpu.SP, emu.cpu.A, emu.cpu.B, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.IX, emu.cpu.IY, emu.cpu.IM)
			fmt.Printf("STK:")
			for j := 0; j < 16; j++ {
				fmt.Printf(" %02X", emu.mem.Read(uint16(int(emu.cpu.SP)+j)))
			}
			fmt.Println()
			fmt.Printf("CODE@lastROMbefore:")
			lp := flow[k-1]
			for j := 0; j < 8; j++ {
				fmt.Printf(" %02X", emu.mem.Read(uint16(int(lp)+j-2)))
			}
			fmt.Println()
			break
		}
	}
	for _, l := range labels {
		fmt.Printf("  %-10s $%04X hits=%d\n", l, syms[l], cnt[l])
	}
}
