// repotally - a fast census of a code repository
// Copyright (C) 2026 Shamil Habeeb Nelli
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU General Public License for more details.

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const version = "1.0.0"

// lineCountCap is the largest file we read for line and TODO counting.
const lineCountCap = 2 << 20 // 2 MiB

type langStat struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	Lines int    `json:"lines"`
}

type fileStat struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type dirStat struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

type report struct {
	Root      string     `json:"root"`
	Files     int        `json:"files"`
	Dirs      int        `json:"dirs"`
	Bytes     int64      `json:"bytes"`
	Lines     int        `json:"lines"`
	Binary    int        `json:"binary_files"`
	Skipped   int        `json:"skipped_large"`
	Todos     int        `json:"todos"`
	Languages []langStat `json:"languages"`
	Biggest   []fileStat `json:"biggest_files"`
	TopDirs   []dirStat  `json:"top_directories"`
	Readme    string     `json:"readme,omitempty"`
	License   string     `json:"license,omitempty"`
	TestFiles int        `json:"test_files"`
	CI        string     `json:"ci,omitempty"`
}

// ---------------------------------------------------------------- languages

var langByExt = map[string]string{
	".go": "Go", ".py": "Python", ".js": "JavaScript", ".mjs": "JavaScript",
	".cjs": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript",
	".jsx": "JavaScript", ".c": "C", ".h": "C", ".cc": "C++", ".cpp": "C++",
	".hpp": "C++", ".rs": "Rust", ".java": "Java", ".kt": "Kotlin",
	".rb": "Ruby", ".php": "PHP", ".pl": "Perl", ".pm": "Perl",
	".cs": "C#", ".swift": "Swift", ".scala": "Scala", ".hs": "Haskell",
	".lua": "Lua", ".sh": "Shell", ".bash": "Shell", ".zsh": "Shell",
	".sql": "SQL", ".html": "HTML", ".htm": "HTML", ".css": "CSS",
	".scss": "CSS", ".md": "Markdown", ".json": "JSON", ".yaml": "YAML",
	".yml": "YAML", ".toml": "TOML", ".xml": "XML", ".txt": "Text",
	".ex": "Elixir", ".exs": "Elixir", ".erl": "Erlang", ".clj": "Clojure",
	".dart": "Dart", ".zig": "Zig", ".nim": "Nim", ".r": "R", ".jl": "Julia",
}

func langOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if l, ok := langByExt[ext]; ok {
		return l
	}
	if ext == "" {
		return "other"
	}
	return "other"
}

// ---------------------------------------------------------------- gitignore

type gitPattern struct {
	pattern string
	dirOnly bool
	negate  bool
	anchor  bool
}

// parseGitignore turns .gitignore text into patterns. Blank lines and
// comments are dropped; the rest follow the common subset: '!' negation,
// trailing '/' for directories, leading '/' to anchor at the root.
func parseGitignore(text string) []gitPattern {
	var pats []gitPattern
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := gitPattern{}
		if strings.HasPrefix(line, "!") {
			p.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			p.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			p.anchor = true
			line = strings.TrimPrefix(line, "/")
		}
		if line == "" {
			continue
		}
		p.pattern = line
		pats = append(pats, p)
	}
	return pats
}

func globMatch(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	if err != nil {
		return false
	}
	return ok
}

// ignored reports whether rel (slash separated, relative to the root) is
// ignored. The last matching pattern wins, so later '!' rules can un-ignore.
func ignored(rel string, isDir bool, pats []gitPattern) bool {
	base := path.Base(rel)
	result := false
	for _, p := range pats {
		if p.dirOnly && !isDir {
			continue
		}
		var hit bool
		switch {
		case p.anchor || strings.Contains(p.pattern, "/"):
			hit = globMatch(p.pattern, rel) || strings.HasPrefix(rel, p.pattern+"/")
		default:
			hit = globMatch(p.pattern, base)
		}
		if hit {
			result = !p.negate
		}
	}
	return result
}

// ---------------------------------------------------------------- scanning

func isBinary(head []byte) bool {
	for _, b := range head {
		if b == 0 {
			return true
		}
	}
	return false
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func countTodos(data []byte) int {
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		up := strings.ToUpper(line)
		if strings.Contains(up, "TODO") || strings.Contains(up, "FIXME") {
			n++
		}
	}
	return n
}

