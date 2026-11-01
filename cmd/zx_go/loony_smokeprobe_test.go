package main

// loony_smokeprobe_test.go — LOONYSMOKE=1 THROWAWAY: ride-boot, hook the
// displayed-bank write stream restricted to the smoke rect (px cols 6..8,
// rows 78..115). Report EVERY store with PC, dest, val. If PUFF ring bytes
// arrive at dests that don't match stamp's row math, the PC/dest pattern
// localises the diagonal fragmentation.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonySmokeProbe(t *testing.T) {
	if os.Getenv("LOONYSMOKE") == "" {
		t.Skip("set LOONYSMOKE=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
	}
	tapRaw, _ := os.ReadFile(tap)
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
	emu.cpu.HaltWakeOnInt = true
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
	fr := 0
	n := 0
	var hookFires uint64
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		hookFires++
		// displayed bank at $4000: map bank-relative addr to screen row/col
		if n < 12 {
			fmt.Printf("ANY f=%d bank=%d addr=$%04X val=$%02X pc=$%04X\n", fr, bank, addr, val, emu.cpu.PC)
		}
		a := addr
		third := (a >> 11) & 3
		prow := (a >> 8) & 7
		crow := (a >> 5) & 7
		col := a & 31
		if third > 2 {
			return
		}
		y := third*64 + crow*8 + prow
		if y < 70 || y > 113 || col < 6 || col > 8 {
			return
		}
		_ = bank
		if n < 4000 && val != 0 && fr > 2 {
			ret := uint16(emu.mem.Read(emu.cpu.SP)) | uint16(emu.mem.Read(emu.cpu.SP+1))<<8
			fmt.Printf("f=%d bank=%d y=%3d col=%d pc=$%04X ret=$%04X val=$%02X curX=%d curY=%d si=%d t=%d swb=%d sht=%d\n",
				fr, bank, y, col, emu.cpu.PC, ret, val, emu.mem.Read(syms["curX"]), emu.mem.Read(syms["curY"]), emu.mem.Read(syms["si"]), emu.mem.Read(syms["t"]), emu.mem.Read(syms["swb"]), emu.mem.Read(syms["sht"]))
		}
		n++
	})
	for f := 0; f < 60; f++ {
		fr = f
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if f%10 == 9 {
			fmt.Printf("PROBE f=%d pc=$%04X t=%d halted=%v hook_fires=%d\n", f, emu.cpu.PC, emu.mem.Read(syms["t"]), emu.cpu.Halted, hookFires)
		}
	}
	fmt.Printf("smoke-rect stores=%d\n", n)
}
