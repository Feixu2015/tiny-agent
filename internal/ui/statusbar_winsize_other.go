//go:build !unix && !windows

package ui

func getWinsize(fd int) (rows, cols int, ok bool) {
	return 0, 0, false
}
