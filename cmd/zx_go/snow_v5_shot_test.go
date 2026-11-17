package main

// snow_v5_shot_test — deterministic PNG shots of snow v5 (YROWTAB px) for
// visual proof. Boots via the direct-load contract (same parser as
// snow_scost_test), runs frames with the halt-wake law, and renders the
// DISPLAYED $4000 window through canonical ULA decode + attrs.
// Run: go test ./cmd/zx_go/ -run TestSnowV5Shots -count=1 -v

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

var zx16 = [16]color.RGBA{
	{0, 0, 0, 255}, {0, 0, 0xD7, 255}, {0xD7, 0, 0, 255}, {0xD7, 0xD7, 0xD7, 255},
	{0, 0xD7, 0, 255}, {0, 0xD7, 0xD7, 255}, {0xD7, 0xD7, 0, 255}, {0xD7, 0xD7, 0xD7, 255},
	{0, 0, 0, 255}, {0, 0, 0xFF, 255}, {0xFF, 0, 0, 255}, {0xFF, 0, 0xFF, 255},
	{0, 0xFF, 0, 255}, {0, 0xFF, 0xFF, 255}, {0xFF, 0xFF, 0, 255}, {0xFF, 0xFF, 0xFF, 255},
}

func TestSnowV5Shots(t *testing.T) {
	prev := cliFlagsActive
	nf := cliFlags{}
	if prev != nil {
		nf = *prev
	}
	nf.noSound = true
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()

	tapPath := "/root/nerve-workspace/demos/snow/snow.tap"
	if p := os.Getenv("SNOW_TAP"); p != "" {
		tapPath = p
	}
	raw, err := os.ReadFile(tapPath)
	if err != nil {
		t.Fatal(err)
	}
	var code []byte
	off := 0
	for off+2 <= len(raw) {
		n := int(raw[off]) | int(raw[off+1])<<8
		off += 2
		p := raw[off : off+n]
		off += n
		if len(p) < 16 {
			continue
		}
		if p[0] == 0xFF && n > 5000 {
			code = p[1 : n-1]
		}
	}
	if code == nil {
		t.Fatal("no big CODE block")
	}
	t.Logf("code block %d bytes", len(code))

	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatal(err)
	}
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

	shots := map[int]string{5: "boot", 700: "storm", 1500: "mid", 2195: "drift", 2500: "late"}
	f := 0
	for target := 1; target <= 2500; target++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		f++
		name, ok := shots[target]
		if !ok {
			continue
		}
		img := image.NewRGBA(image.Rect(0, 0, 256, 192))
		for y := 0; y < 192; y++ {
			for cb := 0; cb < 32; cb++ {
				off := (y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20 + cb
				b := emu.mem.Read(uint16(0x4000 + off))
				attr := emu.mem.Read(uint16(0x5800+((y>>3)*32 + cb)))
				ink, pap := zx16[attr&7], zx16[8+((attr>>3)&7)]
				if attr&0x40 != 0 {
					ink = zx16[8+(attr&7)]
				}
				for bit := 0; bit < 8; bit++ {
					col := cb*8 + (7 - bit)
					c := pap
					if b&(1<<bit) != 0 {
						c = ink
					}
					img.Set(col, y, c)
				}
			}
		}
		pfx := os.Getenv("SNOWSHOT_PREFIX")
		if pfx == "" {
			pfx = "vX"
		}
		path := "/tmp/snowab/" + pfx + "_" + name + ".png"
		if err := savePNGAtomic(path, img); err != nil {
			t.Fatalf("shot %s: %v", name, err)
		}
		t.Logf("f=%d shot %s pc=$%04X", f, path, emu.cpu.PC)
	}
}
