//go:build windows

package browser

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// candidates lists where Edge and then Chrome are usually installed, followed
// by the paths registered under App Paths, which cover custom locations.
func candidates() []string {
	var paths []string
	installs := []struct{ subdir, exe string }{
		{`Microsoft\Edge\Application`, "msedge.exe"},
		{`Google\Chrome\Application`, "chrome.exe"},
		{`BraveSoftware\Brave-Browser\Application`, "brave.exe"},
		{`Vivaldi\Application`, "vivaldi.exe"},
		{`Chromium\Application`, "chrome.exe"},
	}
	for _, in := range installs {
		for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
			if root != "" {
				paths = append(paths, filepath.Join(root, in.subdir, in.exe))
			}
		}
	}
	for _, in := range installs {
		paths = append(paths, appPath(in.exe)...)
	}
	return paths
}

// appPath reads the App Paths registration of exe from the machine and the
// user registry.
func appPath(exe string) []string {
	var paths []string
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if p, _, err := k.GetStringValue(""); err == nil {
			paths = append(paths, p)
		}
		k.Close()
	}
	return paths
}
