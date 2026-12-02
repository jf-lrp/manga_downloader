//go:build !windows

package dedup

import "testing"

func isHiddenFile(t *testing.T, path string) bool {
	t.Helper()
	return false
}
