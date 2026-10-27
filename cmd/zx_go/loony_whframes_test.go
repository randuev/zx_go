package main

// loony_whframes_test.go — LOONYWHF=1: hash the displayed wheel-box bytes
// across ~25 native-loop frames; report per-frame same/diff. v14 wheel
// spin truth: phase from wcnt&7 must change the box content almost every
// frame (v9 bake, 8 distinct images).
import (
	"crypto/md5"
	"fmt"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyWhFrames(t *testing.T) {
	if os.Getenv("LOONYWHF") == "" {
		t.Skip("set LOONYWHF=1")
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
	loopPC := syms["loop"]
	stampPC := syms["stamp"]
	snap0 := syms["SNAP0"]
	symsBX := syms["bx0"]
	symsY := syms["curY"]
	symsW := syms["swb"]
	symsH := syms["sht"]
	off := func(y, c int) uint16 {
		return uint16((y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20) + uint16(c)
	}
	boxes := []struct {
		name     string
		y0, y1   int
		cols     []int
	}{
		{"whl8L", 148, 165, []int{3, 4, 5}},
		{"whl8R", 148, 165, []int{5, 6, 7}},
		{"whl4", 156, 165, []int{13}},
		{"whl6a", 152, 165, []int{17, 18}},
		{"whl6b", 152, 165, []int{20, 21}},
		{"whl6c", 152, 165, []int{25, 26}},
	}
	prevH := make([]string, len(boxes))
	diff := make([]int, len(boxes))
	loopHits := 0
	// write witness: every RAM write into the wheel-box window rows148..163
	// cols3..7 while loopHits<8, tagged with executing PC.
	var wwrites [][3]uint16
	witness := func(y0, y1 int, cols []int) {
		emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
			if loopHits >= 8 {
				return
			}
			if addr < 0x4000 || addr > 0x57FF {
				return
			}
			a := addr - 0x4000
			third := (a >> 11) & 3
			pr := (a >> 8) & 7
			cr := (a >> 5) & 7
			xc := int(a & 31)
			y := int(third)*64 + int(cr)*8 + int(pr)
			if y < y0 || y >= y1 {
				return
			}
			ok := false
			for _, c := range cols {
				if xc == c {
					ok = true
				}
			}
			if !ok {
				return
			}
			wwrites = append(wwrites, [3]uint16{emu.cpu.PC, addr, uint16(val)})
		}
	}
	boxBytes := func(bank int, y0, y1 int, cols []int) []byte {
		// $4000..$57FF lives in the first 8K page of the 16K bank
		page := emu.mem.RAM8KPage(bank*2)
		if len(page) == 0 {
			return nil
		}
		var buf []byte
		for y := y0; y < y1; y++ {
			for _, c := range cols {
				a := int(off(y, c))
				buf = append(buf, page[a])
			}
		}
		return buf
	}
	witness(148, 164, []int{3, 4, 5, 6, 7})
	steps := 0
	stampsInLoop := 0
	for loopHits < 25 && steps < 8000000 {
		if emu.cpu.PC == stampPC {
			stampsInLoop++
			de := emu.cpu.DE()
			r0 := emu.mem.Read(de)
			r1 := emu.mem.Read(de + 1)
			fmt.Printf("STAMP bx0=%d y=%d w=%d h=%d de=$%04X row0=%02X %02X wph=%d\n",
				emu.mem.Read(symsBX), emu.mem.Read(symsY), emu.mem.Read(symsW),
				emu.mem.Read(symsH), de, r0, r1, emu.mem.Read(syms["wph"]))
		}
		if emu.cpu.PC == loopPC {
			if len(wwrites) > 0 {
				pcCnt := map[uint16]int{}
				dupe := map[uint16]int{}
				for _, w := range wwrites {
					pcCnt[w[0]]++
					dupe[w[1]]++
				}
				nDupe := 0
				for _, n := range dupe {
					if n > 1 {
						nDupe++
					}
				}
				fmt.Printf("WWRITES f%02d n=%d dupAddrs=%d\n", loopHits, len(wwrites), nDupe)
				type kv struct {
					k uint16
					v int
				}
				var all []kv
				for k, v := range pcCnt {
					all = append(all, kv{k, v})
				}
				sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
				for i, e := range all {
					if i >= 8 {
						break
					}
					fmt.Printf("   pc=$%04X n=%d\n", e.k, e.v)
				}
				wwrites = wwrites[:0]
			}
			if loopHits > 0 {
				fmt.Printf("LOOP%02d stamps_in_prev_window=%d\n", loopHits, stampsInLoop)
				if loopHits == 12 {
					b := make([]byte, 80)
					for i := range b {
						b[i] = emu.mem.Read(snap0 + uint16(i))
					}
					fmt.Printf("SNAP0=% x\n", b)
					// live sprite RAM for current wheel phase
					ph := int(emu.mem.Read(syms["wph"])) & 7
					de := syms["WHL8_0"] + uint16(ph*51)
					sb := make([]byte, 51)
					for i := range sb {
						sb[i] = emu.mem.Read(de + uint16(i))
					}
					fmt.Printf("LIVESPR de=$%04X % x\n", de, sb)
					w0 := syms["WHL8_0"]
					w0b := make([]byte, 51)
					for i := range w0b {
						w0b[i] = emu.mem.Read(w0 + uint16(i))
					}
					fmt.Printf("WHL8_0  % x\n", w0b)
				}
			}
			stampsInLoop = 0
			loopHits++
			if h5 := boxBytes(5, 148, 164, []int{3, 4, 5}); h5 != nil {
				h7 := boxBytes(7, 148, 164, []int{3, 4, 5})
				o := off(148, 3)
				fmt.Printf("BANK5 f%02d %x | BANK7 %x | win=%02X b5=%02X b7=%02X scrbase=%02X wph=%d\n",
					loopHits, md5.Sum(h5), md5.Sum(h7),
					emu.mem.Read(0x4000+o), emu.mem.RAM8KPage(10)[o],
					emu.mem.RAM8KPage(14)[o], emu.mem.Read(syms["scrbase"]),
					emu.mem.Read(syms["wph"]))
			}
			for bi, bx := range boxes {
				var buf []byte
				for y := bx.y0; y < bx.y1; y++ {
					for _, c := range bx.cols {
						buf = append(buf, emu.mem.Read(0x4000+off(y, c)))
					}
				}
				h := fmt.Sprintf("%x", md5.Sum(buf))[:8]
				if prevH[bi] != "" && h != prevH[bi] {
					diff[bi]++
				}
				prevH[bi] = h
				if bx.name == "whl8L" && (loopHits == 5 || loopHits == 8 || loopHits == 9) {
					fmt.Printf("BOX f%d wph=%d bytes=% x\n", loopHits, emu.mem.Read(syms["wph"]), buf)
				}
				if bx.name == "whl8L" || bx.name == "whl6c" {
					fmt.Printf("f%02d %s h=%s wph=%d row0=% x\n", loopHits, bx.name, h, emu.mem.Read(syms["wph"]), buf[:3])
				}
			}
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
	for bi, bx := range boxes {
		fmt.Printf("WHFRAMES %-6s diff=%d/24\n", bx.name, diff[bi])
	}
}
