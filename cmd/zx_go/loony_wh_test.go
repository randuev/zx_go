package main

// loony_wh_test.go — LOONY=1: ram-write-hook: what does paint actually
// write, into which bank, at which window addr? One full pass.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyWH(t *testing.T) {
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
	stampPC := syms["stamp"]
	spMin := uint16(0xFFFF)
	// trace stamp entries once armed: report any stamp whose curY+height
	// reaches the below-rail debris zone y>=172.
	stampsSeen := 0
	stampsBad := 0
	type flowEntry struct {
		pc uint16
		de uint16
		c  byte
	}
	flow := []flowEntry{}
	trample := 0
	trampleSeen := emu.mem.Read(0x8461) != 0x3A
	if trampleSeen {
		fmt.Printf("PRE-TRAMPLED at start: byte@8461=%02X\n", emu.mem.Read(0x8461))
	}
	// start hooking at the SECOND loop head: classify writes by scrbase
	// ($00=through $4000 display window, $C0=through $C000 scratch window).
	// NOTE: ramWriteHook addr is the BANK-relative OFFSET (0x0000-0x3FFF).
	hits := 0
	armed := false
	var wS0, wSC, cnt4, ffRails int
	wits := 0
	wits2 := 0
	sb := syms["scrbase"]
	txg := syms["tx"]
	cxg := syms["curX"]
	emu.mem.SetRAMWriteHook(func(bank int, off uint16, val byte) {
		if !armed {
			return
		}
		cnt4++
		// TRAMPLE CATCH: writes of 0x85 bytes anywhere in code window
		if val == 0x85 && off >= 0x0400 && off < 0x0600 && trample < 12 {
			trample++
			fmt.Printf("TRAMPLE bank=%d off=$%04X val=%02X PC=$%04X SP=$%04X HL=$%04X scrbase=%02X tx=%d\n",
				bank, off, val, emu.cpu.PC, emu.cpu.SP, emu.cpu.HL(), emu.mem.Read(sb), emu.mem.Read(txg))
		}
		if emu.mem.Read(sb) == 0 {
			wS0++
		} else {
			wSC++
			if off >= 0x1480 && off < 0x14A0 && val == 0xFF {
				ffRails++
			}
		}
		if val == 0xFF && off >= 0x1480 && off < 0x14A0 && wits < 3 {
			fmt.Printf("FFW bank=%d off=$%04X PC=$%04X scrbase=%02X tx=%d curX=%d\n",
				bank, off, emu.cpu.PC, emu.mem.Read(sb), emu.mem.Read(txg), emu.mem.Read(cxg))
			wits++
		}
		// v5 DEBRIS: writes into DISPLAY banks (5/7) — capture bank+SP.
		if pc := emu.cpu.PC; (bank == 5 || bank == 7) && (off>>11)&3 == 2 && (off>>5)&7 >= 6 && wits2 < 24 {
			fmt.Printf("DEB bank=%d off=$%04X val=%02X PC=$%04X SP=$%04X tx=%d curX=%d curY=%d sb=%02X\n",
				bank, off, val, pc, emu.cpu.SP, emu.mem.Read(txg), emu.mem.Read(cxg), emu.mem.Read(syms["curY"]), emu.mem.Read(sb))
			wits2++
		}
	})
	for i := 0; i < 8000000; i++ {
		pc := emu.cpu.PC
		if emu.cpu.SP < spMin {
			spMin = emu.cpu.SP
		}
		if b461 := emu.mem.Read(0x8461); b461 != 0x3A && !trampleSeen {
			trampleSeen = true
			fmt.Printf("TRAMPLE! byte@8461=%02X PC=$%04X SP=$%04X HL=$%04X scrbase=%02X tx=%d t=%d\n",
				b461, pc, emu.cpu.SP, emu.cpu.HL(), emu.mem.Read(sb), emu.mem.Read(txg), emu.mem.Read(syms["t"]))
		}
		if pc == loopPC {
			hits++
			if hits == 2 {
				armed = true
			}
			if hits == 3 {
				break
			}
		}
		if armed && pc == stampPC {
			stampsSeen++
			cy := emu.mem.Read(syms["curY"])
			cx := emu.mem.Read(syms["curX"])
			h := emu.cpu.C
			if stampsSeen < 12 {
				sp0 := uint16(emu.mem.Read(emu.cpu.SP)) | uint16(emu.mem.Read(emu.cpu.SP+1))<<8
				fmt.Printf("STAMP #%02d DE=$%04X curX=%3d curY=%3d w=%2d h=%2d ret=$%04X\n",
					stampsSeen, emu.cpu.DE(), cx, cy, emu.cpu.A, h, sp0)
			}
			if int(cy)+int(h) >= 172 {
				stampsBad++
			}
		}
		// PC-flow RAW: log every insn between pilot-call and dog-face-stamp
		if armed && pc >= 0x83EF && pc <= 0x8516 {
			if pc == 0x8461 {
				bs := ""
				for j := 0; j < 12; j++ {
					bs += fmt.Sprintf("%02X ", emu.mem.Read(uint16(0x8461+j)))
				}
				fmt.Printf("CODE@car_at: %s\n", bs)
			}
			if len(flow) == 0 || flow[len(flow)-1].pc != pc || pc < 0x8400 {
				flow = append(flow, flowEntry{pc, emu.cpu.DE(), emu.cpu.C})
				if len(flow) < 160 {
					fmt.Printf("PC $%04X DE=$%04X B=%02X C=%02X A=%02X\n", pc, emu.cpu.DE(), emu.cpu.B, emu.cpu.C, emu.cpu.A)
				}
			}
		}
		if armed {
			switch pc {
			case syms["face_stamp"], syms["whl8_call"], syms["whl6_call"]:
				if stampsSeen < 12 {
					fmt.Printf("  WRAP@%04X DE=$%04X A=%02X C=%02X curX=%d curY=%d\n",
						pc, emu.cpu.DE(), emu.cpu.A, emu.cpu.C, emu.mem.Read(syms["curX"]), emu.mem.Read(syms["curY"]))
				}
			}
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	emu.mem.SetRAMWriteHook(nil)
	fmt.Printf("ONE PASS: writes=%d via-$4000(scrbase0)=%d via-C000=%d railsFF=%d stamps=%d bad=%d\n",
		cnt4, wS0, wSC, ffRails, stampsSeen, stampsBad)
	for _, e := range [][2]int{{0, 0}} {
		_, _ = e[0], e[1]
	}
}
