//go:build !windows

package dedup

func hideFile(string) error         { return nil }
func prepareOverwrite(string) error { return nil }
