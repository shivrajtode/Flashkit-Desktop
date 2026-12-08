//go:build windows

package settings

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// lowRAM reports whether the PC has less than 4 GiB of physical
// RAM, using GlobalMemoryStatusEx. Used once, on first run, to
// auto-enable Low-end mode on old / low-RAM desktops. Any error
// means "not low RAM" — the toggle in Settings still works.
func lowRAM() bool {
	var st struct {
		Length               uint32
		MemoryLoad           uint32
		TotalPhys            uint64
		AvailPhys            uint64
		TotalPageFile        uint64
		AvailPageFile        uint64
		TotalVirtual         uint64
		AvailVirtual         uint64
		AvailExtendedVirtual uint64
	}
	st.Length = uint32(unsafe.Sizeof(st))
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	proc := kernel32.NewProc("GlobalMemoryStatusEx")
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 {
		return false
	}
	return st.TotalPhys < 4<<30
}
