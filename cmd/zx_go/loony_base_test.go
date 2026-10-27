package main

// loony_base_test.go — LOONY=1: after N full passes census rails/sprite
// presence through all three windows + raw banks; save PNG. scrbase truth.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyBase(t *testing.T) {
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
	scbb := syms["scrbase"]
	bbks := syms["bbk"]
	// paging event log: value + windows-census right after each 7FFD write
	ev := []string{}
	emu.mem.SetPagingTracer(func(tag string, val byte, changed, sa, sb bool) {
		if tag != "7FFD" {
			return
		}
		r4 := 0
		rC := 0
		r8 := 0
		for c := 0; c < 32; c++ {
			if emu.mem.Read(0x4000+0x1480+uint16(c)) == 0xFF {
				r4++
			}
			if emu.mem.Read(0xC000+0x1480+uint16(c)) == 0xFF {
				rC++
			}
			if emu.mem.Read(0x8000+0x1480+uint16(c)) == 0xFF {
				r8++
			}
		}
		ev = append(ev, fmt.Sprintf("pg=%02X rails: $4000=%d/32 $C000=%d/32 $8000=%d/32", val, r4, rC, r8))
	})
	// run 3 full passes after first loop hit
	for i := 0; i < 4000000; i++ {
		if emu.cpu.PC == loopPC {
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	for pass := 0; pass < 3; pass++ {
		for i := 0; i < 4000000; i++ {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == loopPC {
				break
			}
		}
		txv := emu.mem.Read(syms["tx"])
		tv := emu.mem.Read(syms["t"])
		// display census via $4000 after flip
		r4 := 0
		for c := 0; c < 32; c++ {
			if emu.mem.Read(0x4000+0x1480+uint16(c)) == 0xFF {
				r4++
			}
		}
		fmt.Printf("pass%d t=%d tx=%d bbk=%02X scrbase=%02X rails@y164-via-$4000=%d/32\n",
			pass, tv, txv, emu.mem.Read(bbks), emu.mem.Read(scbb), r4)
	}
	for i, e := range ev {
		if i < 40 {
			fmt.Println("EV", e)
		}
	}
	name := "/tmp/loony_base.png"
	if err := savePNGAtomic(name, emu.lastFrame()); err != nil {
		t.Log(err)
	}
	fmt.Println("PNG", name)
}
