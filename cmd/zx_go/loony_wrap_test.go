package main

// loony_wrap_test.go — LOONY=1: step-by-step trace of the last 160
// instructions before sht goes 00->FF (the immortal-stamp signature).
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyWrap(t *testing.T) {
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
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	sht := syms["sht"]
	stampA := syms["stamp"]
	var last byte = 0xff
	steps := 0
	for i := 0; i < 1500000; i++ {
		steps = i + 1
		if pc := emu.cpu.PC; pc == stampA && (emu.cpu.C == 0 || emu.cpu.A == 0) {
			t.Errorf("STAMP-IN step=%d with wb=%02X h=%02X — immortal paint (ret=$%04X)",
				i, emu.cpu.A, emu.cpu.C,
				uint16(emu.mem.Read(emu.cpu.SP))|uint16(emu.mem.Read(emu.cpu.SP+1))<<8)
			return
		}
		emu.cpu.StepInstructionWithIRQ()
		v := emu.mem.Read(sht)
		if v == 0xFF && last == 0x00 {
			t.Errorf("sht wrapped past zero at step=%d PC=$%04X — stamp height was 0", i, emu.cpu.PC)
			return
		}
		last = v
	}
	fmt.Printf("LOONY-GUARD ok: %d steps, stamp never entered with h=0; t=%d tx=%d\n",
		steps, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]))
}
