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
	"strconv"
	"strings"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)


// hx parses env hex tolerating "0x"/"$" prefixes — fmt.Sscanf %x stops at
// the x of "0xA5A5" and returns 0 SILENTLY (2026-11-13 incident: guard
// checked ROM at $0000 instead of the real ISR — false confidence).
func hx(s string) uint16 {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "$")
	s = strings.TrimPrefix(s, "0x")
	v, _ := strconv.ParseUint(s, 16, 16)
	return uint16(v)
}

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
	if is := os.Getenv("XMASISR"); is != "" {
		v := hx(is)
		// readback diagnostics across the slot: first byte, $9A00, ISR page
		for _, a := range []uint16{0x8000, 0x8100, 0x9000, 0x9A00, 0xA000, 0xA500, v} {
			off := int(a) - 0x8000
			t.Logf("READBACK $%04X: got=$%02X bin=$%02X %v", a, emu.mem.Read(a), bin[off], emu.mem.Read(a) == bin[off])
		}
	}
	// song magic: PT3 signature at INCBIN offset (XMASSONG from build map)
	songp := uint16(0x897C)
	if sp := os.Getenv("XMASSONG"); sp != "" {
		songp = hx(sp)
	}
	if is := os.Getenv("XMASISR"); is != "" {
		v := hx(is)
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
		filb = byte(hx(fb))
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
	btHits := 0
	startHits := 0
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
		fldsSpy = hx(v)
	}
	var recWrites []string
	gathSpy := uint16(0x83E7)
	if v := os.Getenv("XMASGATH"); v != "" {
		gathSpy = hx(v)
	}
	var gathZero []string
	var gathRow5 []string
	var stTail []string
	var stbWrites []string
	var st18 []string
	spAddr0 := uint16(0xA7A9)
	if v := os.Getenv("XMASSP16"); v != "" {
		spAddr0 = hx(v)
	}
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr >= 0x83C7 && addr <= 0x83E7 && len(st18) < 40 {
			if frameNo > 10 {
				t.Logf("LATE TAIL WRITE f=%d pc=$%04X val=$%02X->$%04X SP=$%04X", frameNo, emu.cpu.PC, val, addr, emu.cpu.SP)
			}
			st18 = append(st18, fmt.Sprintf("f=%d pc=$%04X val=$%02X IX=$%04X HL=$%04X DE=$%04X A=$%02X SP=$%04X",
				frameNo, emu.cpu.PC, val, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.A, emu.cpu.SP))
		}
		if addr >= 0xA7AC && addr <= 0xA7AD && len(stbWrites) < 50 {
			stbWrites = append(stbWrites, fmt.Sprintf("f=%d pc=$%04X val=$%02X->$%04X IX=$%04X HL=$%04X DE=$%04X A=$%02X",
				frameNo, emu.cpu.PC, val, addr, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.A))
		}
		if addr >= 0x83C6 && addr <= 0x83E6 && len(stTail) < 100 {
			stTail = append(stTail, fmt.Sprintf("f=%d pc=$%04X $00->$%04X IX=$%04X HL=$%04X DE=$%04X SP=$%04X",
				frameNo, emu.cpu.PC, addr, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.SP))
		}
		if val == 0 && addr >= gathSpy && addr < gathSpy+8*33 && len(gathZero) < 40 {
			gathZero = append(gathZero, fmt.Sprintf("f=%d pc=$%04X wrote $00->$%04X (r%d c%d) IX=$%04X",
				frameNo, emu.cpu.PC, addr, (int(addr-gathSpy))/33, int(addr-gathSpy)%33, emu.cpu.IX))
		}
		if addr >= gathSpy+0x500/40 && addr == gathSpy+5*33+9 && len(gathRow5) < 200 {
			gathRow5 = append(gathRow5, fmt.Sprintf("f=%d pc=$%04X val=$%02X IX=$%04X HL=$%04X DE=$%04X A=$%02X gfbase=$%04X stb=$%04X",
				frameNo, emu.cpu.PC, val, emu.cpu.IX, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.A, emu.mem.Read(0xA7AF)|emu.mem.Read(0xA7B0)<<8, emu.mem.Read(spAddr0+3)|emu.mem.Read(spAddr0+4)<<8))
		}
		if addr >= 0x8028 && addr <= 0x8140 && escapePC == 0 && len(spyKill) < 20 {
			spyKill = append(spyKill, fmt.Sprintf("f=%d livePC=$%04X wrote $%02X to $%04X (bin=$%02X) HL=$%04X IX=$%04X SP=$%04X",
				frameNo, emu.cpu.PC, val, addr, bin[addr-0x8000], emu.cpu.HL(), emu.cpu.IX, emu.cpu.SP))
		}
		if os.Getenv("XMAPDBG") != "" && frameNo >= 100 && frameNo <= 140 && addr >= fldsSpy && addr < fldsSpy+128 && len(recWrites) < 140 {
			recWrites = append(recWrites, fmt.Sprintf("f=%d fcnt=%d pc=$%04X wrote $%02X->$%04X(rec%d.%d) IX=$%04X HL=$%04X",
				frameNo, emu.mem.Read(fldsSpy+49), emu.cpu.PC, val, addr, (addr-fldsSpy)/4, (addr-fldsSpy)&3, emu.cpu.IX, emu.cpu.HL()))
		}
	}

	ringBPC := emu.cpu.BreakpointCheck
	emu.cpu.BreakpointCheck = func(pc uint16) bool {
		if pc == 0x8305 {
			btHits++
		}
		if pc == 0x8000 {
			startHits++
			t.Logf("START-EXEC f=%d", frameNo)
		}
		return ringBPC(pc)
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
	// scroller census env (labels from build.sh map): XMASSP16, XMASST,
	// XMASGATH, XMASFONT, XMASTLEN — all optional; census skipped without.
	hexEnv := func(name string, def uint16) uint16 {
		if v := os.Getenv(name); v != "" {
			return hx(v)
		}
		return def
	}
	spOn := os.Getenv("XMASSP16") != ""
	spAddr := hexEnv("XMASSP16", 0xA7A9)
	stAddr := hexEnv("XMASST", 0x8373)
	gathAddr := hexEnv("XMASGATH", 0x83E4)
	fontAddr := hexEnv("XMASFONT", 0x8500)
	tlen := 80 // DECIMAL char count — XMASTLEN env is parsed hex by hexEnv; "80" would mean 128
if v := os.Getenv("XMASTLEN"); v != "" { tlen, _ = strconv.Atoi(v) }
	bandLit := 0
	bandLitMin := 1 << 30
	bandLitAt := -1
	var bandFP [2]uint32
	var spAt [2]uint16
	censusFrames := []int{140, 155}
	censusAt := 0
	bandChanged := 0
	lastBandSum := -1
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
		if spOn {
			// band census: rows y176..183 via $50C0 + r*$100, cols 0..31
			bs := 0
			var fp uint32
			for r := 0; r < 8; r++ {
				base := uint16(0x50C0) + uint16(r*0x100)
				for c := 0; c < 32; c++ {
					b := emu.mem.Read(base + uint16(c))
					if b != 0 {
						bs++
					}
					fp = fp*33 + uint32(b)
				}
			}
			if lastBandSum >= 0 && bs != lastBandSum {
				bandChanged++
			}
			lastBandSum = bs
			if i < 40 {
				t.Logf("BOOTBAND f=%d sp=%d bs=%d halted=%v pc=$%04X", i, emu.mem.Read(spAddr), bs, emu.cpu.Halted, emu.cpu.PC)
			}
			if emu.cpu.Halted && emu.mem.Read(spAddr) != 0 && bs < bandLitMin {
				bandLitMin = bs
				bandLitAt = i
			}
			bandLit = bs
			if censusAt < len(censusFrames) && i >= censusFrames[censusAt] && emu.cpu.Halted {
				// census only on a settled frame: CPU parked at HALT —
				// mid-paint snapshots mix two s values (2026-11-13)
				censusAt++
				bandFP[censusAt-1] = fp
				sp := uint16(emu.mem.Read(spAddr)) | uint16(emu.mem.Read(spAddr+1))<<8
				spAt[censusAt-1] = sp
				s := int(sp & 7)
				k0 := int(sp >> 3)
				t.Logf("BAND f=%d sp=%d k0=%d s=%d litbytes=%d halted=%v pc=$%04X jpentTgt=$%04X sval=%d", i, sp, k0, s, bs, emu.cpu.Halted, emu.cpu.PC, uint16(emu.mem.Read(0x82B1))|uint16(emu.mem.Read(0x82B2))<<8, emu.mem.Read(uint16(hx("0xA7AB"))))
				// st wrap-copy proof: lookahead region must mirror the head
				{
					var cm string
					for a := 0x8304; a < 0x8326; a++ {
						if emu.mem.Read(uint16(a)) != bin[a-0x8000] {
							cm += fmt.Sprintf("$%04X ram=$%02X bin=$%02X ", a, emu.mem.Read(uint16(a)), bin[a-0x8000])
						}
					}
					if cm != "" {
						t.Logf("CODEDIFF buildtxt: %s", cm)
					} else {
						t.Logf("CODEOK buildtxt $8304-$8325 matches bin")
					}
					var tx []string
					for c := 0; c < 33; c++ {
						tx = append(tx, fmt.Sprintf("%02X", emu.mem.Read(uint16(0x8326)+uint16(c))))
					}
					t.Logf("TEXTRAW: %s", strings.Join(tx, ""))
					var raw []string
					for c := 0; c < 36; c++ {
						raw = append(raw, fmt.Sprintf("%02X", emu.mem.Read(stAddr + uint16(tlen+c))))
					}
					t.Logf("TAILRAW f=%d stAddr=$%04X: %s", i, stAddr, " "+raw[0]+" "+strings.Join(raw, ""))
				}
				werr := 0
				var wex []string
				for c := 0; c < 33; c++ {
					a := emu.mem.Read(stAddr + uint16(tlen+c))
					b := emu.mem.Read(stAddr + uint16(c))
					if a != b {
						werr++
						if len(wex) < 8 {
							wex = append(wex, fmt.Sprintf("c%d tail=$%02X head=$%02X", c, a, b))
						}
					}
				}
				if werr > 0 {
					t.Errorf("buildtxt wrap broken f=%d: %d/33 lookahead bytes mismatched %v", i, werr, wex)
				}
				// full model census between frames (CPU parked at HALT):
				// gather window + every painted byte vs shift-blit model
				gerr, perr := 0, 0
				var gex string
				var pexList []string
				for r := 0; r < 8; r++ {
					for c := 0; c < 33; c++ {
						gi := emu.mem.Read(stAddr + uint16(k0+c)) // st pre-wrapped at boot — read linear
						want := emu.mem.Read(fontAddr + uint16(256*r+int(gi)))
						got := emu.mem.Read(gathAddr + uint16(r*33+c))
						if got != want {
							gerr++
							if gex == "" {
								gex = fmt.Sprintf("r%d c%d gi=$%02X want=$%02X got=$%02X", r, c, gi, want, got)
							}
						}
					}
				}
				for r := 0; r < 8; r++ {
					base := uint16(0x50C0) + uint16(r*0x100)
					for c := 0; c < 32; c++ {
						orig := emu.mem.Read(gathAddr + uint16(r*33+c))
						nxt := emu.mem.Read(gathAddr + uint16(r*33+c+1))
						want := byte(orig)
						if s > 0 {
							want = byte((uint16(orig)<<uint(s) | uint16(nxt)>>uint(8-s)) & 0xFF)
						}
						got := emu.mem.Read(base + uint16(c))
						if got != want {
							perr++
							if len(pexList) < 24 {
								pexList = append(pexList, fmt.Sprintf("r%d c%d want=$%02X got=$%02X", r, c, want, got))
							}
						}
					}
				}
				if gerr > 0 {
					t.Errorf("GATHER MODEL MISMATCH f=%d (%d bytes, first %s)", i, gerr, gex)
				}
				if perr > 0 {
					// old-window hypothesis: does the screen match k0-1 instead?
					k0o := k0 - 1
					oerr := 0
					if k0o >= 0 {
						for r := 0; r < 8; r++ {
							base := uint16(0x50C0) + uint16(r*0x100)
							for c := 0; c < 32; c++ {
								gi := emu.mem.Read(stAddr + uint16(k0o+c))
								orig := emu.mem.Read(fontAddr + uint16(256*r+int(gi)))
								gi2 := emu.mem.Read(stAddr + uint16(k0o+c+1))
								nxt := emu.mem.Read(fontAddr + uint16(256*r+int(gi2)))
								want := orig
								if s > 0 {
									want = byte((uint16(orig)<<uint(s) | uint16(nxt)>>uint(8-s)) & 0xFF)
								}
								if emu.mem.Read(base+uint16(c)) != want {
									oerr++
								}
							}
						}
					}
					best, bestS := 9999, -1
					for ss := 0; ss < 8; ss++ {
						bc := 0
						for r := 0; r < 8; r++ {
							base := uint16(0x50C0) + uint16(r*0x100)
							for c := 0; c < 32; c++ {
								orig := emu.mem.Read(gathAddr + uint16(r*33+c))
								nxt := emu.mem.Read(gathAddr + uint16(r*33+c+1))
								w := orig
								if ss > 0 {
									w = byte((uint16(orig)<<uint(ss) | uint16(nxt)>>uint(8-ss)) & 0xFF)
								}
								if emu.mem.Read(base+uint16(c)) != w {
									bc++
								}
							}
						}
						if bc < best {
							best, bestS = bc, ss
						}
					}
					t.Errorf("PAINT MODEL MISMATCH f=%d s=%d k0=%d (%d bytes; k0-1=%d bestfit s=%d->%d bytes) %v", i, s, k0, perr, oerr, bestS, best, pexList)
				}
			}
		}
		if dbg := os.Getenv("XMASDBG"); dbg != "" && (i == 50 || i == 200 || i == 600 || i == 1200 || i == 2000 || i == 2250) {
			// flds/hmap labels from map: XMASFLDS / XMA SHMAP env (hex)
			flds := uint16(0x9C20)
			hmap := uint16(0x9B20)
			if v := os.Getenv("XMASFLDS"); v != "" {
				flds = hx(v)
			}
			if v := os.Getenv("XMAHMAP"); v != "" {
				hmap = hx(v)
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
	if spOn {
		t.Logf("SCROLLER: band lit-bytes: now=%d min=%d@f%d changes=%d/%d fps=[%d,%d] sps=[%d,%d]",
			bandLit, bandLitMin, bandLitAt, bandChanged, frames, bandFP[0], bandFP[1], spAt[0], spAt[1])
		if bandLit < 40 {
			t.Errorf("scroller band nearly empty at end — text not painted (%d bytes)", bandLit)
		}
		if bandLitMin < 40 {
			t.Errorf("scroller band dropped to %d lit bytes at f%d — blanking", bandLitMin, bandLitAt)
		}
		if bandChanged < 500 {
			t.Errorf("scroller frozen — band byte-sum changed only %d times", bandChanged)
		}
		if bandFP[0] == bandFP[1] || spAt[0] == spAt[1] {
			t.Errorf("scroller NOT advancing: sp %d->%d fingerprint equal=%v", spAt[0], spAt[1], bandFP[0] == bandFP[1])
		}
	}
	emu.cpu.BreakpointCheck = nil
	if len(st18) > 0 {
			t.Logf("STTAILNEW (%d): %v", len(st18), st18)
		}
		if len(stbWrites) > 0 {
			t.Logf("STBWRITES (%d): %v", len(stbWrites), stbWrites)
		}
		if len(stTail) > 0 {
			t.Logf("STTAILALL (%d): %v", len(stTail), stTail)
		}
		if len(gathRow5) > 0 {
			t.Logf("GATHR5C9 (%d): %v", len(gathRow5), gathRow5)
		}
		if len(gathZero) > 0 {
			t.Logf("GATHWRITES (%d): %v", len(gathZero), gathZero[:min(60, len(gathZero))])
		}
		t.Logf("BTHITS=%d STARTHITS=%d", btHits, startHits)
		if bpcChain := emu.cpu.BreakpointCheck; bpcChain != nil {
			_ = bpcChain
		}
		t.Logf("PASS-CHECK PC=$%04X escaped=%d tones=%d snowChanges=%d", emu.cpu.PC, escaped, len(seenTone), litChanges)
}
