//go:build !windows

package winenv

import "fmt"

func FreeDiskBytes(path string) (uint64, error) {
	return 0, fmt.Errorf("Windows disk information unavailable")
}

func DiskAttributes(path string) (*bool, *uint64) { return nil, nil }
