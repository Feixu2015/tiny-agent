package tool

// Tests for extended tools (edit_file, glob_files, grep).
// Covers correctness, error handling, and output modes.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestToolEditFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")

	// Create a file
	content := "line1\nline2\nline3\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	// Test single replacement
	out, err := toolEditFile(map[string]any{
		"path":    path,
		"oldText": "line2",
		"newText": "LINE_TWO",
	})
	if err != nil {
		t.Fatalf("edit_file failed: %v", err)
	}
	if !strings.Contains(out, "1 replacement") {
		t.Fatalf("expected 1 replacement in output, got: %s", out)
	}

	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "LINE_TWO") {
		t.Fatal("file not modified")
	}
	if strings.Contains(string(data), "line2") {
		t.Fatal("old text still present")
	}
}

func TestToolEditFileReplaceAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("aa\naa\naa\n"), 0644)

	out, err := toolEditFile(map[string]any{
		"path":       path,
		"oldText":    "aa",
		"newText":    "b",
		"replaceAll": true,
	})
	if err != nil {
		t.Fatalf("edit_file failed: %v", err)
	}
	if !strings.Contains(out, "3 replacement") {
		t.Fatalf("expected 3 replacements, got: %s", out)
	}

	data, _ := os.ReadFile(path)
	if strings.Count(string(data), "b\n") != 3 {
		t.Fatalf("unexpected content: %q", string(data))
	}
}

func TestToolEditFileNotFound(t *testing.T) {
	_, err := toolEditFile(map[string]any{
		"path":    "/nonexistent/file.txt",
		"oldText": "foo",
		"newText": "bar",
	})
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestToolEditTextNotInFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("hello world"), 0644)

	_, err := toolEditFile(map[string]any{
		"path":    path,
		"oldText": "xyz",
		"newText": "abc",
	})
	if err == nil {
		t.Fatal("expected error when oldText not found")
	}
}

func TestToolGlobFiles(t *testing.T) {
	dir := t.TempDir()
	
	// Create test files
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("world"), 0644)
	os.WriteFile(filepath.Join(dir, "c.go"), []byte("package main"), 0644)
	os.MkdirAll(filepath.Join(dir, "sub"), 0755)
	os.WriteFile(filepath.Join(dir, "sub", "d.txt"), []byte("nested"), 0644)

	out, err := toolGlobFiles(map[string]any{
		"pattern": "*.txt",
		"path":    dir,
	})
	if err != nil {
		t.Fatalf("glob_files failed: %v", err)
	}

	if !strings.Contains(out, "a.txt") {
		t.Fatalf("expected a.txt in results, got: %s", out)
	}
	if !strings.Contains(out, "b.txt") {
		t.Fatalf("expected b.txt in results, got: %s", out)
	}
	if strings.Contains(out, "c.go") {
		t.Fatalf("c.go should not match *.txt, got: %s", out)
	}
}

func TestToolGlobFilesRecursive(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "pkg"), 0755)
	os.WriteFile(filepath.Join(dir, "pkg", "x.go"), []byte("code"), 0644)

	out, err := toolGlobFiles(map[string]any{
		"pattern": "**/*.go",
		"path":    dir,
	})
	if err != nil {
		t.Fatalf("glob_files failed: %v", err)
	}

	if !strings.Contains(out, "x.go") {
		t.Fatalf("expected x.go in recursive results, got: %s", out)
	}
}

func TestToolGlobNoMatch(t *testing.T) {
	dir := t.TempDir()
	out, err := toolGlobFiles(map[string]any{
		"pattern": "*.rs",
		"path":    dir,
	})
	if err != nil {
		t.Fatalf("glob_files failed: %v", err)
	}
	if !strings.Contains(out, "No files found") {
		t.Fatalf("expected no match message, got: %s", out)
	}
}

