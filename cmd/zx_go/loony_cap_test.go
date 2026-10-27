package main

// loony_cap_test.go — LOONYCAP=1: watch the ONE-SHOT p_pass capture in init.
// Log every byte captured into SNAP0..3 (dest, src-addr, value), then dump
// uTab from RAM, then run 2 frames and compare restore output to expectation.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyCap(t *testing.T) {
	if os.Getenv("LOONYCAP") == "" {
		t.Skip("set LOONYCAP=1")
	}
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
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
	emu.cpu.HaltWakeOnInt = true
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	// uTab dump
	ut := syms["uTab"]
	fmt.Printf("uTab@$%04X:", ut)
	for i := 0; i < 16; i++ {
		fmt.Printf(" %02X", emu.mem.Read(ut+uint16(i)))
	}
	fmt.Println()
	// p_byte capture sites: ld a,(hl) / ld (ix),a  7E ED 36?? no: ED 77? (ix) stores: 36 nn / ED 77.
	// log: every store (ED 77) executed in PC window [p_pass, p_pass+80]
	p := syms["paint_static"]
	fmt.Printf("paint_static=$%04X p_pass region: scan\n", p)
	// find p_pass label via scan: p_row/p_byte — use syms
	pRow := syms["p_row"]
	pByte := syms["p_byte"]
	uByte := syms["u_byte"]
	fmt.Printf("p_row=$%04X p_byte=$%04X u_byte=$%04X\n", pRow, pByte, uByte)
	var caps [][3]uint16
	var outs [][3]uint16
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		pc := emu.cpu.PC
		if pc >= pByte && pc <= pByte+8 {
			caps = append(caps, [3]uint16{pc, addr, uint16(val)})
		}
		if pc >= uByte && pc <= uByte+8 {
			outs = append(outs, [3]uint16{pc, addr, uint16(val)})
			if len(outs) <= 24 {
				fmt.Printf("   U ry=%d ix=$%04X addr=$%04X\n",
					emu.mem.Read(syms["ry"]), emu.cpu.IX, addr)
			}
		}
	}
	// run until p_pass capture completes (320 snap bytes)
	steps := 0
	for len(caps) < 320 && steps < 4000000 {
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
	fmt.Printf("CAPTURES n=%d\n", len(caps))
	for i, c := range caps {
		if i%8 == 0 {
			fmt.Printf("  ")
		}
		fmt.Printf("$%04X<-%02X@pc%04X  ", c[1]&0x0FFF, c[2], c[0])
		if i%8 == 7 {
			fmt.Println()
		}
	}
	// now 2 loop frames, collect u_pass outputs
	outs = outs[:0]

	hits := 0
	loopPC := syms["loop"]
	for hits < 3 && steps < 8000000 {
		if emu.cpu.PC == loopPC {
			hits++
		}
		if hits > 0 && hits < 2 && emu.cpu.PC == uByte {
			if (steps&31) == 0 {
				fmt.Printf("  UBYTE ry=%d cols? ix=$%04X hl=$%04X\n",
					emu.mem.Read(syms["ry"]), emu.cpu.IX, emu.cpu.HL())
			}
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
	fmt.Printf("RESTORES n=%d (expect 320/frame x frames)\n", len(outs))
	for i, c := range outs {
		if i > 40 && i%16 == 0 {
			fmt.Println("  ...")
			break
		}
		fmt.Printf("$%04X=%02X ", c[1], c[2])
	}
	fmt.Println()
}
