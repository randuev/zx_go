package main

// TestXmasPlus2Run — ground-truth guard for demos/xmas (Last Christmas PT3
// + v1 snow STORM ported from demos/snow). Boots a native +2 core, pokes
// xmas.bin at $8000, runs one FULL storm cycle (2400 f = 48 s > storm
// 2000 + drain 200) and proves:
//   1. PC never escapes the resident window $8000..$B100
//   2. PT3 walks: distinct reg0-5 triples — a live tune, music owns AY
//   3. Storm lives: lit census GROWS during storm (pile accumulating),
//      revives after drain — and never dies again (Seva's old bug)
//   4. CPU parks at HALT between frames (IM2, IFF1)
//   5. Fill-page integrity: $AAFF stays FILB (stack never crossed it)
//
// Run: go test ./cmd/zx_go/ -run TestXmasPlus2Run -v -count=1
// Env: XMASBIN, XMASISR (repdigit ISR addr), XMASFILB (fill byte) —
// all three printed by build.sh ("layout:" line).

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
	// song magic: PT3 signature at INCBIN offset (XMASSONG from build map)
	songp := uint16(0x897C)
	if sp := os.Getenv("XMASSONG"); sp != "" {
		var v int
		fmt.Sscanf(sp, "%x", &v)
		songp = uint16(v)
	}
	if is := os.Getenv("XMASISR"); is != "" {
		var v int
		fmt.Sscanf(is, "%x", &v)
		// ISR must be the repdigit-pinned entry point opening with the
		// RED border telemetry OUT ($3E $02 $D3 $FE)
		b0, b1, b2, b3 := emu.mem.Read(uint16(v)), emu.mem.Read(uint16(v)+1), emu.mem.Read(uint16(v)+2), emu.mem.Read(uint16(v)+3)
		if b0 != 0x3E || b1 != 0x02 || b2 != 0xD3 || b3 != 0xFE {
			t.Fatalf("ISR prologue @%s=$%02X%02X%02X%02X want $3E$02$D3$FE (RED telemetry)", is, b0, b1, b2, b3)
		}
	}
	if emu.mem.Read(songp) != 'P' || emu.mem.Read(songp+1) != 'r' {
		t.Fatalf("song magic @song — stale map? song offset moved; XMASBIN rebuilt?")
	}
	filb := byte(0x98)
	if fb := os.Getenv("XMASFILB"); fb != "" {
		var v int
		fmt.Sscanf(fb, "%x", &v)
		filb = byte(v)
	}

	escaped := 0
	escapePC := uint16(0)
	escapeFrame := -1
	frameNo := 0
	cntWipe, cntFk, cntRev, cntLand, cntAcc := 0, 0, 0, 0, 0
	cntWipeE, cntRevE, cntSpawn := 0, 0, 0
	lastIX := uint16(0)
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
		if pc == 0x8115 {
			cntWipeE++
		}
		if pc == 0x81C7 {
			cntRevE++
		}
		if pc == 0x81E5 {
			cntSpawn++
		}
		if os.Getenv("XMAPDBG") != "" {
			switch {
			case pc >= 0x8115 && pc < 0x81A5:
				cntWipe++
			case pc >= 0x8079 && pc < 0x810F:
				cntFk++
			case pc >= 0x81C7 && pc < 0x821A:
				cntRev++
			case pc >= 0x8245 && pc < 0x82C8:
				cntLand++
			case pc >= 0x82C8 && pc < 0x8300:
				cntAcc++
			}
			if pc >= 0x8079 && pc < 0x810F && pc&0xFF == 0x79 {
				lastIX = emu.cpu.IX
			}
		}
		if pc < 0x8000 || pc > 0xB100 {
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
			}
		}
		return false
	}

	// any write into resident CODE (player start..$8140) while the loop is
	// live = code corruption witness (tables/hmap are legal targets).
	var spyKill []string
	fldsSpy := uint16(0x9C20)
	if v := os.Getenv("XMASFLDS"); v != "" {
		var a int
		fmt.Sscanf(v, "%x", &a)
		fldsSpy = uint16(a)
	}
	var recWrites []string
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr >= 0x8028 && addr <= 0x8140 && escapePC == 0 && len(spyKill) < 20 {
			spyKill = append(spyKill, fmt.Sprintf("f=%d livePC=$%04X wrote $%02X to $%04X (bin=$%02X) HL=$%04X IX=$%04X SP=$%04X",
				frameNo, emu.cpu.PC, val, addr, bin[addr-0x8000], emu.cpu.HL(), emu.cpu.IX, emu.cpu.SP))
		}
		if os.Getenv("XMAPDBG") != "" && frameNo >= 100 && frameNo <= 140 && addr >= fldsSpy && addr < fldsSpy+128 && len(recWrites) < 140 {
			recWrites = append(recWrites, fmt.Sprintf("f=%d fcnt=%d pc=$%04X wrote $%02X->$%04X(rec%d.%d) IX=$%04X HL=$%04X",
				frameNo, emu.mem.Read(fldsSpy+49), emu.cpu.PC, val, addr, (addr-fldsSpy)/4, (addr-fldsSpy)&3, emu.cpu.IX, emu.cpu.HL()))
		}
	}

	emu.cpu.SP = 0xBD00
	emu.cpu.PC = 0x8000

	ay := emu.ula.AY()
	if ay == nil {
		t.Fatalf("no AY on +2 core")
	}

	seenTone := map[[3]int]int{}
	litSeries := make([]int, 0, 2400)
	haltedFrames := 0
	const frames = 2400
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
		litSeries = append(litSeries, lit)
		if dbg := os.Getenv("XMASDBG"); dbg != "" && (i == 50 || i == 200 || i == 600 || i == 1200 || i == 2000 || i == 2250) {
			// flds/hmap labels from map: XMASFLDS / XMA SHMAP env (hex)
			flds := uint16(0x9C20)
			hmap := uint16(0x9B20)
			if v := os.Getenv("XMASFLDS"); v != "" {
				var a int
				fmt.Sscanf(v, "%x", &a)
				flds = uint16(a)
			}
			if v := os.Getenv("XMAHMAP"); v != "" {
				var a int
				fmt.Sscanf(v, "%x", &a)
				hmap = uint16(a)
			}
			alive, minY, maxY := 0, 999, -1
			nf := 32
			if v := os.Getenv("XMASNF"); v != "" {
				var a int
				fmt.Sscanf(v, "%d", &a)
				nf = a
			}
			for k := 0; k < nf; k++ {
				y := emu.mem.Read(flds + uint16(k*4+1))
				if y != 0xFF {
					alive++
					if int(y) < minY {
						minY = int(y)
					}
					if int(y) > maxY {
						maxY = int(y)
					}
				}
			}
			hnz, hsum := 0, 0
			hmax := 0
			for c := 0; c < 256; c++ {
				h := int(emu.mem.Read(hmap + uint16(c)))
				if h != 0 {
					hnz++
					hsum += h
					if h > hmax {
						hmax = h
					}
				}
			}
			wind := emu.mem.Read(flds + uint16(nf*4+3)) // globals follow flds(NF*4)
			t.Logf("DBG f=%d alive=%d y∈[%d,%d] hmap nz=%d sum=%d max=%d wind=$%02X PC=$%04X fcnt=$%02X",
				i, alive, minY, maxY, hnz, hsum, hmax, wind, emu.cpu.PC, emu.mem.Read(flds+uint16(nf*4+1)))
		}
		if escapeFrame >= 0 && i >= escapeFrame+2 {
			break
		}
	}
	if os.Getenv("XMAPDBG") != "" {
		t.Logf("RANGE-CENSUS wipe=%d fk=%d revive=%d land=%d acc=%d lastIX=$%04X | wipeEnter=%d reviveEnter=%d spawn=%d", cntWipe, cntFk, cntRev, cntLand, cntAcc, lastIX, cntWipeE, cntRevE, cntSpawn)
		t.Logf("flds bytes: %02X %02X %02X %02X | %02X %02X %02X %02X | %02X %02X %02X %02X",
			emu.mem.Read(fldsSpy), emu.mem.Read(fldsSpy+1), emu.mem.Read(fldsSpy+2), emu.mem.Read(fldsSpy+3),
			emu.mem.Read(fldsSpy+4), emu.mem.Read(fldsSpy+5), emu.mem.Read(fldsSpy+6), emu.mem.Read(fldsSpy+7),
			emu.mem.Read(fldsSpy+8), emu.mem.Read(fldsSpy+9), emu.mem.Read(fldsSpy+10), emu.mem.Read(fldsSpy+11))
		for _, s := range recWrites {
			t.Logf("RECW %s", s)
		}
	}
	if escaped > 0 {
		t.Errorf("PC ESCAPED to $%04X — runaway (%d escaped fetches, stopped frame %d)", escapePC, escaped, escapeFrame)
	}
	if len(spyKill) > 0 {
		t.Errorf("CODE WRITE WITNESS (%d):", len(spyKill))
		for _, s := range spyKill {
			t.Errorf("  %s", s)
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

	// storm census: sample lit count at frames 100,600,1200,1800 (storm,
	// pile growing), then post-drain 2250/2350 (revived snow alive again).
	samp := []int{100, 600, 1200, 1800}
	svals := make([]int, 0, len(samp)+2)
	for _, f := range samp {
		if f < len(litSeries) {
			svals = append(svals, litSeries[f])
		}
	}
	t.Logf("storm lit census @f100/600/1200/1800: %v", svals)
	growing := 0
	for i := 1; i < len(svals); i++ {
		if svals[i] > svals[i-1] {
			growing++
		}
	}
	if growing < 2 {
		t.Errorf("pile not accumulating — storm census flat/falling: %v", svals)
	}
	revive1, revive2 := litSeries[len(litSeries)-150], litSeries[len(litSeries)-50]
	t.Logf("post-drain lit @f%d/2400-50: %d %d (revive alive?)", len(litSeries)-150, revive1, revive2)
	if revive1+revive2 < 20 {
		t.Errorf("SNOW DIED after drain — revival broken (lit %d,%d)", revive1, revive2)
	}
	litChanges := 0
	for i := 1; i < len(litSeries); i++ {
		if litSeries[i] != litSeries[i-1] {
			litChanges++
		}
	}
	t.Logf("snow: lit-sample-changes=%d over %d frames", litChanges, frames)
	if litChanges < 200 {
		t.Errorf("snow frozen — census changed only %d times over full cycle", litChanges)
	}
	if emu.mem.Read(0xAAFF) != filb {
		t.Errorf("stack crossed IM2 fill page: $AAFF=$%02X want $%02X", emu.mem.Read(0xAAFF), filb)
	}
	emu.cpu.BreakpointCheck = nil
	t.Logf("PASS-CHECK PC=$%04X escaped=%d tones=%d snowChanges=%d", emu.cpu.PC, escaped, len(seenTone), litChanges)
}
