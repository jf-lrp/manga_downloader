//go:build windows

package dedup

import (
	"os"

	"golang.org/x/sys/windows"
)

func hideFile(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(p, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
}

func prepareOverwrite(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return nil
	}
	cleaned := attrs &^ (windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_READONLY)
	if cleaned == 0 {
		cleaned = windows.FILE_ATTRIBUTE_NORMAL
	}
	if cleaned != attrs {
		if err := windows.SetFileAttributes(p, cleaned); err != nil {
			return err
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
