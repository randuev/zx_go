package main

// loony_forensic_test.go — LOONY=1: step from USR entry, histogram PCs,
// resolve symbols from the live map (addresses drift between builds),
// report every watch-global write with PC, and dump where time stopped.
import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyForensic(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
	}
	tapRaw, err := os.ReadFile("/root/nerve-workspace/demos/loony/loony.tap")
	if err != nil {
		t.Fatal(err)
	}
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
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1

	names := map[uint16]string{}
	for _, k := range []string{"t", "tx", "fcnt", "flipcnt", "kflag", "bbuf", "bpol", "wcnt", "wstep", "grace", "scrbase", "sht"} {
		if a, ok := syms[k]; ok {
			names[a] = k
			fmt.Printf("sym %s=$%04X\n", k, a)
		}
	}
	snap := map[uint16]byte{}
	for a := range names {
		snap[a] = emu.mem.Read(a)
	}
	hist := map[uint16]int{}
	hits := 0
	steps := 0
	for i := 0; i < 2000000; i++ {
		halt := emu.cpu.Halted
		emu.cpu.StepInstructionWithIRQ()
		steps++
		if halt {
			fmt.Printf("HALT-RETURNED step=%d PC=$%04X IFF1=%v IM=%d t=%d fcnt=%d\n",
				i, emu.cpu.PC, emu.cpu.IFF1, emu.cpu.IM, emu.mem.Read(syms["t"]), emu.mem.Read(syms["fcnt"]))
		}
		if emu.cpu.PC < 0x8000 {
			fmt.Printf("LOW-PC step=%d PC=$%04X SP=$%04X\n", i, emu.cpu.PC, emu.cpu.SP)
		}
		hist[emu.cpu.PC]++
		for a, name := range names {
			v := emu.mem.Read(a)
			if v != snap[a] {
				fmt.Printf("HIT step=%d %-8s $%02X->$%02X PC=$%04X SP=$%04X A=%02X HL=%04X DE=%04X BC=%04X\n",
					i, name, snap[a], v, emu.cpu.PC, emu.cpu.SP,
					emu.cpu.A, emu.cpu.HL(), emu.cpu.DE(), emu.cpu.BC())
				snap[a] = v
				hits++
				if hits > 400 {
					i = 2000000
					break
				}
			}
		}
	}
	type kv struct {
		k uint16
		v int
	}
	var hs []kv
	for k, v := range hist {
		hs = append(hs, kv{k, v})
	}
	sort.Slice(hs, func(a, b int) bool { return hs[a].v > hs[b].v })
	fmt.Printf("steps=%d hits=%d final t=%d tx=%d fcnt=%d PC=$%04X\n",
		steps, hits, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]), emu.mem.Read(syms["fcnt"]), emu.cpu.PC)
	fmt.Println("top PCs:")
	for _, e := range hs[:25] {
		fmt.Printf("  $%04X %d\n", e.k, e.v)
	}
}
