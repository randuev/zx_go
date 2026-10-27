package main

// loony_calc_test.go — LOONY=1: call calc_row with scrbase $00/$C0, print HL;
// stamp marker through each window; check BERLIN bytes survival through frames.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyCalc(t *testing.T) {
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
	cr := syms["calc_row"]
	sb := syms["scrbase"]
	// direct call helper: set A, PC, ret sentinel
	callCalc := func(a byte, scrb byte) uint16 {
		emu.mem.Write(sb, scrb)
		emu.cpu.SP = 0xFF50
		emu.mem.Write(0xFF4F, 0x00)
		emu.mem.Write(0xFF50, 0x7D)
		emu.cpu.SP = 0xFF4F
		emu.cpu.A = a
		emu.cpu.PC = cr
		emu.cpu.Halted = false
		for i := 0; i < 200; i++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == 0x7D00 {
				break
			}
		}
		return emu.cpu.HL()
	}
	for _, y := range []byte{8, 112, 148, 164, 172, 180} {
		h0 := callCalc(y, 0x00)
		hC := callCalc(y, 0xC0)
		fmt.Printf("y=%3d scrbase00 HL=$%04X  scrbaseC0 HL=$%04X\n", y, h0, hC)
	}
	// stamp scenario after boot+init: what's the display bank content y172?
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	// is BERLIN in displayed memory y172..185?
	ber := 0
	for y := 172; y <= 185; y++ {
		for c := 0; c < 32; c++ {
			a := uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c)
			if emu.mem.Read(a) != 0 {
				ber++
			}
		}
	}
	fmt.Printf("display y172..185 lit=%d (BERLIN expected >0)\n", ber)
}
