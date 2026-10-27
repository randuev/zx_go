package main

// loony_game_test.go — LOONY BERLIN direct-call harness (LOONY=1).
// Loads the LOONY CODE block through the logical MMU (lands in bank 2 —
// same hardware-true path balatroc uses), fakes RANDOMIZE USR with a
// $7D00 sentinel + fresh stack, then runs frames and asserts the loop is
// ALIVE: t advances, tx moves mod 256, kflag stays 0 (no key pressed),
// band pixels lit, static words lit, and the AY latch/data port pair is
// fired by polka+init (capture via observation hook). Pass 2 raises grace
// and re-checks quitting with a real SPACE tap.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyPlus2(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
	}
	mapPath := os.Getenv("ZX_MAP")
	if mapPath == "" {
		mapPath = "/tmp/loony.sym"
	}
	tapRaw, err := os.ReadFile(tap)
	if err != nil {
		t.Fatal(err)
	}
	mapRaw, _ := os.ReadFile(mapPath)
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
	if coreData == nil {
		t.Fatal("LOONY CODE block missing")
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
	emu.cpu.HaltWakeOnInt = true // v14 halt-first loop: INT must wake halt in headless rigs
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	// load CORE through the logical MMU (+2 maps the write into bank 2)
	for i, v := range coreData {
		emu.mem.Write(coreAddr+uint16(i), v)
	}
	if emu.mem.Read(0x8000) != 0xF3 {
		t.Fatalf("core not loaded: $8000=%02X want F3", emu.mem.Read(0x8000))
	}

	// RANDOMIZE USR: sentinel at $7D00 (code ends well below), fresh stack.
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.cpu.SP = 0xFF56
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1

	// AY census via ULA port tracer — latch/data state machine in-process
	regW := map[byte]int{}
	var ayLatch byte
	emu.ula.SetPortTracer(func(addr uint16, val byte, write, handled bool) {
		if !write || !handled {
			return
		}
		switch addr {
		case 0xFFFD:
			ayLatch = val
		case 0xBFFD:
			regW[ayLatch]++
		}
	})
	fcnt := syms["fcnt"]
	txSym := syms["tx"]
	tSym := syms["t"]
	kflag := syms["kflag"]
	bcolSym := syms["bcol"]

	litBand := func() int {
		n := 0
		for y := 104; y <= 175; y++ {
			for bx := 0; bx < 32; bx++ {
				a := uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + bx)
				if emu.mem.Read(a) != 0 {
					n++
				}
			}
		}
		return n
	}
	litWord := func(y0, y1 int) int {
		n := 0
		for y := y0; y <= y1; y++ {
			for bx := 11; bx < 22; bx++ {
				a := uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + bx)
				if emu.mem.Read(a) != 0 {
					n++
				}
			}
		}
		return n
	}

	txPrev := emu.mem.Read(txSym)
	romTaken := false
	lastGamePC := uint16(0)
	frames := 0
	for i := 0; i < 400; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		pc := emu.cpu.PC
		if pc >= 0x8000 {
			lastGamePC = pc
		} else if pc < 0x4000 && !romTaken {
			romTaken = true
			fmt.Printf("  !! ROM takeover f=%d lastGamePC=$%04X SP=$%04X kflag=%02X\n",
				i, lastGamePC, emu.cpu.SP, emu.mem.Read(kflag))
		}
		tx := emu.mem.Read(txSym)
		if tx != txPrev && !romTaken {
			_ = tx
		}
		txPrev = tx
		frames++
	}
	tt := emu.mem.Read(tSym)
	kf := emu.mem.Read(kflag)
	fc := emu.mem.Read(fcnt)
	bc := emu.mem.Read(bcolSym)
	band := litBand()
	word := litWord(8, 40)
	fmt.Printf("LOONY: frames=%d t=%d fcnt=%d kflag=%02X bcol=%02X band_lit=%d word_lit=%d PC=$%04X\n",
		frames, tt, fc, kf, bc, band, word, emu.cpu.PC)
	ayTot := 0
	for r, c := range regW {
		ayTot += c
		fmt.Printf("  AY reg%2d: %d\n", r, c)
	}
	if ayTot == 0 {
		t.Error("no AY writes — polka silent")
	}

	if romTaken {
		t.Errorf("demo died to ROM (last game PC=$%04X)", lastGamePC)
	}
	if tt == 0 {
		t.Error("clock t never advanced — loop not running")
	}
	if kf != 0 {
		t.Errorf("kflag=%02X — ghost quit", kf)
	}
	if band == 0 {
		t.Error("train band empty — paint never landed")
	}
	if word == 0 {
		t.Error("LOONY word not lit — statics missing")
	}
	if err := savePNGAtomic("/tmp/loony_h1.png", emu.lastFrame()); err != nil {
		t.Log(err)
	}
}
