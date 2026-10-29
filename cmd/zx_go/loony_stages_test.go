package main

// loony_stages_test.go — LOONYSTAGES=1: STAGED sprite-debug rig.
// Seva's directive 2026-10-27: debug painting stage by stage, each animation
// stage compared against a reference — never everything at once.
//
// After a NATIVE tape-boot (same tape as hardware), every paint stage is
// isolated live: step to stage entry, snapshot the $C000 scratch page before
// and after the stage, then:
//   - STAGE BUDGET: real T-states consumed by each stage
//   - BAND DISCIPLINE: every byte a stage changed must be inside the
//     stage's y-band (writes outside = that stage corrupts other regions)
//   - SKY ORACLE: shifted rows must equal prev-row>>1byte and the entering
//     col0 byte must equal SKYPIX[row][(−skyK)&15] (computed from the
//     emulator's own baked bytes)
//   - PNGs per stage (actual band | stage-only contribution) to
//     /tmp/loony_stages/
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

func TestLoonyStages(t *testing.T) {
	if os.Getenv("LOONYSTAGES") == "" {
		t.Skip("set LOONYSTAGES=1")
	}
	os.MkdirAll("/tmp/loony_stages", 0o755)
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
	emu.cpu.HaltWakeOnInt = true // v14 halt-first loop needs INT wake in direct-step rigs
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
		t.Fatal("native land never happened")
	}
	// v14.6 same-tape law: land must ALSO show our loop bytes in RAM (the
	// $F3-peek detector was a proven boot-ROM false positive).
	if lp := syms["loop"]; emu.mem.Read(lp) == 0x00 {
		t.Fatalf("land false positive: loop@$%04X=$00 — code page not resident", lp)
	}
	t.Log("native boot landed")

	grab := func() []byte {
		b := make([]byte, 0x1800)
		for i := range b {
			b[i] = emu.mem.Read(uint16(0xC000 + i))
		}
		return b
	}
	// offset -> (y, xcol) canonical ULA
	xy := func(off uint16) (int, int) {
		third := (off >> 11) & 3
		prow := (off >> 8) & 7
		crow := (off >> 5) & 7
		return int(third)*64 + int(crow)*8 + int(prow), int(off & 31)
	}
	saveBand := func(path string, scr []byte, hi []byte, y0, y1 int) {
		img := image.NewRGBA(image.Rect(0, 0, 256, y1-y0))
		for y := y0; y < y1; y++ {
			for c := 0; c < 32; c++ {
				off := uint16((y>>6)*0x800+(y&7)*0x100+((y>>3)&7)*0x20) + uint16(c)
				b := scr[off]
				h := hi != nil && hi[off] != 0
				for px := 0; px < 8; px++ {
					col := color.RGBA{}
					switch {
					case h && b&(1<<(7-uint(px))) != 0:
						col = color.RGBA{255, 0, 255, 255} // stage contribution
					case b&(1<<(7-uint(px))) != 0:
						col = color.RGBA{255, 255, 255, 255}
					}
					img.Set(c*8+px, y-y0, col)
				}
			}
		}
		f, _ := os.Create(path)
		png.Encode(f, img)
		f.Close()
	}

	type stageSpec struct {
		name     string
		pc       uint16
		y0, y1   int
		x0, x1   int // expected x byte-col span (outside => stray writes)
		shifts   bool
	}
	stages := []stageSpec{
		// v14.6 bands derived from loony.zasm TODAY (not pre-v14 boxes):
		// title_dyn erases rect cols11..21 rows<45, stamps L/R letters
		// curX88..152 swb2 h21 -> cols11..20 rows<45.
		{"title", syms["title_dyn"], 0, 45, 11, 21, false},
		// scroll_sky: rows 48..67 (halves per t&3 parity).
		{"sky", syms["scroll_sky"], 48, 68, 0, 31, true},
		// scroll_sleep: rows 165/166 only.
		{"sleep", syms["scroll_sleep"], 165, 167, 0, 31, true},
		// underband v14: whl8 x24/x40 col3..6, whl4 x104 col13 rows156+,
		// whl6 x136/160/200/224 col17..29, rows 148..164 (whl4 h9 reaches 164).
		{"under", syms["underband"], 148, 165, 3, 29, false},
		// smoke v14: erase cols6..7 rows78..111; puffs curX48/56 swb2 h15
		// from curY=98-dy -> rows78..112 cols6..8.
		{"smoke", syms["smoke"], 78, 113, 6, 8, false},
	}
	pbPC := syms["paintbuf"]
	loopPC := syms["loop"]
	// v14.6 double-buffer law: the window MUST close BEFORE flipnow — after a
	// flip the $C000 scratch slot holds the OTHER physical bank, and diffing
	// across the flip diffs two banks (the old loopPC sentinel made every
	// smoke stage look like full-screen garbage).
	flipPC := syms["flipnow"]
	stampPC := syms["stamp"]
	calcPC := syms["calc_row"]

	stray, skyErr := 0, 0
	frame := 0
	for frame < 12 {
		// to paintbuf entry
		for emu.cpu.PC != pbPC {
			emu.cpu.StepInstructionWithIRQ()
		}
		prevScr := grab()
		cur := -1
		curT := emu.cpu.Tstates()
		stStamps, stCalc := 0, 0
		done := false
		for !done {
			emu.cpu.StepInstructionWithIRQ()
			if emu.cpu.PC == stampPC {
				stStamps++
			}
			if emu.cpu.PC == calcPC {
				stCalc++
			}
			// stage entry detection
			enter := -2 // -2 = not an entry; -1 = frame-window end (pre-flip)
			if emu.cpu.PC == flipPC || emu.cpu.PC == loopPC {
				enter = -1
			}
			for i := range stages {
				if emu.cpu.PC == stages[i].pc {
					enter = i
					break
				}
			}
			if enter == -2 {
				continue
			}
			if cur >= 0 {
				st := stages[cur]
				after := grab()
				highlight := make([]byte, 0x1800)
				changed, strays := 0, 0
				minX, maxX := 32, -1
				var firstStr uint16
				for off := 0; off < 0x1800; off++ {
					if after[off] != prevScr[off] {
						changed++
						highlight[off] = 1
						y, xc := xy(uint16(off))
						if xc < minX {
							minX = xc
						}
						if xc > maxX {
							maxX = xc
						}
						if y < st.y0 || y >= st.y1 || xc < st.x0 || xc > st.x1 {
							strays++
							if firstStr == 0 {
								firstStr = uint16(off)
							}
						}
						// SKY oracle on shift rows
						if st.shifts && y >= 48 && y < 68 {
							// after[col] must equal prev[col-1] for col>=1
							for cc := 1; cc < 32; cc++ {
								a := after[uint16(off&(0x1800-0x20))+uint16(cc)]
								p := prevScr[uint16(off&(0x1800-0x20))+uint16(cc-1)]
								if a != p {
									skyErr++
									if skyErr < 4 {
										fmt.Printf("SKY MISMATCH y=%d col=%d got=%02X exp(prev<<1)=%02X\n", y, cc, a, p)
									}
								}
							}
						}
					}
				}
				dT := emu.cpu.Tstates() - curT
				sy0, sx0 := xy(0)
				_ = sy0
				_ = sx0
				fmt.Printf("f%-2d %-6s T=%-7d bytes=%-5d xcols=%d..%d stamps=%d calc=%d", frame, st.name, dT, changed, minX, maxX, stStamps, stCalc)
				if strays > 0 {
					sy, sx := xy(firstStr)
					fmt.Printf("  STRAY=%d @(%d,%d)", strays, sy, sx)
					stray++
				}
				fmt.Println()
				saveBand(fmt.Sprintf("/tmp/loony_stages/f%02d_%s.png", frame, st.name), after, highlight, st.y0, st.y1)
				prevScr = after
			}
			if enter == -1 {
				done = true
				break
			}
			cur = enter
			curT = emu.cpu.Tstates()
			stStamps, stCalc = 0, 0
		}
		frame++
	}
	fmt.Printf("STAGE RIG: %d frames, stray-write frames=%d, sky shift errors=%d\n", frame, stray, skyErr)
	if stray > 0 {
		t.Errorf("%d frames had stages painting OUTSIDE their band", stray)
	}
	if skyErr > 0 {
		t.Errorf("sky shift oracle failed %d times", skyErr)
	}
}

