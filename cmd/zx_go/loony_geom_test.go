package main

// loony_geom_test.go — LOONY=1: phase-capture. Save PNG every loop frame
// for 24 frames + census each frame: lit-byte map of band vs below-rail
// zone + tx/rot/bob, to localize which stamp paints at the wrong place
// (title split + under-rail ghosts, Seva screenshot 2026-10-25).
import (
	"fmt"
	"image"
	"image/color"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyGeom(t *testing.T) {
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
	tx := syms["tx"]
	tSym := syms["t"]

	// census: lit bytes per zone on the DISPLAYED bank: 0=title(0-63),
	// 1=band(104-175), 2=below-rail(176-239)
	census := func() (int, int, int) {
		z := [3]int{}
		for y := 0; y < 240; y++ {
			for c := 0; c < 32; c++ {
				a := uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c)
				if emu.mem.Read(a) != 0 {
					switch {
					case y <= 63:
						z[0]++
					case y >= 104 && y <= 175:
						z[1]++
					case y >= 176:
						z[2]++
					}
				}
			}
		}
		return z[0], z[1], z[2]
	}

	// run to first loop hit, then capture one full loop per frame
	for i := 0; i < 2000000; i++ {
		if emu.cpu.PC == loopPC {
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	f := 0
	for it := 0; it < 24; it++ {
		// v12: manual StepInstructionWithIRQ does not run the screen
		// compositor and lastFrame() froze (byte-identical captures
		// diagnostic 2026-10-25) — render the DISPLAYED bank straight
		// from RAM, canonical ULA layout, through the live paging window.
		runOneFrameHeadless(emu, roms.ModelPlus2)
		img := image.NewRGBA(image.Rect(0, 0, 256, 192))
		for y := 0; y < 192; y++ {
			for c := 0; c < 32; c++ {
				b := emu.mem.Read(uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c))
				for bit := 0; bit < 8; bit++ {
					if b&(0x80>>bit) != 0 {
						img.Set(c*8+bit, y, color.White)
					}
				}
			}
		}
		txv := emu.mem.Read(tx)
		tv := emu.mem.Read(tSym)
		z0, z1, z2 := census()
		name := fmt.Sprintf("/tmp/loony_g%02d_t%03d_tx%03d.png", f, tv, txv)
		if err := savePNGAtomic(name, img); err != nil {
			t.Log(err)
		}
		fmt.Printf("cap %02d t=%d tx=%d rot=%d title=%d band=%d below=%d\n",
			f, tv, txv, txv&7, z0, z1, z2)
		f++
	}
}
