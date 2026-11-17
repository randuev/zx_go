// disrom — disassemble a raw binary blob at a given origin.
//
//	disrom FILE START [OUT] [COUNT] [--bytes]
//
// FILE  : raw bin (ROM dump, tap block, extracted slice)
// START : load address, hex with $ or 0x, or plain hex
// OUT   : output file ("-" = stdout; default "-"? no — default disrom.out? keep explicit)
// COUNT : bytes to disassemble (default: to EOF of the region we can read, i.e.
//         from START to end of FILE when START is inside FILE; 0 = whole file)
// --bytes: the disassembler already prints the byte column; this flag is a
//          no-op kept for CLI stability.
//
// Reads memory through one bounds-checked byte reader, so holes read as
// $00 rather than crashing — same contract as the debugger's readFunc.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/conorarmstrong/zx_go/pkg/debugger"
)

func parseAddr(s string) (uint16, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "$"), "0x")
	v, err := strconv.ParseUint(s, 16, 16)
	if err != nil {
		return 0, err
	}
	return uint16(v), nil
}

func main() {
	args := os.Args[1:]
	// strip flags
	flags := map[string]bool{}
	var pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			flags[strings.ToLower(strings.TrimPrefix(a, "--"))] = true
		} else {
			pos = append(pos, a)
		}
	}
	if len(pos) < 2 {
		fmt.Fprintln(os.Stderr, "usage: disrom FILE START [OUT|-] [COUNT] [--wrap]")
		os.Exit(2)
	}
	data, err := os.ReadFile(pos[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "disrom:", err)
		os.Exit(1)
	}
	start, err := parseAddr(pos[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "disrom: bad START", pos[1])
		os.Exit(1)
	}
	outPath := "-"
	if len(pos) >= 3 {
		outPath = pos[2]
	}
	count := 0 // 0 = until end of readable region
	if len(pos) >= 4 {
		c, err := strconv.Atoi(pos[3])
		if err != nil || c < 0 {
			fmt.Fprintln(os.Stderr, "disrom: bad COUNT", pos[3])
			os.Exit(1)
		}
		count = c
	}
	read := func(a uint16) byte {
		// Map the 16-bit address space onto the file assuming the file
		// is loaded AT start. Addresses outside [start, start+len) read
		// $00 (a hole), unless --wrap maps them modulo the span we have.
		var off int
		if a >= start {
			off = int(a) - int(start)
		} else if flags["wrap"] {
			off = int(a) + (0x10000 - int(start))
		} else {
			off = int(a) - int(start)
		}
		if off < 0 || off >= len(data) {
			return 0
		}
		return data[off]
	}
	limit := len(data)
	if count > 0 && count < limit {
		limit = count
	}
	out := os.Stdout
	if outPath != "-" {
		f, err := os.Create(outPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "disrom:", err)
			os.Exit(1)
		}
		defer f.Close()
		out = f
	}
	addr := start
	consumed := 0
	for consumed < limit {
		line := debugger.Disassemble(read, addr, 1)[0]
		n := len(line.Bytes)
		if n == 0 {
			n = 1 // never spin on an opcode the decoder reports as 0 bytes
		}
		fmt.Fprintln(out, line.String())
		addr += uint16(n)
		consumed += n
	}
}
