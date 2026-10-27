package main

// LOONY=1: catch the caller that hands shift_row a DESTINATION INSIDE THE CODE
// BANK. Breakpoint at shift_row entry; print HL/A/B/IX/SP + return address read
// from the stack — that's the calling site, exact. Runs until 14 entries or a
// non-screen dest appears. Then dumps the corrupt window around $80FA.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyShiftRow(t *testing.T) {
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
	snap := make([]byte, len(coreData))
	copy(snap, coreData)
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	shiftRow := syms["shiftRow"]
	if shiftRow == 0 {
		shiftRow = syms["shift_row"]
	}
	loop := syms["loop"]
	hits := 0
	badDest := 0
	corruptAt := 0
	// stuck-loop capture: once t stops advancing, sample regs per 50 steps
	stuckSince := -1
	lastT := byte(0)
	caps := 0
	for fr := 0; fr < 60 && corruptAt == 0; fr++ {
		// walk to the next shift_row entry: step until PC==shiftRow
		for i := 0; i < 500000; i++ {
			if stuckSince >= 0 {
				if i%50 == 0 {
					fmt.Printf("STUCK fr=%d i=%d pc=$%04X A=$%02X B=%d C=%d D=%d E=%d HL=$%04X DE=$%04X IX=$%04X SP=$%04X sht=%d swb=%d curX=%d curY=%d tx=%d\n",
						fr, i, emu.cpu.PC, emu.cpu.A, emu.cpu.B, emu.cpu.C, emu.cpu.D, emu.cpu.E,
						emu.cpu.HL(), emu.cpu.DE(), emu.cpu.IX, emu.cpu.SP,
						emu.mem.Read(syms["sht"]), emu.mem.Read(syms["swb"]),
						emu.mem.Read(syms["curX"]), emu.mem.Read(syms["curY"]), emu.mem.Read(syms["tx"]))
					caps++
					if caps >= 40 {
						corruptAt = 1
						break
					}
				}
			}
			if emu.cpu.PC == shiftRow {
				hl := emu.cpu.HL()
				hh := byte(hl >> 8)
				ret := uint16(emu.mem.Read(emu.cpu.SP)) | uint16(emu.mem.Read(emu.cpu.SP+1))<<8
				sb := emu.mem.Read(syms["scrbase"])
				ok := (hh >= 0xC0 && hh <= 0xFF) || (hh >= 0x40 && hh <= 0x7F)
				fmt.Printf("SHIFTROW fr=%d t=%d HL=$%04X scrbase=$%02X A=$%02X B=%d IX=$%04X SP=$%04X ret=$%04X ok=%v\n",
					fr, emu.mem.Read(syms["t"]), hl, sb, emu.cpu.A, emu.cpu.B, emu.cpu.IX, emu.cpu.SP, ret, ok)
				hits++
				if !ok {
					badDest++
					break
				}
				if hits >= 300 {
					corruptAt = 2 // enough shift_row evidence, stop stepping
					break
				}
			}
			emu.cpu.StepInstructionWithIRQ()
			// cheap integrity probe
			if i%10000 == 9999 {
				for k := 0; k < len(snap) && k < 0x0800; k++ {
					if v := emu.mem.Read(coreAddr + uint16(k)); v != snap[k] {
						corruptAt = 1
						fmt.Printf("CORRUPT! fr=%d i=%d off=$%04X snap=$%02X now=$%02X pc=$%04X t=%d\n",
							fr, i, coreAddr+uint16(k), snap[k], v, emu.cpu.PC, emu.mem.Read(syms["t"]))
						// dump corrupted window
						off := int(coreAddr) + k
						lo := off - 8
						if lo < int(coreAddr) {
							lo = int(coreAddr)
						}
						hi := off + 8
						fmt.Printf("WINDOW:")
						for a := lo; a <= hi; a++ {
							fmt.Printf(" %02X", emu.mem.Read(uint16(a)))
						}
						fmt.Printf("\nSNAP  :")
						for a := lo; a <= hi; a++ {
							fmt.Printf(" %02X", snap[a-int(coreAddr)])
						}
						fmt.Printf("\n")
						break
					}
				}
				if corruptAt != 0 {
					break
				}
			}
			if emu.cpu.PC == sent && emu.cpu.Halted {
				runOneFrameHeadless(emu, roms.ModelPlus2)
				break
			}
		}
		if cur := emu.mem.Read(syms["t"]); cur == lastT && corruptAt == 0 {
			if stuckSince < 0 {
				stuckSince = fr
				fmt.Printf("LOOP-STALL fr=%d t=%d pc=$%04X\n", fr, cur, emu.cpu.PC)
			}
		} else {
			stuckSince = -1
			lastT = cur
		}
		if corruptAt == 2 {
			break
		}
	}
	_ = loop
	fmt.Printf("shiftrow: hits=%d badDest=%d corrupt=%d PC=$%04X\n", hits, badDest, corruptAt, emu.cpu.PC)
}
