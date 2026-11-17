package main

// snow_v5_aytrace — boots a snow tap via the proven direct-load rig,
// installs port-trace hooks with installTraceHooks, runs frames, closes
// so the jsonl flushes. Diffs AY $FFFD/$BFFD register streams between
// tap generations WITHOUT the flaky CLI tape trap.
// Run: SNOW_TAP=x.tap SNOWAY=/tmp/out.jsonl go test -run TestSnowAYTrace -count=1 -v

import (
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
	"github.com/conorarmstrong/zx_go/pkg/trace"
)

func TestSnowAYTrace(t *testing.T) {
	prev := cliFlagsActive
	nf := cliFlags{}
	if prev != nil {
		nf = *prev
	}
	nf.noSound = true
	nf.traceChannels = trace.Channels{Ports: true}
	nf.traceOutput = os.Getenv("SNOWAY")
	if nf.traceOutput == "" {
		t.Fatal("SNOWAY env required")
	}
	os.Remove(nf.traceOutput)
	cliFlagsActive = &nf
	defer func() { cliFlagsActive = prev }()

	raw, err := os.ReadFile(os.Getenv("SNOW_TAP"))
	if err != nil {
		t.Fatal(err)
	}
	var code []byte
	off := 0
	for off+2 <= len(raw) {
		n := int(raw[off]) | int(raw[off+1])<<8
		off += 2
		p := raw[off : off+n]
		off += n
		if p[0] == 0xFF && n > 5000 {
			code = p[1 : n-1]
		}
	}
	if code == nil {
		t.Fatal("no CODE block")
	}
	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatal(err)
	}
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true
	em, closeFn := installTraceHooks(emu, &nf)
	if em == nil {
		t.Fatal("no trace emitter wired")
	}
	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	for i, v := range code {
		emu.mem.Write(uint16(0x8000+i), v)
	}
	emu.cpu.SP = 0xFF00
	emu.mem.Write(0xFEFF, 0x00)
	emu.mem.Write(0xFEFE, 0x00)
	emu.cpu.PC = 0x8000
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	// neutralise kfull (ghost-key stub): replace CALL with 3 NOPs — NOT a
	// RET (xor a/ret pops a stack the CALL never pushed -> pops rig-init
	// zeros -> PC=$0000 reboot after the first 16-loop poll; own bug).
	// SNOWSTUB=a => xor a (A=0,Z=1); =f => ld a,$FF (no-key,Z=0).
	for i := 0; i+5 < len(code); i++ {
		if code[i] == 0xCD && code[i+3] == 0xCA {
			if os.Getenv("SNOWSTUB") == "a" {
				emu.mem.Write(uint16(0x8000+i), 0xAF)
				emu.mem.Write(uint16(0x8000+i+1), 0x00)
				emu.mem.Write(uint16(0x8000+i+2), 0x00)
			} else {
				emu.mem.Write(uint16(0x8000+i), 0x3E)
				emu.mem.Write(uint16(0x8000+i+1), 0xFF)
				emu.mem.Write(uint16(0x8000+i+2), 0x00)
			}
			break
		}
	}
	hooksOn := os.Getenv("SNOWHOOKS") != "off"
	// RAM spy: strict window $8A20..$8A33 (dwtab+AY tables), no bank alias.
	spy := 0
	if !hooksOn { spy = 999 }
	emu.mem.WriteObserver = func(addr uint16, val byte, _ uint16) {
		if addr >= 0x8A20 && addr <= 0x8A33 && spy < 40 {
			t.Logf("RAMW $%04X=%02X pc=$%04X hl=%04X", addr, val, emu.cpu.PC, emu.cpu.HL())
			spy++
		}
	}
	defer func() { emu.mem.WriteObserver = nil }()
	retune := 0
	if !hooksOn { retune = 999 }
	emu.cpu.AddPreFetchHook("va", func(pc uint16) {
		if retune >= 12 {
			return
		}
		switch pc {
		case 0x82F6: // ld hl,vaTab  (DE must hold bucket here)
			t.Logf("VA-entry DE=%04X va[de]=%02X vb[de]=%02X np[de]=%02X", emu.cpu.DE(),
				emu.mem.Read(uint16(0x8A2C+int(emu.cpu.DE()&0xFF))),
				emu.mem.Read(uint16(0x8A30+int(emu.cpu.DE()&0xFF))),
				emu.mem.Read(uint16(0x8A28+int(emu.cpu.DE()&0xFF))))
			retune++
		case 0x82F9: // add hl,de after vaTab load
			t.Logf("VA-add hl=$%04X (hl)=%02X", emu.cpu.HL(), emu.mem.Read(emu.cpu.HL()))
		case 0x8416: // awr: out (c),a = AY latch
			t.Logf("LATCH reg=%d E=%02X hl=$%04X de=%04X", emu.cpu.A, emu.cpu.E, emu.cpu.HL(), emu.cpu.DE())
		case 0x82EB: // windwalk: ld e,(hl) for reg6
			t.Logf("WW-npfetch hl=$%04X de=%04X (hl)=%02X", emu.cpu.HL(), emu.cpu.DE(), emu.mem.Read(emu.cpu.HL()))
		case 0x82F5: // windwalk: ld e,(hl) for reg10
			t.Logf("WW-vafetch hl=$%04X de=%04X (hl)=%02X", emu.cpu.HL(), emu.cpu.DE(), emu.mem.Read(emu.cpu.HL()))
		}
	})
	romVisits := 0
	if !hooksOn { romVisits = 999 }
	var lastPC uint16
	emu.cpu.AddPreFetchHook("rom", func(pc uint16) {
		if pc >= 0x8000 {
			lastPC = pc
			return
		}
		if romVisits < 4 {
			stk := []uint16{}
			for k := 0; k < 8; k++ {
				lo := uint16(emu.cpu.SP) + uint16(2*k)
				stk = append(stk, uint16(emu.mem.Read(lo))|uint16(emu.mem.Read(lo+1))<<8)
			}
			t.Logf("CRASH pc=$%04X last=$%04X sp=$%04X stk=%X A=%02X F=%02X HL=%04X DE=%04X BC=%04X IX=%04X IY=%04X",
				pc, lastPC, emu.cpu.SP, stk, emu.cpu.A, emu.cpu.F, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC(), emu.cpu.IX, emu.cpu.IY)
		}
		romVisits++
	})
	t.Logf("post-load tables: % X", func() []byte { b := make([]byte, 12); for i := range b { b[i] = emu.mem.Read(uint16(0x8A28+i)) }; return b }())
	frames := 1500
	if v := os.Getenv("SNOWAYFRAMES"); v != "" {
		var n int
		for _, c := range v {
			if c >= '0' && c <= '9' {
				n = n*10 + int(c-'0')
			}
		}
		if n > 0 {
			frames = n
		}
	}
	for f := 0; f < frames; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	t.Logf("park tables $8A28: % X", func() []byte { b := make([]byte, 12); for i := range b { b[i] = emu.mem.Read(uint16(0x8A28+i)) }; return b }())
	t.Logf("wind=%02X wmag=%02X pc=$%04X", emu.mem.Read(0x8C93), emu.mem.Read(0x8C94), emu.cpu.PC)
	closeFn()
	t.Logf("closed trace, %d bytes", func() int64 { s, _ := os.Stat(nf.traceOutput); if s != nil { return s.Size() }; return 0 }())
}
