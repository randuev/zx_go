package main

// loony_ride_test.go — LOONY=1: minimal clean ride. Tape-block load like the
// budget/plus2 tests, then plain runOneFrameHeadless (ExecuteFrame — the ONLY
// rig that delivers IM2 IRQs on classic +2; ZX_GO_STEP_FRAME starves INTA).
// Print t/tx/bbk/fcnt every 20 frames; diff the displayed screen each frame
// via the LIVE $4000 window (bank flips land there on bit3) — 16 PNG snaps.
// No step-mode census, no PC parking. Proves/disproves animation on its own.
import (
	"fmt"
	"image"
	"image/color"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyRide(t *testing.T) {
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
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	// integrity right after load
	n0, fb := 0, -1
	for k := 0; k < len(coreData) && k < 0x1000; k++ {
		if emu.mem.Read(coreAddr+uint16(k)) != coreData[k] {
			n0++
			if fb < 0 {
				fb = int(coreAddr) + k
			}
		}
	}
	fmt.Printf("ride: coreAddr=$%04X len=%d integrity=%d first=$%04X\n", coreAddr, len(coreData), n0, fb)

	// FULL write ring: EVERY write during frames 20..27 (any bank), with frame.
	ring := make([][4]uint16, 0, 65536)
	ringFr := make([]int, 0, 65536)
	rec := false
	curFr := 0
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		pc := emu.cpu.PC
		// KILL-SHOT: every write into bank2 code-low (<$0400 = $8000-$83FF) ANY frame.
		if bank == 2 && addr < 0x0400 {
			var ob [6]byte
			for k := 0; k < 6; k++ {
				ob[k] = emu.mem.Read(pc + uint16(k))
			}
			s0 := emu.cpu.SP
			stk := fmt.Sprintf("%02X %02X %02X %02X %02X %02X",
				emu.mem.Read(s0), emu.mem.Read(s0+1), emu.mem.Read(s0+2),
				emu.mem.Read(s0+3), emu.mem.Read(s0+4), emu.mem.Read(s0+5))
			fmt.Printf("KILL f=%d off=$%04X val=$%02X pc=$%04X sp=$%04X hl=$%04X de=$%04X ix=$%04X bc=%02X%02X stk=%s bytes=%02X %02X %02X %02X %02X %02X\n",
				curFr, addr, val, pc, s0, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.IX,
				emu.cpu.B, emu.cpu.C, stk,
				ob[0], ob[1], ob[2], ob[3], ob[4], ob[5])
		}
		if !rec {
			return
		}
		if len(ring) < cap(ring) {
			pc := emu.cpu.PC
			ring = append(ring, [4]uint16{uint16(bank), addr, uint16(val), pc})
			if addr == syms["t"] && curFr >= 24 {
				fmt.Printf("TW f=%d val=%d pc=$%04X\n", curFr, val, emu.cpu.PC)
			}
			if addr == syms["tx"] && curFr >= 24 {
				fmt.Printf("TXW f=%d val=%d pc=$%04X\n", curFr, val, emu.cpu.PC)
			}
			if curFr == 25 && bank == 2 && addr < 0x2000 {
				var ob [6]byte
				for k := 0; k < 6; k++ {
					ob[k] = emu.mem.Read(pc + uint16(k))
				}
				fmt.Printf("W25 b=%d off=$%04X val=$%02X pc=$%04X sp=$%04X bytes=%02X %02X %02X %02X %02X %02X\n",
					bank, addr, val, pc, emu.cpu.SP, ob[0], ob[1], ob[2], ob[3], ob[4], ob[5])
			}
			ringFr = append(ringFr, curFr)
		}
	})
	defer emu.mem.SetRAMWriteHook(nil)
	txSym, tSym := syms["tx"], syms["t"]
	fcntSym, bbkSym := syms["fcnt"], syms["bbk"]
	os.RemoveAll("/tmp/loony_frames")
	os.MkdirAll("/tmp/loony_frames", 0o755)
	var prevBuf []byte
	var prevT byte
	streak, maxStreak := 0, 0
	captured := 0
	for fr := 0; fr < 400; fr++ {
		curFr = fr
		if fr == 20 {
			rec = true
		}
		if fr == 28 {
			rec = false
			f, _ := os.Create("/tmp/loony_ring.txt")
			for k := range ring {
				fmt.Fprintf(f, "f=%d bank=%d off=$%04X val=$%02X pc=$%04X\n",
					ringFr[k], ring[k][0], ring[k][1], ring[k][2], ring[k][3])
			}
			f.Close()
			fmt.Printf("RING total=%d (code-range hits below)\n", len(ring))
			for k := range ring {
				b, off, pc := int(ring[k][0]), ring[k][1], ring[k][3]
				if (b == 2 && off < 0x1000) || (b >= 5 && off >= 0x0FA0 && off <= 0x1100) || (pc >= 0x8000 && pc < 0x8C00 && b == 2) {
					fmt.Printf("RING f=%d bank=%d off=$%04X val=$%02X pc=$%04X\n",
						ringFr[k], b, off, ring[k][2], pc)
				}
			}
		}
		if fr == 30 {
			hist := map[uint16]int{}
			emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
				hist[emu.cpu.PC]++
			})
			runOneFrameHeadless(emu, roms.ModelPlus2)
			emu.mem.SetRAMWriteHook(nil)
			fmt.Printf("HIST fr=30 writes-with-pc top:\n")
			type kv struct {
				k uint16
				v int
			}
			arr := make([]kv, 0, len(hist))
			for k, v := range hist {
				arr = append(arr, kv{k, v})
			}
			for i := 0; i < len(arr); i++ {
				for j := i + 1; j < len(arr); j++ {
					if arr[j].v > arr[i].v {
						arr[i], arr[j] = arr[j], arr[i]
					}
				}
			}
			for n := 0; n < 12 && n < len(arr); n++ {
				var ob [4]byte
				for k := 0; k < 4; k++ {
					ob[k] = emu.mem.Read(arr[n].k + uint16(k))
				}
				fmt.Printf("  pc=$%04X n=%6d op=%02X %02X %02X %02X\n", arr[n].k, arr[n].v, ob[0], ob[1], ob[2], ob[3])
			}
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.PC == syms["loop"] || (emu.cpu.Halted && fr > 25) || (fr < 30 && fr >= 26) {
			fmt.Printf("L fr=%3d pc=$%04X t=%d tx=%d fcnt=%d halted=%v sp=$%04X\n", fr, emu.cpu.PC, emu.mem.Read(tSym), emu.mem.Read(txSym), emu.mem.Read(fcntSym), emu.cpu.Halted, emu.cpu.SP)
		}
		buf := make([]byte, 6144)
		lit := 0
		for k := range buf {
			y := k / 32
			c := k % 32
			buf[k] = emu.mem.Read(uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c))
			if buf[k] != 0 {
				lit++
			}
		}
		d := -1
		if prevBuf != nil {
			d = 0
			for k := range buf {
				if buf[k] != prevBuf[k] {
					d++
				}
			}
			// v14.12 LAW: static display is only a FAULT when the game
			// clock is also frozen (t unchanged). Paint overrun (~100kT)
			// legitimately repeats one bitmap across extra vsyncs; park
			// samples alias the diff; ghost stamps used to fake movement
			// here and mask real cadence (v14.12 post-mortem).
			tNow := emu.mem.Read(tSym)
			if d == 0 && tNow == prevT {
				streak++
				if streak > maxStreak {
					maxStreak = streak
				}
			} else {
				streak = 0
			}
			prevT = tNow
		}
		prevBuf = buf
		if fr < 48 {
			atStamp := 0
			if emu.cpu.PC == syms["stamp"] {
				atStamp = 1
			}
			b8000, b4000, bc000 := -9, -9, -9
			type bankAter interface{ BankAt(uint16) int }
			if ba, ok := interface{}(emu.mem).(bankAter); ok {
				b8000 = ba.BankAt(0x8000)
				b4000 = ba.BankAt(0x4000)
				bc000 = ba.BankAt(0xC000)
			}
			fmt.Printf("TTL fr=%d b=%02X %02X %02X %02X %02X %02X %02X %02X %02X t=%d tx=%d ttli=%d pc=%04X stamp=%d banks=$4000:%d $8000:%d $C000:%d\n",
				fr, emu.mem.Read(0x82FB), emu.mem.Read(0x82FC), emu.mem.Read(0x82FD),
				emu.mem.Read(0x82FE), emu.mem.Read(0x82FF), emu.mem.Read(0x8300),
				emu.mem.Read(0x8301), emu.mem.Read(0x8302), emu.mem.Read(0x8303),
				emu.mem.Read(tSym), emu.mem.Read(txSym), emu.mem.Read(syms["ttli"]),
				emu.cpu.PC, atStamp, b4000, b8000, bc000)
		}
		if fr%50 == 0 {
			fmt.Printf("RIDE fr=%3d pc=$%04X halted=%v t=%d tx=%d fcnt=%d bbk=%d scrDiff=%d\n",
				fr, emu.cpu.PC, emu.cpu.Halted, emu.mem.Read(tSym), emu.mem.Read(txSym),
				emu.mem.Read(fcntSym), emu.mem.Read(bbkSym)&7, lit)
		}
		if d != 0 || captured == 0 {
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
			name := fmt.Sprintf("/tmp/loony_frames/r%03d.png", captured)
			if err := savePNGAtomic(name, img); err != nil {
				t.Log(err)
			}
			captured++
		}
	}
	fmt.Printf("ride: captured=%d maxStreak=%d PC=$%04X\n", captured, maxStreak, emu.cpu.PC)
	if maxStreak >= 8 {
		t.Errorf("RIDE FROZEN: scratch unchanged %d consecutive frames", maxStreak)
	} else {
		fmt.Printf("RIDE VERDICT: ANIMATING — max identical streak=%d\n", maxStreak)
	}
}
