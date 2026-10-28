package main

// loony_census_test.go — LOONYCENSUS=1: frame-driven native boot; each frame
// record where bank5 paint actually landed: lit-byte count, bounding rows,
// per-feature pixel probes (loco y-band, van y-band, rail y, BERLIN y-band,
// LOONY y-band, sky y-band, smoke x-range), and save a reference PNG. Also
// snapshot tx at every loop head so x-offsets are auditable. Seva says sky
// and cars misaligned — the census is the referee.
import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyCensus(t *testing.T) {
	if os.Getenv("LOONYCENSUS") == "" {
		t.Skip("set LOONYCENSUS=1")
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
	p5a := emu.mem.RAM8KPage(10)
	p5b := emu.mem.RAM8KPage(11)
	px := func(y, x int) bool {
		// bank5 physical offset: bank5 is $4000 window → page10=$4000-$5FFF,
		// page11=$6000-$7FFF?? NO — v14 display bank5 at $4000 is pages 10+11.
		off := ((y&7)<<8) + ((y>>3&7)<<5) + ((y>>6)<<11) + x/8
		var b byte
		if off < 0x2000 {
			b = p5a[off]
		} else {
			b = p5b[off-0x2000]
		}
		return b&(0x80>>(x&7)) != 0
	}
	loopPC := syms["loop"]
	prevPC := loopPC
	txAtLoop := -1
	iterations := 0
	for f := 0; f < 40; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		// detect new loop pass: PC wrapped past loopPC
		if tx := int(emu.mem.Read(syms["tx"])); tx != txAtLoop && emu.cpu.PC >= loopPC && emu.cpu.PC < loopPC+0x10 {
			txAtLoop = tx
			iterations++
		}
		lit := 0
		minY, maxY := 999, -1
		skyLit, skyMinY, skyMaxY := 0, 999, -1
		for y := 0; y < 192; y++ {
			for x := 0; x < 256; x++ {
				if px(y, x) {
					lit++
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
					if y >= 56 && y < 84 {
						skyLit++
						if y < skyMinY {
							skyMinY = y
						}
						if y > skyMaxY {
							skyMaxY = y
						}
					}
				}
			}
		}
		fmt.Printf("f%02d t=%d tx=%3d lit=%5d rows=%d..%d sky(y56-83)=%d %d..%d\n",
			f, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), lit, minY, maxY, skyLit, skyMinY, skyMaxY)
		img := image.NewRGBA(image.Rect(0, 0, 256, 192))
		for y := 0; y < 192; y++ {
			for x := 0; x < 256; x++ {
				c := color.RGBA{0, 0, 0, 255}
				if px(y, x) {
					c = color.RGBA{255, 255, 255, 255}
				}
				img.Set(x, y, c)
			}
		}
		if f >= 30 {
			fn := fmt.Sprintf("/tmp/loony_census_%02d.png", f)
			out, _ := os.Create(fn)
			png.Encode(out, img)
			out.Close()
		}
	}
	prevPC = loopPC
	_ = prevPC
	fmt.Printf("loop iterations observed=%d\n", iterations)
}
