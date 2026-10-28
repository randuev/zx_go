package main

// loony_color_test.go — LOONYCOLOR=1: the color-blind-spot killer.
// Renders the ACTUAL displayed bank in full ZX color (bitmap + attribute
// cells), because every prior rig was bitmap-only and literally could not
// show the colored blocks Seva sees on real Fuse. Also histograms the
// attribute region to prove whether $5800 attrs are uniform 0x07 (by design)
// or garbage (the bug). Seva directive: compare stages against references —
// this is the frame he is actually looking at.
import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

var zxPal = [8][3]byte{
	{0, 0, 0}, {0, 0, 215}, {215, 0, 0}, {215, 0, 215},
	{0, 215, 0}, {0, 215, 215}, {215, 215, 0}, {215, 215, 215},
}
var zxPalBright = [8][3]byte{
	{0, 0, 0}, {0, 0, 255}, {255, 0, 0}, {255, 0, 255},
	{0, 255, 0}, {0, 255, 255}, {255, 255, 0}, {255, 255, 255},
}

func TestLoonyColor(t *testing.T) {
	if os.Getenv("LOONYCOLOR") == "" {
		t.Skip("set LOONYCOLOR=1")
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
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	// Arm BEFORE land: attrs are baked during init/statics — post-land
	// watchers structurally miss the corruption. Catch first writes w/ regs.
	type awrite struct {
		pc, addr  uint16
		val       byte
		curX, cur byte
	}
	var aw []awrite
	romStrays := 0
	armObserver := true
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if !armObserver {
			return
		}
		if addr >= 0x5800 && addr <= 0x5AFF && val != 0x07 {
			if pc < 0x8000 {
				romStrays++
				return
			}
			if len(aw) < 400 {
				aw = append(aw, awrite{pc: pc, addr: addr, val: val,
					curX: emu.mem.Read(syms["curX"]), cur: emu.mem.Read(syms["curY"])})
			}
		}
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	emu.mem.WriteObserver = nil
	names := []string{"stamp", "shift_row", "scroll_sky", "scroll_sleep", "underband", "smoke", "paintbuf", "paint_static", "statics", "rect_e", "loop", "isr"}
	demoW := 0
	for _, w := range aw {
		if w.pc >= 0x8000 {
			demoW++
		}
	}
	fmt.Printf("attr strays ROM-path=%d demo-code=%d\n", romStrays, len(aw))
	shown := 0
	for i := len(aw) - 1; i >= 0 && shown < 30; i-- {
		w := aw[i]
		if w.pc < 0x8000 {
			continue
		}
		shown++
		best, bd := "?", uint16(0xFFFF)
		for _, n := range names {
			if a := syms[n]; a != 0 && w.pc >= a && w.pc-a < bd {
				bd, best = w.pc-a, n
			}
		}
		fmt.Printf("  pc=$%04X(%s+%d) addr=$%04X val=$%02X curX=%d curY=%d\n", w.pc, best, bd, w.addr, w.val, w.curX, w.cur)
	}
	if demoW == 0 {
		fmt.Println("no demo-code attr writes — strays must postdate ldir via ROM path; freeze land instant:")
	}
	fmt.Printf("landed. mmu slots: $4000=%02X $6000=%02X $8000=%02X $A000=%02X $C000=%02X $E000=%02X\n",
		emu.mem.GetMMU(2), emu.mem.GetMMU(3), emu.mem.GetMMU(4), emu.mem.GetMMU(5), emu.mem.GetMMU(6), emu.mem.GetMMU(7))

	// Attribute-integrity histogram over the displayed attribute region.
	p5a := emu.mem.RAM8KPage(10)
	attrHist := map[byte]int{}
	for off := 0x1800; off <= 0x1AFF; off++ {
		attrHist[p5a[off]]++
	}
	keys := []int{}
	for k := range attrHist {
		keys = append(keys, int(k))
	}
	sort.Ints(keys)
	fmt.Printf("ATTR histogram (want ALL 0x07):")
	for _, k := range keys {
		fmt.Printf(" $%02X x%d", k, attrHist[byte(k)])
	}
	fmt.Println()
	fmt.Printf("stray attr CELLS: ")
	for off := 0x1800; off <= 0x1AFF; off++ {
		if p5a[off] != 0x07 {
			cell := off - 0x1800
			fmt.Printf("$%04X(r%d,c%d)=%02X ", 0x5800+off-0x1800+0x0000, cell/32, cell%32, p5a[off])
		}
	}
	fmt.Println()

	// Full-color render of the displayed bank.
	render := func(path string) {
		img := image.NewRGBA(image.Rect(0, 0, 256, 192))
		px := func(y, x int) bool {
			off := ((y&7)<<8) + ((y>>3&7)<<5) + ((y>>6)<<11) + x/8
			return p5a[off]&(0x80>>(x&7)) != 0
		}
		for cy := 0; cy < 24; cy++ {
			for cx := 0; cx < 32; cx++ {
				attr := p5a[0x1800+cy*32+cx]
				bright := attr&0x80 != 0
				paper := zxPal[(attr>>4)&7]
				ink := zxPal[attr&7]
				if bright {
					ink = zxPalBright[attr&7]
				}
				for dy := 0; dy < 8; dy++ {
					for dx := 0; dx < 8; dx++ {
						y := cy*8 + dy
						x := cx*8 + dx
						c := paper
						if px(y, x) {
							c = ink
						}
						img.Set(x, y, color.RGBA{c[0], c[1], c[2], 255})
					}
				}
			}
		}
		out, _ := os.Create(path)
		png.Encode(out, img)
		out.Close()
	}
	for f := 0; f < 24; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if f >= 18 {
			// re-read attrs each frame to catch runtime attr churn
			litInk := 0
			for off := 0x1800; off <= 0x1AFF; off++ {
				if p5a[off] != 0x07 {
					litInk++
				}
			}
			fmt.Printf("f%02d t=%d tx=%3d non07_attrs=%d\n", f, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), litInk)
			render(fmt.Sprintf("/tmp/loony_color_%02d.png", f))
		}
	}
}
