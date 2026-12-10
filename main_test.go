// repotally tests - run with: go test ./...
// GPL-3.0-or-later, see COPYING. Copyright (C) 2026 Shamil Habeeb Nelli.

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLangOf(t *testing.T) {
	cases := map[string]string{
		"main.go":      "Go",
		"app.py":       "Python",
		"index.js":     "JavaScript",
		"widget.tsx":   "TypeScript",
		"engine.cpp":   "C++",
		"Main.java":    "Java",
		"script.pl":    "Perl",
		"README.md":    "Markdown",
		"Makefile":     "other",
		"data.unknown": "other",
	}
	for name, want := range cases {
		if got := langOf(name); got != want {
			t.Errorf("langOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	cases := map[int64]string{
		0:               "0 B",
		999:             "999 B",
		1024:            "1.0 KB",
		1536:            "1.5 KB",
		1024 * 1024:     "1.0 MB",
		5 * 1024 * 1024: "5.0 MB",
	}
	for in, want := range cases {
		if got := humanBytes(in); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestComma(t *testing.T) {
	cases := map[int]string{
		0:       "0",
		42:      "42",
		999:     "999",
		1000:    "1,000",
		12345:   "12,345",
		1234567: "1,234,567",
	}
	for in, want := range cases {
		if got := comma(in); got != want {
			t.Errorf("comma(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestCountLines(t *testing.T) {
	cases := map[string]int{
		"":         0,
		"one line": 1,
		"a\nb":     2,
		"a\nb\n":   2,
		"a\n\nb\n": 3,
	}
	for in, want := range cases {
		if got := countLines([]byte(in)); got != want {
			t.Errorf("countLines(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestCountTodos(t *testing.T) {
	src := "# TODO: write tests\nfunc x() {}\n// FIXME later\n// todo in caps\n// nothing here\n"
	if got := countTodos([]byte(src)); got != 3 {
		t.Fatalf("countTodos = %d, want 3", got)
	}
}

func TestIsBinary(t *testing.T) {
	if isBinary([]byte("plain text")) {
		t.Error("plain text reported as binary")
	}
	if !isBinary([]byte{0x7f, 0x45, 0x4c, 0x00, 0x01}) {
		t.Error("null byte not detected as binary")
	}
}

func TestIsTestFile(t *testing.T) {
	yes := []string{"main_test.go", "test_app.py", "app_test.py",
		"foo.test.js", "bar.spec.ts", "UserTest.java", "thing_test.rb"}
	no := []string{"main.go", "app.py", "testing.md", "contest.js"}
	for _, n := range yes {
		if !isTestFile(n) {
			t.Errorf("isTestFile(%q) = false, want true", n)
		}
	}
	for _, n := range no {
		if isTestFile(n) {
			t.Errorf("isTestFile(%q) = true, want false", n)
		}
	}
}

func TestParseGitignoreAndIgnored(t *testing.T) {
	pats := parseGitignore("# comment\n\nnode_modules/\n*.log\n/build\n!keep.log\n")
	if len(pats) != 4 {
		t.Fatalf("parsed %d patterns, want 4", len(pats))
	}
	cases := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{"node_modules", true, true},
		{"node_modules", false, false}, // dir-only pattern
		{"src/app.log", false, true},
		{"keep.log", false, false}, // negated later
		{"build", true, true},      // anchored at root
		{"src/build", true, false}, // not anchored path
		{"src/main.go", false, false},
	}
	for _, c := range cases {
		if got := ignored(c.rel, c.isDir, pats); got != c.want {
			t.Errorf("ignored(%q, dir=%v) = %v, want %v", c.rel, c.isDir, got, c.want)
		}
	}
}

func TestTopOf(t *testing.T) {
	if got := topOf("src/main.go"); got != "src" {
		t.Errorf("topOf = %q, want src", got)
	}
	if got := topOf("main.go"); got != "" {
		t.Errorf("topOf = %q, want empty", got)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSummarize(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "main.go"), "package main\n\n// TODO: real work\nfunc main() {}\n")
	write(t, filepath.Join(dir, "main_test.go"), "package main\nimport \"testing\"\nfunc TestX(t *testing.T) {}\n")
	write(t, filepath.Join(dir, "README.md"), "# demo\n")
	write(t, filepath.Join(dir, "COPYING"), "license text\n")
	write(t, filepath.Join(dir, ".gitignore"), "build/\n*.tmp\n")
	write(t, filepath.Join(dir, "build", "junk.o"), "binaryish\n")
	write(t, filepath.Join(dir, "notes.tmp"), "temp\n")
	write(t, filepath.Join(dir, "src", "app.py"), "print('hi')\nprint('there')\n")
	write(t, filepath.Join(dir, ".github", "workflows", "ci.yml"), "on: push\n")
	write(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")

	rep, err := summarize(dir, true, 10)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 7 {
		t.Errorf("files = %d, want 7 (git, build and .tmp excluded)", rep.Files)
	}
	if rep.Readme != "README.md" {
		t.Errorf("readme = %q", rep.Readme)
	}
	if rep.License != "COPYING" {
		t.Errorf("license = %q", rep.License)
	}
	if rep.TestFiles != 1 {
		t.Errorf("test files = %d, want 1", rep.TestFiles)
	}
	if rep.CI == "" {
		t.Error("CI workflow not detected")
	}
	if rep.Todos != 1 {
		t.Errorf("todos = %d, want 1", rep.Todos)
	}
	if len(rep.Languages) == 0 || rep.Languages[0].Name != "Go" {
		t.Errorf("top language = %+v, want Go", rep.Languages)
	}
	if len(rep.Biggest) == 0 {
		t.Error("no biggest files reported")
	}
	if len(rep.TopDirs) == 0 {
		t.Error("no directory breakdown")
	}

	// without gitignore support the excluded files come back
	rep2, err := summarize(dir, false, 10)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Files != 9 {
		t.Errorf("files without gitignore = %d, want 9", rep2.Files)
	}
}

func TestSummarizeSkipsGit(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".git", "config"), "x\n")
	write(t, filepath.Join(dir, "a.txt"), "hello\n")
	rep, err := summarize(dir, true, 5)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 1 {
		t.Errorf("files = %d, want 1 (.git skipped)", rep.Files)
	}
}
