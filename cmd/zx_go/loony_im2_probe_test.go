package main

// loony_im2_probe_test.go — LOONY=1: where does the FIRST IM2 interrupt
// actually vector? Hardware: PC = I:[$I:FF] (ULA drives $FF on INTA).
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyIM2Probe(t *testing.T) {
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
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1

	imPC := syms["im2set"]
	_ = imPC
	// step until IM==2, then watch where the next few interrupts land
	for i := 0; i < 2000000; i++ {
		if emu.cpu.IM == 2 {
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	fmt.Printf("IM=2 reached: I=$%02X PC=$%04X [$BEFF]=%02X [$86FF]=%02X\n",
		emu.cpu.I, emu.cpu.PC, emu.mem.Read(0xBEFF), emu.mem.Read(0x86FF))
	// now run 3 frames; record every PC that could be an ISR entry
	hits := map[uint16]int{}
	for f := 0; f < 3; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		hits[emu.cpu.PC]++
	}
	fmt.Printf("frame-end PCs: %v\n", hits)
	fmt.Printf("final: I=$%02X IM=%d PC=$%04X t=%d\n",
		emu.cpu.I, emu.cpu.IM, emu.cpu.PC, emu.mem.Read(syms["t"]))
}
