package main

// loony_stampwatch_test.go — STAMP/SHIFT-ROW ENTRY WATCH: every call to stamp
// and shift_row prints dest HL + caller (return addr popped from stack top at
// entry) + src DE + width/height. Flags any entry whose HL is in the code
// window ($80-$BF). Runs tape-load + 40 loop frames. LOONY=1.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyStampWatch(t *testing.T) {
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
	// locate the real jal/stamp fall-through: stamp entry=E, shift_row entry
	// caller is stamp too (sm_er? smoke?) — watch PC==stamp|shift_row via hook:
	// write hook fires for every LD (HL),* — dedup: when PC INSIDE stamp's
	// st_row first-store (LD (HL),0=36 00 / LD (HL),A=77) & HL code-window →
	// log once per iteration.
	fr := 0
	loopPC, stampE := syms["loop"], syms["stamp"]
	looped := 0
	emu.cpu.BreakpointCheck = func(pc uint16) bool {
		if pc == loopPC {
			looped++
		}
		if pc == stampE {
			if hh := byte(emu.cpu.HL() >> 8); hh >= 0x80 && hh < 0xC0 {
				s0 := emu.cpu.SP
				fmt.Printf("KILLPC f=%d loops=%d HL=$%04X pc=$%04X caller=$%04X de=$%04X ix=$%04X t=%d\n",
					fr, looped, emu.cpu.HL(), pc, uint16(emu.mem.Read(s0))|uint16(emu.mem.Read(s0+1))<<8, emu.cpu.DE(), emu.cpu.IX, emu.mem.Read(syms["t"]))
			}
		}
		return false
	}
	seenIter := map[uint32]bool{}
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		pc := emu.cpu.PC
		hh := byte(addr >> 8)
		if hh == 0x80 || hh == 0x81 || hh == 0x82 || hh == 0x83 {
			key := uint32(pc)<<16 | uint32(addr)
			if !seenIter[key] {
				seenIter[key] = true
				s0 := emu.cpu.SP
				caller := uint16(emu.mem.Read(s0)) | uint16(emu.mem.Read(s0+1))<<8
				fmt.Printf("KILLPC f=%d loops=%d bank=%d off=$%04X val=$%02X pc=$%04X caller=$%04X de=$%04X hl=$%04X ix=$%04X t=%d tx=%d curY=%d curX=%d swb=%d sht=%d\n",
					fr, looped, bank, addr, val, pc, caller, emu.cpu.DE(), emu.cpu.HL(), emu.cpu.IX,
					emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]),
					emu.mem.Read(syms["curY"]), emu.mem.Read(syms["curX"]),
					emu.mem.Read(syms["swb"]), emu.mem.Read(syms["sht"]))
			}
		}
	})
	defer emu.mem.SetRAMWriteHook(nil)
	for fr < 400 && looped < 40 {
		before := emu.mem.Read(syms["t"])
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(syms["t"]) != before {
			looped++
		}
		// decode loop passes by watching PC cross halt
		if emu.cpu.Halted && emu.cpu.PC == syms["fb_jump"] {
			fr++
		} else {
			fr++
		}
		if false {
			looped = 1
		}
	}
	fmt.Printf("stampwatch done f=%d loops=%d pc=$%04X\n", fr, looped, emu.cpu.PC)
}
