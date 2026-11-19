package shellmode

import (
	"io"
	"strings"
	"testing"
)

func TestPasteReaderMultiLine(t *testing.T) {
	input := "abc\x1b[200~line1\nline2\r\nline3\x1b[201~def"
	pr := NewPasteReader(strings.NewReader(input))
	out, err := io.ReadAll(pr)
	if err != nil {
		t.Fatal(err)
	}
	want := "abcline1␤line2␤␤line3def"
	if string(out) != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestPasteReaderSplitAcrossReads(t *testing.T) {
	input := "\x1b[200~he" + "llo\nwor" + "ld\x1b[201~"
	pr := NewPasteReader(strings.NewReader(input))
	out, err := io.ReadAll(pr)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "hello␤world" {
		t.Fatalf("got %q", out)
	}
}

func TestPasteReaderNoPaste(t *testing.T) {
	pr := NewPasteReader(strings.NewReader("plain text\nmore"))
	out, _ := io.ReadAll(pr)
	if string(out) != "plain text\nmore" {
		t.Fatalf("got %q", out)
	}
}

func TestRestorePaste(t *testing.T) {
	if got := RestorePaste("a␤b"); got != "a\nb" {
		t.Fatalf("got %q", got)
	}
}
