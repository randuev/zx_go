package main

// loony_vs_test.go — LOONY=1: diff designed paint grid vs displayed bank.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyVs(t *testing.T) {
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
	for i := 0; i < 2000000 && emu.cpu.PC != loopPC; i++ {
		emu.cpu.StepInstructionWithIRQ()
	}
	// one full pass
	for i := 0; i < 2000000; i++ {
		emu.cpu.StepInstructionWithIRQ()
		if emu.cpu.PC == loopPC {
			break
		}
	}
	tv := int(emu.mem.Read(syms["t"]))
	tx := int(emu.mem.Read(syms["tx"]))
	yb := int(emu.mem.Read(syms["yb"]))
	bm := int(emu.mem.Read(syms["blinkm"]))
	fmt.Printf("frame t=%d tx=%d yb=%d blinkm=%d bbuf=%d\n", tv, tx, yb, bm, emu.mem.Read(syms["bbuf"]))
	// designed: sprite names loaded from RAM offsets
	calcRow := func(y int) int { return 0x4000 + ((y&7)<<8) + ((y&0x38)<<2) + ((y&0xC0)>>3)*0x100/8*8 + ((y&0x38)>>3)*32 }
	// watch: third term ((y&0xC0)>>3)*0x800? recheck: (y&0xC0)>>3 = for y164: 0x80>>3=0x10 -> *0x800?? NO: it was rrca3 of y&0xC0 added to H => value*0x100. y&0xC0=0x80 rrca3=0x10 => +0x1000.
	calcRow = func(y int) int {
		h := 0x40 + (y&7) + (((y & 0xC0)) >> 3)
		l := ((y & 0x38) >> 3) * 32
		return h<<8 | l
	}
	designed := map[int]map[int]bool{}
	sprW := map[string]int{"PUFF0": 15, "PUFF1": 15, "PUFF2": 15, "PUFF3": 15, "LOCOPIX": 96, "CARPIX": 80, "WHL8_0": 17, "WHL6_0": 13, "WHL4": 9, "FACE_DOG": 16, "FACE_CAT": 16, "FACE_BEAR": 16, "WORDBERLIN": 64, "WORDLOONY": 88}
	_ = sprW
	for y := 0; y < 192; y++ {
		designed[y] = map[int]bool{}
	}
	stamp := func(name string, x, y, wb, h int) {
		w := map[string]int{"PUFF0": 15, "PUFF1": 15, "PUFF2": 15, "PUFF3": 15, "LOCOPIX": 96, "CARPIX": 80, "WHL8_0": 17, "WHL6_0": 13, "WHL4": 9, "FACE_DOG": 16, "FACE_CAT": 16, "FACE_BEAR": 16, "WORDBERLIN": 64, "WORDLOONY": 88}[name]
		_ = w
		x %= 256
		rot := x & 7
		bx := x >> 3
		var prev byte
		for r := 0; r < h; r++ {
			base := calcRow(y + r)
			for k := 0; k < wb; k++ {
				c := emu.mem.Read(syms[name]+uint16(r*wb+k))
				dcol := (bx + k) % 32
				addr := base&0xE000 | 0
				_ = addr
				offB := base - 0x4000 + dcol
				if rot == 0 {
					if c != 0 {
						designed[(offB)>>8][offB&0xFF] = true
					}
				} else {
					if prev&0x0F != 0 || c&0xF0 != 0 {
						designed[(offB)>>8][offB&0xFF] = true
					}
				}
				prev = c
			}
		}
	}
	fx := (tx + 35) % 256
	tab := [][2]int{{0, 0}, {5, 12}, {10, 24}}
	for si := 0; si < 3; si++ {
		pf := ((tv >> 3) + si) & 3
		name := fmt.Sprintf("PUFF%d", pf)
		stamp(name, fx+tab[si][0], yb+96-tab[si][1], 2, 15)
	}
	stamp("LOCOPIX", tx, yb+112, 12, 52)
	stamp("WHL8_0", tx+14, 148, 3, 17)
	stamp("WHL8_0", tx+38, 148, 3, 17)
	stamp("WHL4", tx+80, 156, 2, 9)
	stamp("CARPIX", tx+100, yb+116, 10, 48)
	stamp("WHL6_0", tx+112, 152, 2, 13)
	stamp("WHL6_0", tx+148, 152, 2, 13)
	dn := []string{"FACE_DOG", "FACE_CAT", "FACE_BEAR"}
	for i := 0; i < 3; i++ {
		nm := dn[i]
		if bm&(1<<(i+1)) != 0 {
			nm += "B"
		}
		stamp(nm, tx+108+i*20, yb+126, 2, 14)
	}
	stamp("CARPIX", tx+180, yb+116, 10, 48)
	stamp("WHL6_0", tx+192, 152, 2, 13)
	stamp("WHL6_0", tx+228, 152, 2, 13)
	for y := 0; y < 192; y++ {
		base := calcRow(y)
		if y == 164 {
			for c := 0; c < 32; c++ {
				designed[(base-0x4000+c)>>8][(base-0x4000+c)&0xFF] = true
			}
		}
		if y == 165 || y == 166 {
			for c := 0; c < 32; c += 4 {
				designed[(base-0x4000+c)>>8][(base-0x4000+c)&0xFF] = true
			}
		}
	}
	// BERLIN static (both banks init)
	stamp("WORDBERLIN", 96, 172, 8, 14)
	// actual displayed bank bytes: $4000-space offsets
	stray := 0
	missing := 0
	for y := 0; y < 192; y++ {
		for c := 0; c < 32; c++ {
			a := uint16(0x4000 + ((y&7)<<8) + ((y&0x38)<<2) + ((y&0xC0)>>3)*0x800 + ((y&0x38)>>3)*32 + c)
			// canonical calc_row in $4000 space
			aa := uint16(calcRow(y)) + uint16(c)
			_ = a
			b := emu.mem.Read(aa)
			o := int(aa) - 0x4000
			des := designed[o>>8][o&0xFF]
			if b != 0 && !des {
				stray++
				if stray < 24 {
					fmt.Printf("STRAY off=$%04X y=%d c=%d val=$%02X\n", o, y, c, b)
				}
			}
			if b == 0 && des {
				missing++
			}
		}
	}
	fmt.Printf("STRAY=%d MISSING=%d\n", stray, missing)
}