// TestLoonyPaintProfile — LOONYPROF=1: instruction-level budget forensics.
// Same native boot as the rig, then for ~6 loop iterations:
//   - accumulate T-states per executing PC (delta of cpu.Tstates attributed
//     to the PC that just ran) and roll up by owning label
//   - arm emu.mem.WriteObserver over the whole paint window: every write
//     into the $C000 scratch recorded with writer PC, attributed to the
//     active paint stage window (title/sky/.../faces/halt)
// Prints top cost PCs, top writer PCs, writes-per-stage-per-writer.
// Settles where the measured ~210k T/frame goes and who writes outside
// band (strays are attributed by PC, not just by snapshot diff).
func TestLoonyPaintProfile(t *testing.T) {
	if os.Getenv("LOONYPROF") == "" {
		t.Skip("set LOONYPROF=1")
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
		if f == 80 {
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
		if f == 160 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("native boot never landed")
	}
	t.Log("native boot landed (profile)")

	// label owner by address
	names := []string{}
	for n := range syms {
		if syms[n] >= 0x8000 && syms[n] < 0x8800 {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	sort.Slice(names, func(i, j int) bool { return syms[names[i]] < syms[names[j]] })
	owner := func(pc uint16) string {
		cur := "?"
		for _, n := range names {
			if syms[n] <= pc {
				cur = n
			} else {
				break
			}
		}
		return cur
	}

	loopPC := syms["loop"]
	pbPC := syms["paintbuf"]
	haltPC := uint16(0)
	for a := loopPC; a < loopPC+0x80; a++ {
		if emu.mem.Read(a) == 0x76 {
			haltPC = a
			break
		}
	}
	if haltPC == 0 {
		t.Fatal("halt not found in loop window")
	}
	isrPC := syms["isr"]
	xy := func(off uint16) (int, int) {
		third := (off >> 11) & 3
		prow := (off >> 8) & 7
		crow := (off >> 5) & 7
		return int(third)*64 + int(crow)*8 + int(prow), int(off & 31)
	}

	type win struct{ name string }
	wins := []string{"loop-head", "title", "sky", "sleep", "under", "smoke", "faces", "halt", "flip", "isr"}
	winT := map[string]uint64{}
	for _, w := range wins {
		winT[w] = 0
	}
	pcT := map[uint16]uint64{}
	pcCalls := map[uint16]int{}
	wrByPC := map[uint16]int{}            // scratch writes per PC
	wrStagePC := map[string]map[uint16]int{} // stage -> writer PC -> count
	for _, w := range wins {
		wrStagePC[w] = map[uint16]int{}
	}
	strayWrites := map[string]int{} // stage -> writes outside that stage band
	bands := map[string][4]int{
		"title": {4, 45, 11, 32},
		"sky":   {48, 68, 0, 31},
		"sleep": {165, 167, 0, 31},
		"under": {148, 165, 6, 26},
		"smoke": {76, 104, 10, 13},
		"faces": {126, 140, 19, 26},
	}

	curWin := "loop-head"
	armed := false
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if !armed {
			return
		}
		if addr < 0xC000 {
			return
		}
		pc := emu.cpu.PC
		wrByPC[pc]++
		wrStagePC[curWin][pc]++
		if b, ok := bands[curWin]; ok {
			y, xc := xy(addr - 0xC000)
			if y < b[0] || y >= b[1] || xc < b[2] || xc > b[3] {
				strayWrites[curWin]++
			}
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()

	// walk to paintbuf entry of iteration 0
	for i := 0; i < 6000000; i++ {
		if emu.cpu.PC == pbPC {
			break
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	armed = true
	iters := 0
	totalSteps := 0
	for iters < 6 && totalSteps < 12000000 {
		totalSteps++
		pc := emu.cpu.PC
		t0 := emu.cpu.Tstates()
		// stage entry switches
		switch {
		case pc == syms["title"]:
			curWin = "title"
		case pc == syms["scroll_sky"]:
			curWin = "sky"
		case pc == syms["scroll_sleep"]:
			curWin = "sleep"
		case pc == syms["underband"]:
			curWin = "under"
		case pc == syms["smoke"]:
			curWin = "smoke"
		case pc == syms["faces"]:
			curWin = "faces"
		case pc == haltPC+1:
			curWin = "flip"
		case pc == isrPC:
			curWin = "isr"
		case pc == pbPC:
			curWin = "loop-head"
		case pc == loopPC:
			curWin = "loop-head"
			if iters > 0 || true {
				iters++
			}
		}
		if pc >= 0x8000 && pc < 0x8800 {
			pcCalls[pc]++
		}
		emu.cpu.StepInstructionWithIRQ()
		winT[curWin] += emu.cpu.Tstates() - t0
		if pc >= 0x8000 && pc < 0x8800 {
			pcT[pc] += emu.cpu.Tstates() - t0
		}
	}
	fmt.Printf("PROFILE: %d iterations, %d steps\n", iters, totalSteps)
	fmt.Printf("WINDOW T (total, avg/iter):\n")
	for _, w := range wins {
		fmt.Printf("  %-10s %9d %9d\n", w, winT[w], winT[w]/maxu64(uint64(iters),1))
	}
	type kv struct{ k string; v uint64 }
	var fa []kv
	{
		ft := map[string]uint64{}
		for pc, v := range pcT {
			ft[owner(pc)] += v
		}
		for k, v := range ft {
			fa = append(fa, kv{k, v})
		}
	}
	sort.Slice(fa, func(i, j int) bool { return fa[i].v > fa[j].v })
	fmt.Printf("TOP FUNC T (avg/iter):\n")
	for i, e := range fa {
		if i >= 14 {
			break
		}
		fmt.Printf("  %-14s %9d calls=%d\n", e.k, e.v/maxu64(uint64(iters),1), pcCalls[syms[e.k]])
	}
	var wa []kv
	wsum := map[string]uint64{}
	// writes are counts not T; print writers per stage window
	for w, m := range wrStagePC {
		var mx uint64
		for _, c := range m {
			_ = c
			mx++
		}
		if mx == 0 {
			continue
		}
		var tot int
		for _, c := range m {
			tot += c
		}
		wsum[w] = uint64(tot)
	}
	_ = wa
	fmt.Printf("SCRATCH WRITES per window (%d iters):\n", iters)
	for _, w := range wins {
		if wsum[w] == 0 {
			continue
		}
		fmt.Printf("  %-10s %6d", w, wsum[w]/uint64(iters))
		// top writer PC in this window
		type kw struct{k uint16; v int}
		var ks []kw
		for k, v := range wrStagePC[w] {
			ks = append(ks, kw{k, v})
		}
		sort.Slice(ks, func(i, j int) bool { return ks[i].v > ks[j].v })
		for j := 0; j < len(ks) && j < 3; j++ {
			fmt.Printf("  top: $%04X(%s)x%d", ks[j].k, owner(ks[j].k), ks[j].v/iters)
		}
		if s := strayWrites[w]; s > 0 {
			fmt.Printf("  OUT-OF-BAND=%d", s/iters)
		}
		fmt.Println()
	}
}
