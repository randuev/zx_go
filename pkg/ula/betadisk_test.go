package ula

import (
	"testing"

	"github.com/conorarmstrong/zx_go/pkg/betadisk"
	"github.com/conorarmstrong/zx_go/pkg/keyboard"
	"github.com/conorarmstrong/zx_go/pkg/memory"
	"github.com/conorarmstrong/zx_go/pkg/roms"
)

// The ULA routes the Beta ports to the FDC while the TR-DOS ROM is paged in,
// AND (matching fitted real hardware) whenever a disk is mounted — the Pentagon
// boot menu scans $1F/$FF for disk presence long before any TR-DOS ROM pages
// $0000, so "silent until paged" deadlocks that gate. With NO disk mounted the
// interface stays silent and $1F (Kempston) and friends fall through unchanged.
func TestULARoutesBetaPortsWhenActive(t *testing.T) {
	dir := "test_roms_beta"
	createTestROMs(t, dir)
	defer cleanupTestROMs(dir)
	mem, err := memory.New(dir, roms.Model48K)
	if err != nil {
		t.Fatalf("memory.New: %v", err)
	}
	mem.EnableBeta(make([]byte, memory.PageSize))
	u := New(mem, keyboard.New())

	bd := betadisk.NewInterface()
	bd.FDC.Mount(0, betadisk.NewImage(80, 2))
	u.SetBetaDisk(bd)

	// Diskless + inactive: silent passthrough (Kempston $1F untouched).
	bare := betadisk.NewInterface()
	u2 := New(mem, keyboard.New())
	u2.SetBetaDisk(bare)
	mem.SetBetaActive(false)
	if _, handled := u2.ReadPort(0x001F); handled {
		t.Error("$1F read claimed by a diskless Beta while ROM not paged in")
	}

	// Mounted + inactive (Pentagon boot-menu state): reads are claimed —
	// the FDC answers the disk-presence probe.
	mem.SetBetaActive(false)
	if _, handled := u.ReadPort(0x001F); !handled {
		t.Error("$1F read NOT claimed by mounted Beta while ROM not paged in (Pentagon menu gate)")
	}

	// Active: writes reach the FDC (Restore raises INTRQ visible on
	// $FF bit 7), and the FDC ports are claimed.
	mem.SetBetaActive(true)
	u.WritePort(0x001F, 0x00) // Restore
	st, handled := u.ReadPort(0x00FF)
	if !handled {
		t.Fatal("$FF read not claimed by Beta while active")
	}
	if st&0x80 == 0 {
		t.Error("INTRQ (bit 7) not set after Restore routed through the ULA")
	}
}

// A full sector read flows through the ULA's port dispatch end-to-end.
func TestULABetaSectorReadEndToEnd(t *testing.T) {
	dir := "test_roms_beta2"
	createTestROMs(t, dir)
	defer cleanupTestROMs(dir)
	mem, err := memory.New(dir, roms.Model48K)
	if err != nil {
		t.Fatalf("memory.New: %v", err)
	}
	mem.EnableBeta(make([]byte, memory.PageSize))
	mem.SetBetaActive(true)
	u := New(mem, keyboard.New())

	img := betadisk.NewImage(80, 2)
	want := make([]byte, betadisk.SectorSize)
	for i := range want {
		want[i] = byte(i ^ 0x33)
	}
	if err := img.WriteSector(0, 0, 1, want); err != nil {
		t.Fatal(err)
	}
	bd := betadisk.NewInterface()
	bd.FDC.Mount(0, img)
	u.SetBetaDisk(bd)

	u.WritePort(0x00FF, 0x10|0x04) // drive 0, side 0, no reset
	u.WritePort(0x005F, 1)         // sector 1
	u.WritePort(0x001F, 0x80)      // Read Sector
	for i := range want {
		got, _ := u.ReadPort(0x007F)
		if got != want[i] {
			t.Fatalf("byte %d via ULA ports = %02X, want %02X", i, got, want[i])
		}
	}
}
