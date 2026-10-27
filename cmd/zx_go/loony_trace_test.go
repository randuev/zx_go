package main

// loony_trace_test.go — LOONY=1: log every stamp() call during ONE paint
// (curX,curY,w,h,scrbase,src) + full lit census of displayed bank after,
// python diffs to localize misregistered stamps.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyTrace(t *testing.T) {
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
	emu.cpu.SP = 0xFF56
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	loopPC := syms["loop"]
	stampPC := syms["stamp"]
	_ = stampPC
	names := map[uint16]string{}
	for _, n := range []string{"LOCOPIX", "CARPIX", "WORDLOONY", "WORDBERLIN", "PUFF0", "PUFF1", "PUFF2", "PUFF3", "PUFF4", "WHL8_0", "WHL6_0", "WHL4", "FACE_DOG", "FACE_CAT", "FACE_BEAR", "FACE_DOGB", "FACE_CATB", "FACE_BEARB"} {
		if v, ok := syms[n]; ok {
			names[v] = n
		}
	}
	// run to loop
	for i := 0; i < 2000000 && emu.cpu.PC != loopPC; i++ {
		emu.cpu.StepInstructionWithIRQ()
	}
	// snapshot banks before one full loop pass, diff after
	b5 := func() []byte { return append([]byte(nil), emu.mem.RAM8KPage(10)...) }
	b7 := func() []byte { return append([]byte(nil), emu.mem.RAM8KPage(14)...) }
	pa, pb := b5(), b7()
	pglog := []string{}
	emu.mem.SetPagingTracer(func(source string, val byte, applied, sb, sa bool) {
		pglog = append(pglog, fmt.Sprintf("pg=$%02X ret=$%04X", val, uint16(emu.mem.Read(emu.cpu.SP))|uint16(emu.mem.Read(emu.cpu.SP+1))<<8))
	})
	first := true
	for i := 0; i < 2000000; i++ {
		emu.cpu.StepInstructionWithIRQ()
		if emu.cpu.PC == loopPC {
			if first {
				first = false
				continue
			}
			break
		}
	}
	na, nb := b5(), b7()
	d := func(o []byte, n []byte, tag string) {
		fmt.Println("==", tag, "changed offsets (bank-relative) ==")
		prev := -8
		for o_ := 0; o_ < 0x1800; o_++ {
			if o[o_] != n[o_] {
				if o_ >= prev+8 {
					fmt.Println()
				}
				fmt.Printf(" %04X:%02X>%02X", o_, o[o_], n[o_])
				prev = o_
			}
		}
		fmt.Println()
	}
	d(pa, na, "bank5")
	d(pb, nb, "bank7")
	fmt.Println("== paging events ==")
	for _, l := range pglog {
		fmt.Println(l)
	}
}
