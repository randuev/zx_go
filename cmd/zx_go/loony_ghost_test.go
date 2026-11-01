package main

// loony_ghost_test.go — THROWAWAY PROBE (LOONYGhost=1): why does TestLoonyPlus2
// ghost-quit at f=89 on v14.11c but pass on v14.10? Boots identically, then
// logs EVERY $FE keyboard IN (port lo==0xFE..0xEF, write=false) plus every
// $FE OUT, with PC, for the first 120 frames after RANDOMIZE USR.

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyGhostProbe(t *testing.T) {
	if os.Getenv("LOONYGhost") == "" {
		t.Skip("set LOONYGhost=1")
	}
	tap := os.Getenv("ZX_TAP")
	if tap == "" {
		tap = "/root/nerve-workspace/demos/loony/loony.tap"
	}
	tapRaw, err := os.ReadFile(tap)
	if err != nil {
		t.Fatal(err)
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
	emu.cpu.HaltWakeOnInt = true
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

	frame := 0
	inEvents := 0
	syms := map[string]uint16{}
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
	}
	rd := func(n string) byte { return emu.mem.Read(syms[n]) }
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if addr == syms["kflag"] && val != 0 {
			fmt.Printf("KFLAG WRITE val=$%02X PC=$%04X f=%d kcnt=%02X grace=%02X bpol=%02X prevkey=%02X t=%d\n",
				val, pc, frame, rd("kcnt"), rd("grace"), rd("bpol"), rd("prevkey"), rd("t"))
		}
	}
	emu.ula.SetPortTracer(func(addr uint16, val byte, write, handled bool) {
		lo := byte(addr)
		keyboard := lo == 0xFE || lo == 0xFD || lo == 0xFB || lo == 0xF7 || lo == 0xEF
		if !keyboard {
			return
		}
		pc := emu.cpu.PC
		if !write {
			inEvents++
			if inEvents <= 12 || (val&0x1F) != 0x1F {
				fmt.Printf("f=%d IN  $%02X val=$%02X handled=%v PC=$%04X\n", frame, lo, val, handled, pc)
			}
		}
	})
	kflag := syms["kflag"]
	tSym := syms["t"]
	ghostPC := uint16(0)
	for i := 0; i < 120; i++ {
		frame = i
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(kflag) != 0 && ghostPC == 0 {
			ghostPC = emu.cpu.PC
			t.Errorf("GHOST QUIT at f=%d PC=$%04X — no key was injected, kflag must stay 0", i, emu.cpu.PC)
			break
		}
		if i%20 == 0 {
			fmt.Printf("f=%d t=%d PC=$%04X insOfIN=%d\n", i, emu.mem.Read(tSym), emu.cpu.PC, inEvents)
		}
	}
	fmt.Printf("total keyboard IN events seen: %d\n", inEvents)
	if inEvents == 0 {
		t.Error("kfull keyboard sweep NEVER EXECUTED — poll path dead (A-leak / ret-guard regression class)")
	}
}