func isTestFile(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "_test.go"):
		return true
	case strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py"):
		return true
	case strings.HasSuffix(lower, "_test.py"):
		return true
	case strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec."):
		return true
	case strings.HasSuffix(lower, "test.java") || strings.HasSuffix(lower, "tests.cs"):
		return true
	case strings.HasSuffix(lower, "_test.rb") || strings.HasSuffix(lower, "_test.rs"):
		return true
	}
	return false
}

func readmeName(name string) bool {
	lower := strings.ToLower(name)
// Copyright (C) 2026 Shamil Habeeb Nelli
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU General Public License for more details.

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const version = "1.0.0"

// lineCountCap is the largest file we read for line and TODO counting.
const lineCountCap = 2 << 20 // 2 MiB

type langStat struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	Lines int    `json:"lines"`
}

type fileStat struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type dirStat struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

type report struct {
	Root      string     `json:"root"`
	Files     int        `json:"files"`
	Dirs      int        `json:"dirs"`
	Bytes     int64      `json:"bytes"`
	Lines     int        `json:"lines"`
	Binary    int        `json:"binary_files"`
	Skipped   int        `json:"skipped_large"`
	Todos     int        `json:"todos"`
	Languages []langStat `json:"languages"`
	Biggest   []fileStat `json:"biggest_files"`
	TopDirs   []dirStat  `json:"top_directories"`
	Readme    string     `json:"readme,omitempty"`
	License   string     `json:"license,omitempty"`
	TestFiles int        `json:"test_files"`
	CI        string     `json:"ci,omitempty"`
}

// ---------------------------------------------------------------- languages

var langByExt = map[string]string{
	".go": "Go", ".py": "Python", ".js": "JavaScript", ".mjs": "JavaScript",
	".cjs": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript",
	".jsx": "JavaScript", ".c": "C", ".h": "C", ".cc": "C++", ".cpp": "C++",
	".hpp": "C++", ".rs": "Rust", ".java": "Java", ".kt": "Kotlin",
	".rb": "Ruby", ".php": "PHP", ".pl": "Perl", ".pm": "Perl",
	".cs": "C#", ".swift": "Swift", ".scala": "Scala", ".hs": "Haskell",
	".lua": "Lua", ".sh": "Shell", ".bash": "Shell", ".zsh": "Shell",
	".sql": "SQL", ".html": "HTML", ".htm": "HTML", ".css": "CSS",
	".scss": "CSS", ".md": "Markdown", ".json": "JSON", ".yaml": "YAML",
	".yml": "YAML", ".toml": "TOML", ".xml": "XML", ".txt": "Text",
	".ex": "Elixir", ".exs": "Elixir", ".erl": "Erlang", ".clj": "Clojure",
	".dart": "Dart", ".zig": "Zig", ".nim": "Nim", ".r": "R", ".jl": "Julia",
}

func langOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if l, ok := langByExt[ext]; ok {
		return l
	}
	if ext == "" {
		return "other"
	}
	return "other"
}

// ---------------------------------------------------------------- gitignore

type gitPattern struct {
	pattern string
	dirOnly bool
	negate  bool
	anchor  bool
}

// parseGitignore turns .gitignore text into patterns. Blank lines and
// comments are dropped; the rest follow the common subset: '!' negation,
// trailing '/' for directories, leading '/' to anchor at the root.
func parseGitignore(text string) []gitPattern {
	var pats []gitPattern
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := gitPattern{}
		if strings.HasPrefix(line, "!") {
			p.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			p.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			p.anchor = true
			line = strings.TrimPrefix(line, "/")
		}
		if line == "" {
			continue
		}
		p.pattern = line
		pats = append(pats, p)
	}
	return pats
}

func globMatch(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	if err != nil {
		return false
	}
	return ok
}

// ignored reports whether rel (slash separated, relative to the root) is
// ignored. The last matching pattern wins, so later '!' rules can un-ignore.
func ignored(rel string, isDir bool, pats []gitPattern) bool {
	base := path.Base(rel)
	result := false
	for _, p := range pats {
		if p.dirOnly && !isDir {
			continue
		}
		var hit bool
		switch {
		case p.anchor || strings.Contains(p.pattern, "/"):
			hit = globMatch(p.pattern, rel) || strings.HasPrefix(rel, p.pattern+"/")
		default:
			hit = globMatch(p.pattern, base)
		}
		if hit {
			result = !p.negate
		}
	}
	return result
}

