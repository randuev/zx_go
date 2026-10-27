package main

// loony_art_test.go — LOONY=1: dump baked word sprites from RAM as ASCII.
import (
	"fmt"
	"os"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyArt(t *testing.T) {
	if os.Getenv("LOONY") == "" {
		t.Skip("set LOONY=1")
	}
	tapRaw, _ := os.ReadFile("/root/nerve-workspace/demos/loony/loony.tap")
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
	for i, v := range coreData {
		emu.mem.Write(coreAddr+uint16(i), v)
	}
	art := func(addr uint16, w, h int, label string) {
		fmt.Println("==", label, "==")
		for r := 0; r < h; r++ {
			s := ""
			for c := 0; c < w; c++ {
				if emu.mem.Read(addr+uint16(r*w+c)) != 0 {
					s += "#"
				} else {
					s += "."
				}
			}
			fmt.Println(s)
		}
	}
	art(0x8e25, 11, 33, "WORDLOONY 11x33")
	art(0x8f90, 8, 14, "WORDBERLIN 8x14")
}
