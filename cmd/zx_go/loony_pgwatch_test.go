package main

// loony_pgwatch_test.go — LOONY=1: v13.5 flip proof. Tape-block load, run
// frames, hook every write to $7FFD-paging OUTI (watch pg writes via the
// memory port — instead hook writes to pgbuf + sample $C000/$4000 bank banks
// alternation by reading A at pg PC). Simpler: watch-writes tx = loop alive,
// then diff consecutive LIVE displayed-bank reads every frame.
import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/roms"
)

func TestLoonyPgWatch(t *testing.T) {
	if os.Getenv("LOONY") == "" { t.Skip("set LOONY=1") }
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
	if err != nil { t.Fatal(err) }
	emu.paused.Store(false)
	emu.cpu.HaltWakeOnInt = true // v14 halt-first loop: INT must wake halt
	for i := 0; i < 220; i++ { runOneFrameHeadless(emu, roms.ModelPlus2) }
	for i, v := range coreData { emu.mem.Write(coreAddr+uint16(i), v) }
	sent := uint16(0x7D00)
	emu.mem.Write(sent, 0x76)
	emu.mem.Write(0xFF55, byte(sent))
	emu.mem.Write(0xFF56, byte(sent>>8))
	emu.cpu.SP = 0xFF55
	emu.cpu.PC = coreAddr
	emu.cpu.Halted = false
	emu.cpu.IFF1, emu.cpu.IFF2 = false, false
	emu.cpu.IM = 1
	hist := map[uint32]int{}
	rec := false
	emu.mem.SetRAMWriteHook(func(bank int, addr uint16, val byte) {
		if !rec { return }
		off := addr
		if (bank == 5 || bank == 7) && off < 0x1800 {
			hist[uint32(emu.cpu.PC)<<8|uint32(bank)]++
			if pcCount := hist[uint32(emu.cpu.PC)<<8|uint32(bank)]; pcCount <= 4 && bank == 7 {
				win := emu.mem.Read(uint16(0x4000 + off))
				w8 := emu.mem.Read(uint16(0xC000 + off))
				fmt.Printf("W b7 off=$%04X val=$%02X @4000+off=$%02X @C000+off=$%02X pc=$%04X\n", off, val, win, w8, emu.cpu.PC)
			}
		}
	})
	loopPC := syms["loop"]
	flipPC := syms["flipnow"]
	loops := 0
	_ = hist
	flips := 0
	emu.cpu.BreakpointCheck = func(pc uint16) bool {
		if pc == loopPC { loops++ }
		if pc == flipPC {
			flips++
			if flips <= 6 {
				fmt.Printf("FLIP#%d t=%d bbuf=%d bbk=%02X A=%02X\n", flips, emu.mem.Read(syms["t"]), emu.mem.Read(syms["bbuf"]), emu.mem.Read(syms["bbk"]), emu.cpu.A)
			}
		}
		
		return false
	}
	// displayed-bank census every frame
	var prevBuf []byte
	streak, maxStreak := 0, 0
	for fr := 0; fr < 80; fr++ {
		if fr == 30 { rec = true }
		if fr == 34 { rec = false }
		runOneFrameHeadless(emu, roms.ModelPlus2)
		buf := make([]byte, 6144)
		for k := range buf {
			y := k / 32
			c := k % 32
			buf[k] = emu.mem.Read(uint16(0x4000 + ((y & 7) << 8) + ((y & 0x38) << 2) + ((y & 0xC0) << 5) + c))
		}
		d := 0
		if prevBuf != nil {
			for k := range buf {
				if buf[k] != prevBuf[k] { d++ }
			}
			if d == 0 { streak++; if streak > maxStreak { maxStreak = streak } } else { streak = 0 }
		}
		prevBuf = buf
		if fr%10 == 0 {
			b4, bC := -9, -9
			type bankAter interface{ BankAt(uint16) int }
			if ba, ok := interface{}(emu.mem).(bankAter); ok {
				b4 = ba.BankAt(0x4000)
				bC = ba.BankAt(0xC000)
			}
			lit := 0
			for k := range buf {
				if buf[k] != 0 { lit++ }
			}
			fmt.Printf("FR%d banks4000=%d banksC000=%d lit=%d t=%d bbuf=%d pgbuf=%02X\n", fr, b4, bC, lit, emu.mem.Read(syms["t"]), emu.mem.Read(syms["bbuf"]), emu.mem.Read(syms["pgbuf"]))
		}
	}
	type kv struct{k uint32; v int}
	arr := make([]kv,0,len(hist))
	for k,v := range hist { arr = append(arr, kv{k,v}) }
	for i:=0;i<len(arr);i++ { for j:=i+1;j<len(arr);j++ { if arr[j].v>arr[i].v { arr[i],arr[j]=arr[j],arr[i] } } }
	fmt.Printf("SCRWRITE hist top12 (pc<<8|bank):\n")
	for n:=0;n<12&&n<len(arr);n++ {
		pc := uint16(arr[n].k>>8); bank := byte(arr[n].k)
		var ob [4]byte
		for k:=0;k<4;k++ { ob[k]=emu.mem.Read(pc+uint16(k)) }
		fmt.Printf("  pc=$%04X bank=%d n=%5d op=%02X %02X %02X %02X\n", pc, bank, arr[n].v, ob[0],ob[1],ob[2],ob[3])
	}
	fmt.Printf("PGWATCH loops=%d flips=%d maxStreak=%d t=%d tx=%d\n", loops, flips, maxStreak, emu.mem.Read(syms["t"]), emu.mem.Read(syms["tx"]))
	if maxStreak >= 8 { t.Errorf("DISPLAY FROZEN (no repaint across loop passes): maxStreak=%d", maxStreak) }
}
