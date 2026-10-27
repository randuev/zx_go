package main

// loony_dump_test.go — LOONY=1: dump displayed bank full bitmap at
// stable loop points for python diff against designed geometry.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyDump(t *testing.T) {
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
	for i := 0; i < 2000000 && emu.cpu.PC != loopPC; i++ {
		emu.cpu.StepInstructionWithIRQ()
	}
	for it := 0; it < 6; it++ {
		first := true
		for i := 0; i < 2000000; i++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == loopPC {
				if first {
					first = false
					continue
				}
				break
			}
		}
		f, tv, txv, bb := emu.mem.Read(0x4000)>>0, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["bbuf"])
		_ = f
		fmt.Printf("DUMP t=%d tx=%d bbuf=%d\n", tv, txv, bb)
		for y := 84; y < 192; y++ {
			s := ""
			for c := 0; c < 32; c++ {
				a := uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c)
				b := emu.mem.Read(a)
				if b != 0 {
					s += fmt.Sprintf("%02X", b)
				} else {
					s += ".."
				}
			}
			if len(s) > 0 {
				fmt.Printf("y%03d %s\n", y, s)
			}
		}
	}
}
