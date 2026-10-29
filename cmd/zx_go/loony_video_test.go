package main

// loony_video_test.go — LOONYVIDEO=1: RECORD WHAT THE SCREEN ACTUALLY SHOWS.
// Seva 2026-10-29: "record the video yourself and see by yourself that
// rendering is broken". Every prior gate proved numbers; nobody LOOKED.
// Native tape-boot the shipped tap (same tape), land (IM2+I=$BE), then at
// every halt-park (frame boundary, post-flip) read the DISPLAYED bank through
// the $4000 window, decode full color (bitmap + attrs), save numbered PNGs.
// Frames go to /tmp/loony_video/; ffmpeg there assembles loony.mp4/gif.
import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

var videoPal = [15][3]byte{
	{0, 0, 0}, {0, 0, 215}, {215, 0, 0}, {215, 0, 215},
	{0, 215, 0}, {0, 215, 215}, {215, 215, 0}, {215, 215, 215},
	{0, 0, 255}, {0, 255, 255}, {255, 0, 255}, {0, 255, 0},
	{255, 255, 255}, {255, 255, 255}, {255, 255, 255},
}

func TestLoonyVideo(t *testing.T) {
	if os.Getenv("LOONYVIDEO") == "" {
		t.Skip("set LOONYVIDEO=1")
	}
	os.MkdirAll("/tmp/loony_video", 0o755)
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
		if emu.cpu.IM == 2 && emu.cpu.I == 0xBE {
			landed = true
			emu.kbd.PressMatrixKey(6, 0x01, false)
		}
	}
	if !landed {
		t.Fatal("native land never happened")
	}
	lp := syms["loop"]
	t.Logf("landed: loop=$%04X pc=$%04X", lp, emu.cpu.PC)

	// Full-color frame: displayed bank visible through the $4000 window.
	// bitmap $4000..$57FF, attrs $5800..$5AFF — read live through MMU.
	shot := func(path string) {
		img := image.NewRGBA(image.Rect(0, 0, 256, 192))
		var bmp [0x1800]byte
		var att [768]byte
		for i := 0; i < 0x1800; i++ {
			bmp[i] = emu.mem.Read(uint16(0x4000 + i))
		}
		for i := 0; i < 768; i++ {
			att[i] = emu.mem.Read(uint16(0x5800 + i))
		}
		for y := 0; y < 192; y++ {
			off := uint16((y>>6)*0x800 + (y&7)*0x100 + ((y>>3)&7)*0x20)
			for c := 0; c < 32; c++ {
				b := bmp[off+uint16(c)]
				at := att[(y>>3)*32+c]
				ink := videoPal[at&7]
				if at&0x40 != 0 {
					ink = videoPal[8+(at&7)]
				}
				pap := videoPal[(at>>3)&7]
				for px := 0; px < 8; px++ {
					if b&(1<<(7-uint(px))) != 0 {
						img.Set(c*8+px, y, color.RGBA{ink[0], ink[1], ink[2], 255})
					} else {
						img.Set(c*8+px, y, color.RGBA{pap[0], pap[1], pap[2], 255})
					}
				}
			}
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, img)
		f.Close()
	}

	captured := 0
	wants := 40
	haltPC := uint16(0xFFFF)
	for o := 0; o < 0x24; o++ {
		if emu.mem.Read(lp+uint16(o)) == 0x76 {
			haltPC = lp + uint16(o) + 1
			break
		}
	}
	if haltPC == 0xFFFF {
		t.Fatal("no halt in loop prologue")
	}
	t.Logf("halt at $%04X (park pc=$%04X)", haltPC-1, haltPC)
	for fr := 0; fr < 4000 && captured < wants; fr++ {
		runOneFrameHeadless(emu, roms.ModelPlus2)
		// park = frame boundary AFTER flip: halt in our loop, IM2 alive
		if emu.cpu.PC == haltPC && emu.cpu.Halted && emu.cpu.IM == 2 {
			path := fmt.Sprintf("/tmp/loony_video/f%03d.png", captured)
			shot(path)
			captured++
			if captured%10 == 0 {
				t.Logf("captured %d/%d t=$%02X mmu4=%02X", captured, wants, emu.mem.Read(syms["t"]), emu.mem.GetMMU(2))
			}
		}
	}
	if captured < 10 {
		t.Fatalf("only captured %d frames — loop never parks? pc=$%04X halted=%v", captured, emu.cpu.PC, emu.cpu.Halted)
	}
	t.Logf("video frames captured: %d (parked-halt boundaries, displayed bank)", captured)
	// assemble
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		exec.Command("ffmpeg", "-y", "-framerate", "25", "-i", "/tmp/loony_video/f%03d.png",
			"-pix_fmt", "yuv420p", "/tmp/loony_video/loony.mp4").Run()
		exec.Command("ffmpeg", "-y", "-framerate", "25", "-i", "/tmp/loony_video/f%03d.png",
			"-vf", "fps=12,scale=512:-1:flags=neighbor", "/tmp/loony_video/loony.gif").Run()
		t.Logf("assembled /tmp/loony_video/loony.mp4 + loony.gif")
	}
}
