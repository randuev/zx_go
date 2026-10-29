package main

// loony_skyprobe_test.go — LOONYSKY=1: why does the screen skyline stay
// stale? Read BOTH display-capable banks physically and compare to bake;
// track $7FFD writes and flipnow hits.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonySkyProbe(t *testing.T) {
	if os.Getenv("LOONYSKY") == "" {
		t.Skip("set LOONYSKY=1")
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
	// SKYPIX lives INSIDE the code page ($94BC). Watch every write into the
	// tile from BOOT onward; the pristine reference is captured right after
	// land (before any shift paints touch it). Any later write that changes
	// a tile byte is logged with PC — the sprite/stamp writer attribution.
	tile0 := syms["SKYPIX"]
	var refTile [0x140]byte
	refCaptured := false
	writes := []string{}
	garbageHits := []string{}
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if addr >= tile0 && addr <= tile0+0x13F {
			if refCaptured && refTile[addr-tile0] != val && len(writes) < 20 {
				writes = append(writes, fmt.Sprintf("TILE PC=$%04X W $%04X<=$%02X (ref $%02X)", emu.cpu.PC, addr, val, refTile[addr-tile0]))
			}
			return
		}
		// ONLY row48 bitmap bytes through either window ($40C0+/$C0C0+c):
		// the exact skyline top row cells where garbage marched in.
		if pc_ := emu.cpu.PC; pc_ < 0x8000 {
			return // boot ROM era — not our fault
		}
		inRow := (addr >= 0x40C0 && addr <= 0x40CF) || (addr >= 0xC0C0 && addr <= 0xC0DF)
		if inRow && emu.cpu.PC >= 0x8241 && emu.cpu.PC < 0x82C0 && len(garbageHits) < 30 {
			garbageHits = append(garbageHits, fmt.Sprintf("W $%04X<=$%02X PC=$%04X IX=$%04X HL=$%04X DE=$%04X BC=$%04X A=$%02X", addr, val, emu.cpu.PC, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC(), emu.cpu.A))
		}
		if false && (val == 0x98 || val == 0x0C) && len(garbageHits) < 40 {
			garbageHits = append(garbageHits, fmt.Sprintf("PC=$%04X W $%04X<=$%02X IX=$%04X HL=$%04X DE=$%04X BC=$%04X A=$%02X", emu.cpu.PC, addr, val, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC(), emu.cpu.A))
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()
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
	for k := 0; k < 0x140; k++ {
		refTile[k] = emu.mem.Read(tile0 + uint16(k))
	}
	refCaptured = true

	off := uint16(0xC0) // canonical ULA offset of screen (x=0,y=48) — skyline top row
	frames := 0
	haltPC := syms["loop"] + 0x15
	mismFlip := 0
	firstBad := -1
	for fr := 0; fr < 400 && frames < 40; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC == haltPC && emu.cpu.Halted && emu.cpu.IM == 2 {
			m := emu.mem.GetMMU(2)
			line := ""
			nz := 0
			for c := 0; c < 16; c++ {
				v := emu.mem.Read(0x4000 + off + uint16(c))
				line += fmt.Sprintf("%02X", v)
				if v != 0 {
					nz++
				}
			}
			skyk := emu.mem.Read(syms["skyK"])
			tt := emu.mem.Read(syms["t"])
			// expected tile row0 col0 rotated by shifts already applied
			fmt.Printf("f%-3d mmu4=%02X t=%02X skyK=%02X row48:[%s]\n", frames, m, tt, skyk, line)
			if nz == 0 && m == 0x0A {
				mismFlip++
				if firstBad < 0 {
					firstBad = frames
				}
			}
			frames++
		}
	}
	fmt.Printf("blank-sky-on-bankA frames=%d first=%d\n", mismFlip, firstBad)
	fmt.Printf("SKYPIX corruption writes=%d\n", len(writes))
	for _, w := range writes {
		fmt.Println(" ", w)
	}
	fmt.Printf("garbage-value writes=%d\n", len(garbageHits))
	for _, w := range garbageHits {
		fmt.Println(" ", w)
	}
	// final tile row0 dump vs ref
	fmt.Printf("tile row0 now: ")
	for c := 0; c < 16; c++ {
		fmt.Printf("%02X", emu.mem.Read(tile0+uint16(c)))
	}
	fmt.Printf("\ntile row0 ref: ")
	for c := 0; c < 16; c++ {
		fmt.Printf("%02X", refTile[c])
	}
	fmt.Println()
}
