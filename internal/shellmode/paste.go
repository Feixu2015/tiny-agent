// Package shellmode provides raw terminal input for Shift+1 shell toggle.
package shellmode

import (
	"bytes"
	"io"
)

// Bracketed paste mode sequences (https://en.wikipedia.org/wiki/Bracketed-paste).
const (
	enableBracketedPaste  = "\x1b[?2004h"
	disableBracketedPaste = "\x1b[?2004l"

	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// PastePlaceholder is substituted for newlines inside a bracketed paste so
// the line editor sees a single line. RestorePaste converts it back.
const PastePlaceholder = '␤'

// EnableBracketedPaste turns on bracketed paste mode in the terminal.
func EnableBracketedPaste(w io.Writer) {
	io.WriteString(w, enableBracketedPaste)
}

// DisableBracketedPaste turns bracketed paste mode back off.
func DisableBracketedPaste(w io.Writer) {
	io.WriteString(w, disableBracketedPaste)
}

// pasteReader wraps a terminal input stream and rewrites bracketed-paste
// content: the start/end markers are dropped and embedded newlines are
// replaced with PastePlaceholder so a multi-line paste arrives as one line.
type pasteReader struct {
	r       io.Reader
	inPaste bool
	carry   []byte // partial escape sequence held across reads
}

// NewPasteReader wraps r with bracketed-paste handling.
func NewPasteReader(r io.Reader) io.Reader {
	return &pasteReader{r: r}
}

func (p *pasteReader) Read(out []byte) (int, error) {
	if len(p.carry) > 0 {
		n := copy(out, p.carry)
		p.carry = p.carry[n:]
		return n, nil
	}
	buf := make([]byte, 4096)
	n, err := p.r.Read(buf)
	if n <= 0 {
		return n, err
	}
	data := buf[:n]
	var processed []byte
	for len(data) > 0 {
		if p.inPaste {
			end := bytes.Index(data, []byte(pasteEnd))
			if end < 0 {
				// No terminator yet; hold back a possible partial end marker.
				keep := 0
				if len(data) >= len(pasteEnd) {
					keep = len(pasteEnd) - 1
				} else {
					for i := 1; i <= len(data); i++ {
						if bytes.HasPrefix([]byte(pasteEnd), data[len(data)-i:]) {
							keep = i
						}
					}
				}
				processed = appendPaste(processed, data[:len(data)-keep])
				p.carry = append(p.carry, data[len(data)-keep:]...)
				break
			}
			processed = appendPaste(processed, data[:end])
			data = data[end+len(pasteEnd):]
			p.inPaste = false
			continue
		}
		start := bytes.Index(data, []byte(pasteStart))
		if start < 0 {
			processed = append(processed, data...)
			break
		}
		processed = append(processed, data[:start]...)
		data = data[start+len(pasteStart):]
		p.inPaste = true
	}
	n = copy(out, processed)
	if len(processed) > n {
		p.carry = append(p.carry, processed[n:]...)
	}
	return n, err
}

// appendPaste appends paste content with newlines replaced by the placeholder.
func appendPaste(dst, src []byte) []byte {
	for _, b := range src {
		if b == '\n' || b == '\r' {
			dst = append(dst, string(PastePlaceholder)...)
		} else {
			dst = append(dst, b)
		}
	}
	return dst
}

// RestorePaste converts pasted placeholders back into real newlines.
func RestorePaste(s string) string {
	return string(bytes.ReplaceAll([]byte(s), []byte(string(PastePlaceholder)), []byte("\n")))
}
