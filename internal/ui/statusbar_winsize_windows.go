//go:build windows

package ui

import "golang.org/x/sys/windows"

func getWinsize(fd int) (rows, cols int, ok bool) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &info); err != nil {
		return 0, 0, false
	}
	return int(info.Window.Bottom - info.Window.Top + 1),
		int(info.Window.Right - info.Window.Left + 1),
		true
}