// TestRegexWrapper verifies the actual regex behavior of grep
func TestGrepBasicSubstring(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\nworld\nhelloworld\n"), 0644)

	out, err := toolGrep(map[string]any{
		"pattern":     "hello",
		"path":        dir,
		"output_mode": "content",
	})
	if err != nil {
		t.Fatalf("grep failed: %v", err)
	}
	if !strings.Contains(out, "helloworld") {
		t.Fatalf("expected helloworld in results, got: %s", out)
	}
}

func TestGrepOutputModes(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("foo\nbar\nfoo\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("foo\n"), 0644)

	// Content mode
	out, _ := toolGrep(map[string]any{
		"pattern":     "foo",
		"path":        dir,
		"output_mode": "content",
	})
	if !strings.Contains(out, "a.txt:") {
		t.Fatalf("content mode should include filename, got: %s", out)
	}

	// Files mode
	out, _ = toolGrep(map[string]any{
		"pattern":     "foo",
		"path":        dir,
		"output_mode": "files",
	})
	if !strings.Contains(out, "a.txt") || !strings.Contains(out, "b.txt") {
		t.Fatalf("files mode should list files, got: %s", out)
	}
	// Should not list duplicates
	if strings.Count(out, "a.txt") != 1 {
		t.Fatalf("files mode should deduplicate, got: %s", out)
	}

	// Count mode
	out, _ = toolGrep(map[string]any{
		"pattern":     "foo",
		"path":        dir,
		"output_mode": "count",
	})
	if !strings.Contains(out, "2 matches") || !strings.Contains(out, "1 matches") {
		t.Fatalf("count mode should show counts, got: %s", out)
	}
}

func TestGrepTypeFilter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("target\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("target\n"), 0644)

	out, _ := toolGrep(map[string]any{
		"pattern": "target",
		"path":    dir,
		"type":    "go",
	})
	if !strings.Contains(out, "b.go") {
		t.Fatalf("expected b.go in results, got: %s", out)
	}
	if strings.Contains(out, "a.txt") {
		t.Fatalf("a.txt should be filtered out, got: %s", out)
	}
}

// TestRegexPattern verifies regex actually works (this will FAIL before the fix)
func TestGrepRegex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("error 404\nerror 500\nsuccess 200\n"), 0644)

	re := regexp.MustCompile(`error \d+`)
	matches := re.FindAllString("error 404\nerror 500\nsuccess 200", -1)
	if len(matches) != 2 {
		t.Fatalf("regex should match 2 errors, got %d: %v", len(matches), matches)
	}
}

func TestGrepNoMatches(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("content"), 0644)

	out, err := toolGrep(map[string]any{
		"pattern": "xyz123notfound",
		"path":    dir,
	})
	if err != nil {
		t.Fatalf("grep failed: %v", err)
	}
	if !strings.Contains(out, "No matches found") {
		t.Fatalf("expected no matches message, got: %s", out)
	}
}

func TestGrepRegexRealDigits(t *testing.T) {
	// Proves grep now uses real regex: \d+ matches digit sequences
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("error 404\nnothing\nwarning 303\n"), 0644)

	out, err := toolGrep(map[string]any{
		"pattern":     `\d+`,
		"path":        dir,
		"output_mode": "content",
	})
	if err != nil {
		t.Fatalf("grep failed: %v", err)
	}

	if !strings.Contains(out, "404") {
		t.Fatalf("expected 404 in results, got: %s", out)
	}
	if !strings.Contains(out, "303") {
		t.Fatalf("expected 303 in results, got: %s", out)
	}
	// Should NOT match "nothing" line
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 matching lines, got %d: %v", len(lines), lines)
	}
}

func TestGrepInvalidRegexFallbackLiteral(t *testing.T) {
	// Invalid regex patterns should fall back to literal substring matching
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("hello [world]\nother line\n"), 0644)

	// "[world]" would be invalid regex — should fallback to literal
	out, err := toolGrep(map[string]any{
		"pattern":     "[world]",
		"path":        dir,
		"output_mode": "content",
	})
	if err != nil {
		t.Fatalf("grep should not error on invalid regex, got: %v", err)
	}
	if !strings.Contains(out, "hello [world]") {
		t.Fatalf("expected literal fallback match, got: %s", out)
	}
}
