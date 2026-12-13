//go:build windows

package winenv

import (
	"syscall"
	"unsafe"
)

func FreeDiskBytes(path string) (uint64, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	r, _, e := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
	if r == 0 {
		return 0, e
	}
	return free, nil
}

// DiskAttributes distinguishes file length from the space allocated on the volume.
func DiskAttributes(path string) (sparse *bool, allocated *uint64) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if attrs, e := syscall.GetFileAttributes(p); e == nil {
		const fileAttributeSparseFile = 0x200
		v := attrs&fileAttributeSparseFile != 0
		sparse = &v
	}
	var high uint32
	low, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("GetCompressedFileSizeW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&high)))
	if uint32(low) != 0xffffffff || err == syscall.Errno(0) {
		size := uint64(high)<<32 | uint64(uint32(low))
		allocated = &size
	}
	return
}
