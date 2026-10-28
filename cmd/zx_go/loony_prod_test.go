package main

// loony_prod_test.go — LOONYPROD=1: native tape-boot, then run ONLY the
// production frame loop (runOneFrameHeadless) with NO HaltWakeOnInt — exactly
// what the GUI/native run does. Census t/fcnt/border + painted bank every
// frame. If this freezes like Fuse, the fault is inside the production path.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyProd(t *testing.T) {
	if os.Getenv("LOONYPROD") == "" {
		t.Skip("set LOONYPROD=1")
	}
	mapRaw, _ := os.ReadFile("/tmp/loony.sym")
	syms := map[string]uint16{}
	re := regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
	for _, m := range re.FindAllStringSubmatch(string(mapRaw), -1) {
		var v uint64
		fmt.Sscanf(m[2], "%x", &v)
		syms[m[1]] = uint16(v)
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
	// STRICT: NO HaltWakeOnInt.
	if err := loadTapeFile(emu, "/root/nerve-workspace/demos/loony/loony.tap"); err != nil {
		t.Fatal(err)
	}
	installTapeTrap(emu)
	landed := false
	for f := 0; f < 900 && !landed; f++ {
		if f == 40 {
			emu.kbd.PressMatrixKey(6, 0x01, true)
		}
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.mem.Read(0x8000) == 0xF3 {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
			fmt.Printf("landed f=%d PC=$%04X IFF1=%v halted=%v IM=%d\n",
				f, emu.cpu.PC, emu.cpu.IFF1, emu.cpu.Halted, emu.cpu.IM)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	tSym := syms["t"]
	fcntSym := syms["fcnt"]
	hashPrev := ""
	hashSym := syms["tx"]
	fmt.Printf("f  t fcnt tx PC   IFF1 IM halted IRQp\n")
	for f := 0; f < 40; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		tx := emu.mem.Read(hashSym)
		tt := emu.mem.Read(tSym)
		fc := emu.mem.Read(fcntSym)
		// hash bank5 paint area cheaply: xor-sum every 64th byte
		p := emu.mem.RAM8KPage(10)
		q := emu.mem.RAM8KPage(11)
		var s int
		for i := 0; i < 0x1800; i += 64 {
			if i < 0x2000 {
				s = s ^ int(p[i])
			} else {
				s = s ^ int(q[i-0x2000])
			}
		}
		h := fmt.Sprintf("%04x", s&0xFFFF)
		chg := ""
		if h != hashPrev {
			chg = " +PAINT"
			hashPrev = h
		}
		fmt.Printf("%02d %3d %4d %3d $%04X %v %d %v IRQp=%v%s\n",
			f, tt, fc, tx, emu.cpu.PC, emu.cpu.IFF1, emu.cpu.IM, emu.cpu.Halted, emu.cpu.IRQPending.Load(), chg)
	}
}
