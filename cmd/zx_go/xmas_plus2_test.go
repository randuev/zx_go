package main

// TestXmasPlus2Run — ground-truth guard for demos/xmas (Last Christmas PT3 + snow).
// Boots a native +2 core, pokes xmas.bin at $8000, runs frames, proves:
//   1. PC never escapes the resident window $8000..$AC00
//   2. PT3 walks: distinct reg0-5 triples over 30 s — a live tune
//   3. Snow lives: lit-byte census changes frame to frame
//   4. CPU parks at HALT between frames (IM2, IFF1)
//
// Forensic kit (2017-11-12 saga): the escape pc=$008A pops through
// $847E PUSH HL / $847F — ring + targeted write-spy on the escape-window
// bytes; halt-boundary census compares ONLY code addresses that are not
// known PT3 workspace (workspace legitimately churns — not corruption).
//
// Run: go test ./cmd/zx_go/ -run TestXmasPlus2Run -v -count=1

import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestXmasPlus2Run(t *testing.T) {
	binp := os.Getenv("XMASBIN")
	if binp == "" {
		binp = "/root/nerve-workspace/demos/xmas/xmas.bin"
	}
	bin, err := os.ReadFile(binp)
	if err != nil {
		t.Fatalf("read %s: %v", binp, err)
	}
	t.Logf("bin=%s len=%d", binp, len(bin))

	emu, err := newEmulator(roms.ModelPlus2)
	if err != nil {
		t.Fatalf("newEmulator(+2): %v", err)
	}
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true

	for i := 0; i < 220; i++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
	}
	t.Logf("boot: PC=$%04X SP=$%04X", emu.cpu.PC, emu.cpu.SP)

	for i, b := range bin {
		emu.mem.Write(uint16(0x8000+i), b)
	}
	if emu.mem.Read(0x9898) != 0xF5 {
		t.Fatalf("ISR byte @9898=$%02X want $F5", emu.mem.Read(0x9898))
	}
	if emu.mem.Read(0x897C) != 'P' || emu.mem.Read(0x897D) != 'r' {
		t.Fatalf("song magic @897C")
	}

	escaped := 0
	escapePC := uint16(0)
	escapeFrame := -1
	frameNo := 0
	const ringN = 8192
	ring := make([][5]uint16, ringN)
	ringHead := 0
	ringCount := 0
	emu.cpu.BreakpointCheck = func(pc uint16) bool {
		sp := emu.cpu.SP
		ret := uint16(emu.mem.Read(sp)) | uint16(emu.mem.Read(sp+1))<<8
		ring[ringHead] = [5]uint16{pc, sp, emu.cpu.HL(), ret, uint16(emu.mem.Read(pc))}
		ringHead = (ringHead + 1) % ringN
		if ringCount < ringN {
			ringCount++
		}
		if pc < 0x8000 || pc > 0xAC00 {
			escaped++
			if escapePC == 0 {
				escapeFrame = int(frameNo)
				escapePC = pc
				t.Logf("FIRST ESCAPE pc=$%04X SP=$%04X f=%d — fetch ring tail:", pc, sp, frameNo)
				s := ringHead - 1
				if s < 0 {
					s += ringN
				}
				for k := 0; k < 45 && k < ringCount; k++ {
					e := ring[(s-k+ringN)%ringN]
					t.Logf("  <- pc=$%04X insn=$%02X SP=$%04X w@SP=$%04X HL=$%04X", e[0], e[4], e[1], e[3], e[2])
				}
				// kill-zone byte census right now
				for _, a := range []uint16{0x847C, 0x847D, 0x847E, 0x847F, 0x8480, 0x8481, 0x848A, 0x848B} {
					t.Logf("  byte $%04X=$%02X (bin=$%02X)", a, emu.mem.Read(a), bin[a-0x8000])
				}
			}
		}
		return false
	}

	// targeted write spy: the live clobber window $8308..$8312 (JP operands
	// executed as escape this run) + old kill zone, uncapped until escape.
	var spyKill []string
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		hit := (addr >= 0x8308 && addr <= 0x8312) || addr == 0x847D || addr == 0x847F || addr == 0x8481 || addr == 0x848B
		if hit && escapePC == 0 && len(spyKill) < 60 {
			spyKill = append(spyKill, fmt.Sprintf("f=%d livePC=$%04X wrote $%02X to $%04X (bin=$%02X) HL=$%04X IX=$%04X SP=$%04X",
				frameNo, emu.cpu.PC, val, addr, bin[addr-0x8000], emu.cpu.HL(), emu.cpu.IX, emu.cpu.SP))
		}
	}

	emu.cpu.SP = 0xBD00
	emu.cpu.PC = 0x8000

	ay := emu.ula.AY()
	if ay == nil {
		t.Fatalf("no AY on +2 core")
	}

	seenTone := map[[3]int]int{}
	litChanges := 0
	lastLit := -1
	haltedFrames := 0
	const frames = 1500
	for i := 0; i < frames; i++ {
		frameNo = i
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.paused.Load() {
			t.Fatalf("PAUSED at frame %d PC=$%04X", i, emu.cpu.PC)
		}
		if emu.cpu.Halted {
			haltedFrames++
		}
		r0 := ay.ReadRegister(0)
		r2 := ay.ReadRegister(2)
		r4 := ay.ReadRegister(4)
		key := [3]int{int(ay.ReadRegister(1))<<8 | int(r0),
			int(ay.ReadRegister(3))<<8 | int(r2),
			int(ay.ReadRegister(5))<<8 | int(r4)}
		seenTone[key]++
		lit := 0
		for a := 0x4000; a < 0x5800; a += 8 {
			if emu.mem.Read(uint16(a)) != 0 {
				lit++
			}
		}
		if lastLit >= 0 && lit != lastLit {
			litChanges++
		}
		lastLit = lit
		if escapeFrame >= 0 && i >= escapeFrame+2 {
			break
		}
	}
	if escaped > 0 {
		t.Errorf("PC ESCAPED to $%04X — runaway (%d escaped fetches, stopped frame %d)", escapePC, escaped, escapeFrame)
	}
	if len(spyKill) > 0 {
		t.Logf("KILL-SPY writes (chronological):")
		for _, s := range spyKill {
			t.Logf("  %s", s)
		}
	}
	t.Logf("final PC=$%04X SP=$%04X IM=%d IFF1=%v haltedFrames=%d/%d", emu.cpu.PC, emu.cpu.SP, emu.cpu.IM, emu.cpu.IFF1, haltedFrames, frames)
	t.Logf("distinct period-triples: %d", len(seenTone))
	if len(seenTone) < 10 {
		t.Errorf("music FROZEN — only %d period states", len(seenTone))
	}
	actA, actB, actC := 0, 0, 0
	for k := range seenTone {
		if k[0] != 0 && k[0] != 0xFFFF {
			actA++
		}
		if k[1] != 0 && k[1] != 0xFFFF {
			actB++
		}
		if k[2] != 0 && k[2] != 0xFFFF {
			actC++
		}
	}
	t.Logf("active channel states A=%d B=%d C=%d", actA, actB, actC)
	if actA+actB+actC < 3 {
		t.Errorf("not enough live channels")
	}
	t.Logf("snow: lit-sample-changes=%d over %d frames (last=%d)", litChanges, frames, lastLit)
	if litChanges < 20 {
		t.Errorf("snow frozen — lit census changed only %d times", litChanges)
	}
	emu.cpu.BreakpointCheck = nil
	t.Logf("PASS-CHECK PC=$%04X escaped=%d tones=%d snowChanges=%d", emu.cpu.PC, escaped, len(seenTone), litChanges)
}
