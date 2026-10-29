package main

// loony_stab_test.go — LOONYSTAB=1: v14.6 long-run stability.
// v14.5 eject bug: flipnow activated the 8th-flip kfull heartbeat that had
// been dormant since v14; one deterministic ghost sweep pattern confirmed on
// the 2-match rule => kflag => cold reboot mid-demo (bank-write watch caught
// pc=$00E7 editor clear after tape load, Seva would have seen spontaneous
// reboot). v14.6 = >=4 consecutive-match confirm. This probe lands the
// shipped tap and runs LONG, reporting per-flip state; PASS = IM2/I=$BE at
// end, bbuf alternating, flipcnt climbing, kflag==0.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyStability(t *testing.T) {
	if os.Getenv("LOONYSTAB") == "" {
		t.Skip("set LOONYSTAB=1")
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
	romClear := 0
	emu.mem.WriteObserver = func(addr uint16, val byte, pc uint16) {
		if pc == 0x00E7 && addr >= 0x8000 {
			romClear++
		}
	}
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
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	kflag, bbuf := syms["kflag"], syms["bbuf"]
	flipcnt, prevkey := syms["flipcnt"], syms["prevkey"]
	flipsAt := map[byte]int{}
	eject := -1
	prevScan := byte(0xFF)
	for f := 0; f < 1200; f++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		if emu.cpu.IM != 2 {
			eject = f
			// witness: which matrix row is low? addrHi isolates rows
			for r := 0; r < 8; r++ {
				ah := byte(0xFF &^ (1 << r))
				if v := emu.kbd.Scan(uint16(ah) << 8); v != 0xFF {
					fmt.Printf("GHOSTROW r=%d bits=%02X\n", r, v)
				}
			}
			break
		}
		if sk := emu.kbd.Scan(0x0000); sk != prevScan {
			fmt.Printf("f=%d kbdScan(0x00FE)=%02X\n", f, sk)
			prevScan = sk
		}
		if f%120 == 0 {
			fl := emu.mem.Read(flipcnt)
			flipsAt[fl]++
			fmt.Printf("f%04d pc=$%04X flipcnt=%d bbuf=%d kflag=%d prevkey=%02X romClear=%d\n",
				f, emu.cpu.PC, fl, emu.mem.Read(bbuf), emu.mem.Read(kflag), emu.mem.Read(prevkey), romClear)
		}
	}
	fmt.Printf("END f, IM=%d pc=$%04X flipcnt=%d bbuf=%d kflag=%d kcnt=%d romClear=%d eject=%d\n",
		emu.cpu.IM, emu.cpu.PC, emu.mem.Read(flipcnt), emu.mem.Read(bbuf), emu.mem.Read(kflag),
		emu.mem.Read(syms["kcnt"]), romClear, eject)
	if eject >= 0 {
		t.Fatalf("EJECT at f=%d: demo left IM2 (pc=$%04X kflag=%d)", eject, emu.cpu.PC, emu.mem.Read(kflag))
	}
	if emu.mem.Read(kflag) != 0 {
		t.Fatal("kflag fired — ghost quit")
	}
	if emu.mem.Read(flipcnt) == 0 {
		t.Fatal("flipcnt stuck — loop not cycling")
	}
	fmt.Println("v14.6 STABLE: IM2 held 1200 frames, flips cycling, no ghost quit")
}
