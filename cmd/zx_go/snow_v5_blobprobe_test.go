package main

import (
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestSnowV5BlobProbe(t *testing.T) {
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
	frame := 0
	type rec struct {
		pc   uint16
		n    int
		minA uint16
		maxA uint16
	}
	writers := map[uint16]*rec{}
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if frame > 690 {
			return
		}
		if addr >= 0x4000 && addr < 0x4800 && val != 0 {
			r := writers[emu.cpu.PC]
			if r == nil {
				r = &rec{pc: emu.cpu.PC, minA: addr, maxA: addr}
				writers[emu.cpu.PC] = r
			}
			r.n++
			if addr < r.minA {
				r.minA = addr
			}
			if addr > r.maxA {
				r.maxA = addr
			}
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()
	for f := 1; f <= 690; f++ {
		frame = f
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	keys := []uint16{}
	for pc := range writers {
		keys = append(keys, pc)
	}
	sort.Slice(keys, func(i, j int) bool { return writers[keys[i]].n > writers[keys[j]].n })
	for _, pc := range keys {
		r := writers[pc]
		fmt.Printf("WRITER pc=$%04X n=%d addrs $%04X..$%04X\n", pc, r.n, r.minA, r.maxA)
	}
}

func TestSnowBandDump(t *testing.T) {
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
	for _, y := range []int{48, 49, 50, 55, 56, 72} {
		third := y >> 6
		prow := y & 7
		crow := (y >> 3) & 7
		base := uint16(0x4000 + third*0x800 + prow*0x100 + crow*0x20)
		fmt.Printf("y=%d base=$%04X:", y, base)
		for c := 0; c < 32; c++ {
			b := emu.mem.Read(base + uint16(c))
			if b != 0 {
				fmt.Printf(" c%d=%02X", c, b)
			}
		}
		fmt.Println()
	}
	// flake records at this frame
	for k := 0; k < 12; k++ {
		x := emu.mem.Read(uint16(0x8C00 + 4*k))
		yv := emu.mem.Read(uint16(0x8C01 + 4*k))
		ki := emu.mem.Read(uint16(0x8C02 + 4*k))
		ph := emu.mem.Read(uint16(0x8C03 + 4*k))
		fmt.Printf("flake%2d x=%3d y=%3d k=%d p=%d\n", k, x, yv, ki, ph)
	}
}

func TestSnowInkScan(t *testing.T) {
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
	// accumulate ink map: count bytes lit per screen y over last 60 frames
	ink := map[int]int{}
	for f := 640; f <= 700; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if f == 700 {
			for y := 0; y < 176; y++ {
				n := 0
				for c := 0; c < 32; c++ {
					off := (y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20 + c
					if emu.mem.Read(uint16(0x4000+off)) != 0 {
						n++
					}
				}
				if n >= 6 {
					ink[y] = n
				}
			}
		}
	}
	ys := []int{}
	for y := range ink {
		ys = append(ys, y)
	}
	sort.Ints(ys)
	for _, y := range ys {
		fmt.Printf("DENSE y=%d nzbytes=%d\n", y, ink[y])
	}
	if len(ys) == 0 {
		fmt.Println("NO DENSE ROWS — screen sparse/normal")
	}
}

func TestSnowAttrDump(t *testing.T) {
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
	fmt.Println("attr rows 4..10 (y32..87):")
	for ar := 4; ar <= 10; ar++ {
		fmt.Printf("ar=%d:", ar)
		for c := 0; c < 32; c++ {
			fmt.Printf(" %02X", emu.mem.Read(uint16(0x5800+ar*32+c)))
		}
		fmt.Println()
	}
}
