package main

// loony_shiftguard_test.go — LOONYSHIFT=1: catch the poisoned shift_row call.
// Seva: "picture is completely stuck while music is playing" (v13.5).
// Root-cause chain proven live: shift_row ($8258) blits DESCENDING; once at
// first paint it receives HL outside the screen windows ($AA80..) and its
// 32-byte tail lands in the CODE page, overwriting ttl_i's INC A at $82FF ->
// title() spins forever, ISR music keeps playing. This guard boots loony.tap
// natively (+2, same tape as Seva), steps every instruction, records a PC
// ring, and FAILS at shift_row entry with a full dump the instant HL is not
// a screen byte address (visible $4000-$57FF or scratch $C000-$DFFF).
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyShiftGuard(t *testing.T) {
	if os.Getenv("LOONYSHIFT") == "" {
		t.Skip("set LOONYSHIFT=1")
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
	if coreData == nil {
		t.Fatal("LOONY code block not found in tap")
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

	shiftRow := syms["shift_row"]
	calcRow := syms["calc_row"]
	scrbase := syms["scrbase"]
	ttli := syms["ttli"]
	loopPC := syms["loop"]

	valid := func(hl uint16) bool {
		return (hl >= 0x4000 && hl <= 0x57FF) || (hl >= 0xC000 && hl <= 0xDFFF)
	}

	const ringN = 64
	ring := make([]uint16, ringN)
	var ringI int
	calcCalls, shiftCalls := 0, 0
	firstLoopAt := -1

	for i := 0; i < 4000000; i++ {
		pc := emu.cpu.PC
		if pc == loopPC && firstLoopAt < 0 {
			firstLoopAt = i
		}
		if pc == calcRow {
			calcCalls++
		}
		if pc == shiftRow {
			shiftCalls++
			hl := emu.cpu.HL()
			if !valid(hl) {
				sp := emu.cpu.SP
				w := func(o uint16) uint16 {
					lo := emu.mem.Read((sp + o) & 0xFFFF)
					hi := emu.mem.Read((sp + o + 1) & 0xFFFF)
					return uint16(hi)<<8 | uint16(lo)
				}
				t.Errorf("POISON SHIFT CAUGHT at insn %d call#%d: shift_row entered PC=$%04X HL=$%04X (not a screen addr)",
					i, shiftCalls, pc, hl)
				t.Errorf("  AF=$%02X%02X BC=$%04X DE=$%04X IX=$%04X IY=$%04X SP=$%04X IM=%d IFF1=%v",
					emu.cpu.A, emu.cpu.F, emu.cpu.BC(), emu.cpu.DE(), emu.cpu.IX, emu.cpu.IY, emu.cpu.SP, emu.cpu.IM, emu.cpu.IFF1)
				t.Errorf("  scrbase=$%02X  tx=$%02X  t=$%02X", emu.mem.Read(scrbase), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["t"]))
				t.Errorf("  stack@SP: $%04X $%04X $%04X $%04X $%04X $%04X", w(0), w(2), w(4), w(6), w(8), w(10))
				t.Errorf("  PC ring (last %d):", ringN)
				for k := 0; k < ringN; k++ {
					p := ring[(ringI+k)%ringN]
					if p != 0 {
						t.Errorf("   +%-3d $%04X", (k-ringN), p)
					}
				}
				if emu.mem.Read(0x82FF) != 0x3C {
					t.Errorf("  SMOKING GUN: $82FF=$%02X (was $3C INC A — ttl_i loop dead)", emu.mem.Read(0x82FF))
				}
				t.FailNow()
			}
		}
		ring[ringI] = pc
		ringI = (ringI + 1) % ringN
		emu.cpu.StepInstructionWithIRQ()
	}

	t.Logf("no poison in 4M steps: calc_row calls=%d shift_row calls=%d first loop at insn=%d", calcCalls, shiftCalls, firstLoopAt)
	// liveness: ttli must be turning
	v := emu.mem.Read(ttli)
	t.Logf("ttli=$%02X at end", v)
	if v == 0 {
		// histogram PCs over last 300k steps — the TRUE spin loop
		cnt := map[uint16]int{}
		start := 4000000 - 300000
		if start < firstLoopAt {
			start = firstLoopAt
		}
		// re-run a short window collecting PCs (deterministic replay from current state would differ;
		// instead sample forward 300k and histogram)
		for i := 0; i < 300000; i++ {
			cnt[emu.cpu.PC]++
			emu.cpu.StepInstructionWithIRQ()
		}
		type kv struct {
			k uint16
			n int
		}
		var top []kv
		for k, n := range cnt {
			top = append(top, kv{k, n})
		}
		for i := 0; i < len(top); i++ {
			for j := i + 1; j < len(top); j++ {
				if top[j].n > top[i].n {
					top[i], top[j] = top[j], top[i]
				}
			}
		}
		if len(top) > 12 {
			top = top[:12]
		}
		for _, e := range top {
			t.Errorf("SPIN PC $%04X hits=%d", e.k, e.n)
		}
		t.Errorf("ttli stuck at 0 — dump window: ttli=$%02X tx=$%02X t=$%02X scrbase=$%02X", emu.mem.Read(ttli), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["t"]), emu.mem.Read(scrbase))
		t.Errorf("bytes at SPIN: $82A0: %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X", emu.mem.Read(0x82A0), emu.mem.Read(0x82A1), emu.mem.Read(0x82A2), emu.mem.Read(0x82A3), emu.mem.Read(0x82A4), emu.mem.Read(0x82A5), emu.mem.Read(0x82A6), emu.mem.Read(0x82A7), emu.mem.Read(0x82A8), emu.mem.Read(0x82A9), emu.mem.Read(0x82AA), emu.mem.Read(0x82AB))
		t.Errorf("bytes: $82AC: %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X %02X", emu.mem.Read(0x82AC), emu.mem.Read(0x82AD), emu.mem.Read(0x82AE), emu.mem.Read(0x82AF), emu.mem.Read(0x82B0), emu.mem.Read(0x82B1), emu.mem.Read(0x82B2), emu.mem.Read(0x82B3), emu.mem.Read(0x82B4), emu.mem.Read(0x82B5), emu.mem.Read(0x82B6), emu.mem.Read(0x82B7), emu.mem.Read(0x82B8), emu.mem.Read(0x82B9), emu.mem.Read(0x82BA), emu.mem.Read(0x82BB))
		t.FailNow()
	}
	t.Logf("LIVE OK: ttli turning, %d shift calls, all valid", shiftCalls)
}
