//go:build windows

package dedup

import (
	"testing"

	"golang.org/x/sys/windows"
)

func isHiddenFile(t *testing.T, path string) bool {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("UTF16PtrFromString(%q): %v", path, err)
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		t.Fatalf("GetFileAttributes(%q): %v", path, err)
	}
	return attrs&windows.FILE_ATTRIBUTE_HIDDEN != 0
}