// ---------------------------------------------------------------- scanning

func isBinary(head []byte) bool {
	for _, b := range head {
		if b == 0 {
			return true
		}
	}
	return false
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := 0
	for _, b := range data {
		if b == '\n' {
			n++
		}
	}
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func countTodos(data []byte) int {
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		up := strings.ToUpper(line)
		if strings.Contains(up, "TODO") || strings.Contains(up, "FIXME") {
			n++
		}
	}
	return n
}

func isTestFile(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "_test.go"):
		return true
	case strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py"):
		return true
	case strings.HasSuffix(lower, "_test.py"):
		return true
	case strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec."):
		return true
	case strings.HasSuffix(lower, "test.java") || strings.HasSuffix(lower, "tests.cs"):
		return true
	case strings.HasSuffix(lower, "_test.rb") || strings.HasSuffix(lower, "_test.rs"):
		return true
	}
	return false
}

func readmeName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "readme")
}

func licenseName(name string) bool {
	switch strings.ToUpper(name) {
	case "LICENSE", "LICENSE.MD", "LICENSE.TXT", "COPYING", "COPYING.LESSER",
		"LICENCE", "UNLICENSE":
		return true
	}
	return false
}

func summarize(root string, useGitignore bool, top int) (*report, error) {
	rep := &report{Root: root}

	var pats []gitPattern
	if useGitignore {
		if data, err := os.ReadFile(filepath.Join(root, ".gitignore")); err == nil {
			pats = parseGitignore(string(data))
		}
	}

	langs := map[string]*langStat{}
	dirBytes := map[string]int64{}
	dirFiles := map[string]int{}
	var files []fileStat

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped, not fatal
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			if ignored(rel, true, pats) {
				return fs.SkipDir
			}
			rep.Dirs++
			return nil
		}
		if ignored(rel, false, pats) {
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		size := info.Size()

		rep.Files++
		rep.Bytes += size
		if topOf(rel) != "" {
			dirBytes[topOf(rel)] += size
			dirFiles[topOf(rel)]++
		}

		lang := langOf(d.Name())
		ls := langs[lang]
		if ls == nil {
			ls = &langStat{Name: lang}
			langs[lang] = ls
		}
		ls.Files++
		ls.Bytes += size

		files = append(files, fileStat{Path: rel, Bytes: size})

		if readmeName(d.Name()) && rep.Readme == "" && !strings.Contains(rel, "/") {
			rep.Readme = rel
		}
		if licenseName(d.Name()) && rep.License == "" && !strings.Contains(rel, "/") {
			rep.License = rel
		}
		if isTestFile(d.Name()) {
			rep.TestFiles++
		}
		if rel == ".gitlab-ci.yml" || rel == ".travis.yml" ||
			strings.HasPrefix(rel, ".github/workflows/") {
			rep.CI = rel
		}

		if size > lineCountCap {
			rep.Skipped++
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		if isBinary(head) {
			rep.Binary++
			return nil
		}
		lines := countLines(data)
		rep.Lines += lines
		ls.Lines += lines
		rep.Todos += countTodos(data)
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, ls := range langs {
		rep.Languages = append(rep.Languages, *ls)
	}
	sort.Slice(rep.Languages, func(i, j int) bool {
		if rep.Languages[i].Bytes != rep.Languages[j].Bytes {
			return rep.Languages[i].Bytes > rep.Languages[j].Bytes
		}
		return rep.Languages[i].Name < rep.Languages[j].Name
	})

	sort.Slice(files, func(i, j int) bool {
		if files[i].Bytes != files[j].Bytes {
			return files[i].Bytes > files[j].Bytes
		}
		return files[i].Path < files[j].Path
	})
	if top > 0 && len(files) > top {
		files = files[:top]
	}
	rep.Biggest = files

	for name, b := range dirBytes {
		rep.TopDirs = append(rep.TopDirs, dirStat{Path: name, Bytes: b, Files: dirFiles[name]})
	}
	sort.Slice(rep.TopDirs, func(i, j int) bool {
		if rep.TopDirs[i].Bytes != rep.TopDirs[j].Bytes {
			return rep.TopDirs[i].Bytes > rep.TopDirs[j].Bytes
		}
		return rep.TopDirs[i].Path < rep.TopDirs[j].Path
	})
	if top > 0 && len(rep.TopDirs) > top {
		rep.TopDirs = rep.TopDirs[:top]
	}

	return rep, nil
}

// topOf returns the first path segment of rel, or "" when the file sits at
// the root.
func topOf(rel string) string {
	if i := strings.Index(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

// ---------------------------------------------------------------- output

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func comma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	pre := len(s) % 3
	if pre > 0 {
		out = append(out, s[:pre]...)
		if len(s) > pre {
			out = append(out, ',')
		}
	}
	for i := pre; i < len(s); i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < len(s) {
			out = append(out, ',')
		}
	}
	return string(out)
}

func printHuman(rep *report, top int) {
	fmt.Printf("repotally %s - %s\n\n", version, rep.Root)
	fmt.Printf("%s %s in %s %s, %s, %s lines", comma(rep.Files), plural(rep.Files), comma(rep.Dirs), pluralDir(rep.Dirs),
		humanBytes(rep.Bytes), comma(rep.Lines))
	if rep.Binary > 0 {
		fmt.Printf(" (%d binary, %d too large)", rep.Binary, rep.Skipped)
	}
	fmt.Println()

	if len(rep.Languages) > 0 {
		fmt.Println("\nlanguages (by size)")
		limit := top
		if limit <= 0 || limit > len(rep.Languages) {
			limit = len(rep.Languages)
		}
		for _, l := range rep.Languages[:limit] {
			pct := 0.0
			if rep.Bytes > 0 {
				pct = float64(l.Bytes) / float64(rep.Bytes) * 100
			}
			fmt.Printf("  %-12s %4d %-5s %10s  %10s lines  %5.1f%%\n",
				l.Name, l.Files, plural(l.Files), humanBytes(l.Bytes), comma(l.Lines), pct)
		}
	}

	if len(rep.Biggest) > 0 {
		fmt.Println("\nbiggest files")
		for _, f := range rep.Biggest {
			fmt.Printf("  %10s  %s\n", humanBytes(f.Bytes), f.Path)
		}
	}

	if len(rep.TopDirs) > 0 {
		fmt.Println("\ndirectories (by size)")
		for _, d := range rep.TopDirs {
			fmt.Printf("  %10s  %4d %-5s %s/\n", humanBytes(d.Bytes), d.Files, plural(d.Files), d.Path)
		}
	}

	fmt.Printf("\nproject files: ")
	var bits []string
	bits = append(bits, yesNo("README", rep.Readme))
	bits = append(bits, yesNo("license", rep.License))
	bits = append(bits, fmt.Sprintf("tests %d %s", rep.TestFiles, plural(rep.TestFiles)))
	bits = append(bits, yesNo("CI", rep.CI))
	fmt.Println(strings.Join(bits, " · "))
	fmt.Printf("todos: %d (TODO/FIXME)\n", rep.Todos)
}

func plural(n int) string {
	if n == 1 {
		return "file"
	}
	return "files"
}

func pluralDir(n int) string {
	if n == 1 {
		return "dir"
	}
	return "dirs"
}

func yesNo(label, value string) string {
	if value == "" {
		return label + " no"
	}
	return label + " " + value
}

func main() {
	var (
		asJSON   = flag.Bool("json", false, "print the report as JSON")
		top      = flag.Int("top", 10, "how many languages, files and directories to show")
		noGit    = flag.Bool("no-gitignore", false, "ignore the repository's .gitignore")
		versionF = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: repotally [flags] [path]\n\n"+
			"flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *versionF {
		fmt.Println(version)
		return
	}

	root := "."
	if flag.NArg() > 0 {
		root = flag.Arg(0)
	}
	info, err := os.Stat(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repotally: %v\n", err)
		os.Exit(1)
	}
	if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "repotally: %s is not a directory\n", root)
		os.Exit(2)
	}

	rep, err := summarize(root, !*noGit, *top)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repotally: %v\n", err)
		os.Exit(1)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(os.Stderr, "repotally: %v\n", err)
			os.Exit(1)
		}
		return
	}
	printHuman(rep, *top)
}
