package main

// loony_attr_test.go — LOONYATTR=1: frame-driven (production loop) strict
// census of who writes attribute memory ($5800-$5AFF) while v14.2 scrolls.
// Seva 2026-10-28: colored blocks on real Fuse + misaligned cars/vans +
// mangled skyline = stamps overrun right edge into attrs (or attrs never
// match baked layout). Capture pc+tx+curX+curY+swb per offending write.
import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyAttr(t *testing.T) {
	if os.Getenv("LOONYATTR") == "" {
		t.Skip("set LOONYATTR=1")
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
			fmt.Printf("landed f=%d PC=$%04X t=%d\n", f, emu.cpu.PC, emu.mem.Read(syms["t"]))
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	// bake complete now — every attr write from here is a suspect.
	type hit struct {
		pc, addr uint16
		val      byte
		tx       byte
	}
	var hits []hit
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr >= 0x5800 && addr <= 0x5AFF && len(hits) < 60 {
			hits = append(hits, hit{pc: pc, addr: addr, val: val, tx: emu.mem.Read(syms["tx"])})
		}
	}
	for f := 0; f < 60; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	emu.mem.WriteObserver = nil
	fmt.Printf("ATTR writes post-land: %d (want 0)\n", len(hits))
	perPC := map[uint16]int{}
	for i, h := range hits {
		perPC[h.pc]++
		if i < 16 {
			// decode attr cell → (x,y)
			off := addr_off(h.addr)
			fmt.Printf("pc=$%04X addr=$%04X val=%02X tx=%d attr(row=%d col=%d)\n",
				h.pc, h.addr, h.val, h.tx, off/32, off%32)
		}
	}
	k := []uint16{}
	for pc := range perPC {
		k = append(k, pc)
	}
	sort.Slice(k, func(i, j int) bool { return perPC[k[i]] > perPC[k[j]] })
	names := []string{"stamp", "paintbuf", "loop", "isr", "calc_row", "paint_static", "statics", "shift_row", "scroll_sky", "scroll_sleep", "underband", "smoke", "rect_e", "u_pass", "p_pass"}
	fmt.Printf("offenders: ")
	for i := 0; i < len(k) && i < 8; i++ {
		best, bd := "?", uint16(0xFFFF)
		for _, n := range names {
			a := syms[n]
			if a != 0 && k[i] >= a {
				if d := k[i] - a; d < bd && d < 0x160 {
					bd, best = d, n
				}
			}
		}
		fmt.Printf("$%04X(%s+%d):%d ", k[i], best, bd, perPC[k[i]])
	}
	fmt.Println()
}

func addr_off(a uint16) int { return int(a) - 0x5800 }
