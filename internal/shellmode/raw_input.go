// Package shellmode provides raw terminal input for Shift+1 shell toggle.
package shellmode

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

// Mode represents the current input mode.
type Mode int

const (
	ModeAI    Mode = iota // Normal AI chat with tools
	ModeShell             // Direct shell command mode
)

// String returns the mode display name.
func (m Mode) String() string {
	switch m {
	case ModeAI:
		return "AI"
	case ModeShell:
		return "SHELL"
	}
	return "UNKNOWN"
}

// Manager handles mode switching.
type Manager struct {
	mode            Mode
	promptAI        string
	promptShell     string
	firstShellEnter bool
	statusCallback  func(Mode)
}

// NewManager creates a new mode manager.
func NewManager() *Manager {
	return &Manager{
		mode:            ModeAI,
		promptAI:        "\033[36m🚀\033[0m ",
		promptShell:     "\033[31m💻\033[0m ",
		firstShellEnter: true,
	}
}

// Toggle switches between AI and Shell modes.
func (m *Manager) Toggle() Mode {
	if m.mode == ModeAI {
		m.mode = ModeShell
	} else {
		m.mode = ModeAI
	}
	if m.statusCallback != nil {
		m.statusCallback(m.mode)
	}
	return m.mode
}

// SetStatusCallback sets a function to be called on mode change.
func (m *Manager) SetStatusCallback(fn func(Mode)) {
	m.statusCallback = fn
}

// FirstShellEnter returns true if user hasn't been warned yet.
func (m *Manager) FirstShellEnter() bool {
	return m.firstShellEnter
}

// ClearFirstShellEnter marks warning as shown.
func (m *Manager) ClearFirstShellEnter() {
	m.firstShellEnter = false
}

// Mode returns the current mode.
func (m *Manager) Mode() Mode {
	return m.mode
}

// Prompt returns the current prompt string.
func (m *Manager) Prompt() string {
	if m.mode == ModeShell {
		return m.promptShell
	}
	return m.promptAI
}

// ExecuteShell runs a shell command and returns the output.
func ExecuteShell(command string) (string, error) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Env = os.Environ()
	cmd.Dir, _ = os.Getwd()
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// MakeRaw puts the terminal in raw mode (exported).
func MakeRaw(fd int) (*unix.Termios, error) {
	return makeRaw(fd, 0)
}

// MakeRawVTIME puts the terminal in raw mode with a read timeout of
// vtime*100ms: Read returns after the timeout even with no input.
// Used by interactive pickers that must distinguish bare Escape from
// Escape-prefixed arrow key sequences.
func MakeRawVTIME(fd int, vtime byte) (*unix.Termios, error) {
	return makeRaw(fd, vtime)
}

func makeRaw(fd int, vtime byte) (*unix.Termios, error) {
	oldState, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return nil, err
	}

	newState := *oldState
	newState.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	newState.Oflag &^= unix.OPOST
	newState.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	newState.Cflag &^= unix.CSIZE | unix.PARENB
	newState.Cflag |= unix.CS8
	newState.Cc[unix.VMIN] = 1
	newState.Cc[unix.VTIME] = vtime

	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, &newState); err != nil {
		return nil, err
	}
	return oldState, nil
}

// Restore returns the terminal to its previous cooked mode (exported).
func Restore(fd int, state *unix.Termios) {
	if state != nil {
		unix.IoctlSetTermios(fd, unix.TIOCSETA, state)
	}
}
