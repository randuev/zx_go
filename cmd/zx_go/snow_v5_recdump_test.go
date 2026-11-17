package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowRecDump(t *testing.T) {
	prev := cliFlagsActive
	nf := cliFlags{}
	if prev != nil {
		nf = *prev
	}
	nf.noSound = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()
	raw, _ := os.ReadFile(os.Getenv("SNOW_TAP"))
	var code []byte
	off := 0
	for off+2 <= len(raw) {
		n := int(raw[off]) | int(raw[off+1])<<8
		off += 2
		p := raw[off : off+n]
		off += n
		if p[0] == 0xFF && n > 5000 {
			code = p[1 : n-1]
		}
	}
	emu, _ := newEmulator(roms.ModelPlus2)
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range code {
		emu.mem.Write(uint16(0x8000+i), v)
	}
	emu.cpu.SP = 0xFF00
	emu.mem.Write(0xFEFF, 0x00)
	emu.mem.Write(0xFEFE, 0x00)
	emu.cpu.PC = 0x8000
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	for f := 1; f <= 700; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	// flake records: 12 x 4 @ $8C00
	rec := make([]byte, 48)
	for i := range rec {
		rec[i] = emu.mem.Read(uint16(0x8C00 + i))
	}
	hmap := make([]byte, 40)
	for i := range hmap {
		hmap[i] = emu.mem.Read(uint16(0x8B00 + i))
	}
	fmt.Printf("RECS %x\nHMAP %x\nseed=%02X fcnt=%02X wind=%02X\n", rec, hmap,
		emu.mem.Read(0x8C9C), emu.mem.Read(0x8C91), emu.mem.Read(0x8C93))
}

func TestSnowScrollDump(t *testing.T) {
	prev := cliFlagsActive
	nf := cliFlags{}
	if prev != nil {
		nf = *prev
	}
	nf.noSound = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()
	raw, _ := os.ReadFile(os.Getenv("SNOW_TAP"))
	var code []byte
	off := 0
	for off+2 <= len(raw) {
		n := int(raw[off]) | int(raw[off+1])<<8
		off += 2
		p := raw[off : off+n]
		off += n
		if p[0] == 0xFF && n > 5000 {
			code = p[1 : n-1]
		}
	}
	emu, _ := newEmulator(roms.ModelPlus2)
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range code {
		emu.mem.Write(uint16(0x8000+i), v)
	}
	emu.cpu.SP = 0xFF00
	emu.mem.Write(0xFEFF, 0x00)
	emu.mem.Write(0xFEFE, 0x00)
	emu.cpu.PC = 0x8000
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	for f := 1; f <= 700; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	g := make([]byte, 16)
	for i := range g {
		g[i] = emu.mem.Read(uint16(0x8CA0 + i))
	}
	// text band pixel rows 176..179, all 32 cols
	band := func(y int) []byte {
		b := make([]byte, 32)
		for c := 0; c < 32; c++ {
			off := (y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20 + c
			b[c] = emu.mem.Read(uint16(0x4000 + off))
		}
		return b
	}
	fmt.Printf("GLOB %x fcnt=%02X\n", g, emu.mem.Read(0x8C91))
	for _, y := range []int{176, 177, 178, 179} {
		fmt.Printf("y%03d %x\n", y, band(y))
	}
	for _, y := range []int{45, 46, 47} {
		fmt.Printf("y%03d %x\n", y, band(y))
	}
}
