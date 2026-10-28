package main

// loony_border_test.go — LOONYBORDER=1: native tape-boot, then on every
// executed frame record the border nibble the ULA would drive (last OUT to
// $FE) so we can decode Seva's "white — flashing or solid?" from telemetry.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyBorder(t *testing.T) {
	if os.Getenv("LOONYBORDER") == "" {
		t.Skip("set LOONYBORDER=1")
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
	emu.cpu.HaltWakeOnInt = true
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
		}
	}
	if !landed {
		t.Fatal("no land")
	}
	loopPC := syms["loop"]
	// border state machine: track last OUT to $FE per loop pass
	hist := map[byte]int{}
	var seq []string
	pass := 0
	// poll bcol+bbuf+mile at every loop head; that's the value the loop
	// will drive to $FE on its next OUT.
	steps := 0
	for pass < 60 && steps < 6000000 {
		if emu.cpu.PC == loopPC {
			bc := emu.mem.Read(syms["bcol"]) & 7
			hist[bc]++
			if pass < 40 {
				seq = append(seq, fmt.Sprintf("%d:%d", pass, bc))
			}
			pass++
		}
		emu.cpu.StepInstructionWithIRQ()
		steps++
	}
	fmt.Printf("BORDER loop-pass border nibble hist: ")
	for c := 0; c < 8; c++ {
		fmt.Printf("c%d=%d ", c, hist[byte(c)])
	}
	fmt.Println()
	fmt.Printf("seq40: %v\n", seq)
	fmt.Printf("passes=%d distinct=%d", pass, len(hist))
	if len(hist) == 1 {
		fmt.Println(" => SOLID single border color (NOT flashing)")
	} else {
		fmt.Println(" => cycling/flashing")
	}
}
