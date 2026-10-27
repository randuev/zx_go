package main

// LOONY=1: step-trace the CALL stream of main-loop iterations. Records
// every CD nn call target between consecutive visits of loop, plus t.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyCalls(t *testing.T) {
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
	loop := syms["loop"]
	names := map[uint16]string{}
	for _, kv := range []struct {
		n string
		s string
	}{{"pg", "pg"}, {"buf_clear", "buf_clear"}, {"aywr", "aywr"}, {"calc_row", "calc_row"}, {"stamp", "stamp"}, {"shift_row", "shift_row"}, {"sleepers", "sleepers"}, {"title", "title"}, {"paintbuf", "paintbuf"}, {"scroll_sky", "scroll_sky"}, {"scroll_sleep", "scroll_sleep"}, {"underband", "underband"}, {"smoke", "smoke"}, {"faces", "faces"}, {"paint_static", "paint_static"}, {"flipnow", "flipnow"}, {"fn_beat", "fn_beat"}, {"kfull", "kfull"}, {"quit", "quit"}, {"paint", "paint"}, {"whl8_call", "whl8_call"}, {"whl4_call", "whl4_call"}, {"whl6_call", "whl6_call"}} {
		if v, ok := syms[kv.s]; ok {
			names[v] = kv.n
		}
	}
	loopHits := 0
	calls := 0
	printAll := false
	hits := map[string]int{}
	spent := map[string]int{}
	lastCallPc := 0
	lastCallName := ""
	for i := 0; i < 8000000; i++ {
		if emu.cpu.Halted {
			emu.cpu.Halted = false
		}
		pc := emu.cpu.PC
		if pc == loop {
			loopHits++
			if loopHits == 2 {
				for k, v := range hits {
					fmt.Printf("HIT %-12s n=%6d steps=%8d\n", k, v, spent[k])
				}
			}
			calls = 0
			printAll = loopHits <= 3
			fmt.Printf("LOOP-HIT %d t=%d tx=%d\n", loopHits, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]))
			if loopHits > 3 {
				break
			}
		}
		op := emu.mem.Read(pc)
		if op == 0xCD && pc >= 0x8100 && pc < 0x8700 {
			if lastCallName != "" {
				spent[lastCallName] += i - lastCallPc
			}
			lo := emu.mem.Read(pc + 1)
			hi := emu.mem.Read(pc + 2)
			tgt := uint16(lo) | uint16(hi)<<8
			n := names[tgt]
			if n == "" {
				n = "?"
			}
			lastCallPc, lastCallName = i, n
			hits[n]++
			calls++
			if printAll && calls <= 200 {
				fmt.Printf("CALL pc=$%04X -> $%04X %s\n", pc, tgt, n)
			}
			if calls > 200 && printAll {
				fmt.Printf("... (>200 calls this iteration) pc=$%04X\n", pc)
				printAll = false
			}
		}
		emu.cpu.StepInstructionWithIRQ()
	}
	fmt.Printf("calls-done loopHits=%d t=%d pc=$%04X\n", loopHits, emu.mem.Read(syms["t"]), emu.cpu.PC)
}
