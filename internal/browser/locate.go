// Package browser drives the Edge or Chrome already installed on the machine
// over the DevTools protocol, for pages that only show their images after
// running JavaScript.
package browser

import (
	"errors"
	"os"
)

// ErrNotFound means neither Edge nor Chrome is installed where we look.
var ErrNotFound = errors.New("no browser found: this site needs Microsoft Edge or Google Chrome installed")

// Locate returns the path of the first installed browser, preferring Edge.
// The candidate paths are platform specific; see locate_windows.go.
func Locate() (string, error) {
	return firstExisting(candidates(), isFile)
}

func firstExisting(paths []string, exists func(string) bool) (string, error) {
	for _, p := range paths {
		if p != "" && exists(p) {
			return p, nil
		}
	}
	return "", ErrNotFound
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
