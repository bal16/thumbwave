//go:build linux

package dualsense

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

func openLinuxUHIDDevice() (io.ReadWriteCloser, error) {
	f, err := os.OpenFile("/dev/uhid", os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/uhid: %w", err)
	}
	return f, nil
}
