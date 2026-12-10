<p align="center">
  <img src="logo.svg" alt="repotally logo" width="140">
</p>

<h1 align="center">repotally</h1>

<p align="center">A fast census of any repository: size, languages, lines, biggest files, TODOs and whether the boring essentials are there.</p>

## Why

`du -sh` tells you how big a repo is. `cloc` needs a Perl install and a lot of
flags. Neither answers the questions I actually ask when I open a repo I don't
know: what is this mostly made of, where did the bytes go, are there tests and
a license, how much unfinished work is marked TODO?

repotally answers all of that in one command, from one static binary:

```
$ repotally ~/code/go-gram

98 files in 15 dirs, 3.8 MB, 133,200 lines (2 binary, 0 too large)

languages (by size)
  Go             86 files     3.6 MB     131,702 lines   96.4%
  other           8 files   114.8 KB         860 lines    3.0%
  Python          2 files    18.4 KB         477 lines    0.5%
  Markdown        1 file      6.3 KB         149 lines    0.2%

biggest files
    212.5 KB  raw/types_02.go
    190.7 KB  raw/types_10.go

directories (by size)
      3.3 MB    31 files  raw/
    151.3 KB    30 files  gogram/

project files: README README.md · license COPYING · tests 21 files · CI .github/workflows/ci.yml
todos: 199 (TODO/FIXME)
```

## Install

```
git clone https://github.com/shamilhabeebnelli/repotally
cd repotally
make
sudo make install
```

Any Go 1.21+ toolchain. No dependencies outside the standard library.

## Usage

```
repotally [flags] [path]     # path defaults to .
```

| flag | meaning |
| --- | --- |
| `--top N` | how many languages, files and directories to show (default 10) |
| `--json` | print the report as JSON, for scripts |
| `--no-gitignore` | count everything, including what the repo ignores |
| `--version` | print the version |

The JSON output has the same numbers, so it can feed a dashboard:

```
$ repotally --json --top 3 . | jq '.languages[0].name, .todos'
```

## What it counts

- **files, dirs, bytes, lines**: everything except `.git`, and except paths the
  repository's own `.gitignore` excludes (turn that off with `--no-gitignore`).
- **languages**: by file extension, ranked by bytes, with file and line counts.
  Unknown extensions land in `other` so nothing is silently dropped.
- **biggest files** and **directories**: where the bytes actually are.
- **todos**: lines containing `TODO` or `FIXME`.
- **project files**: a README, a license (LICENSE/COPYING), test files by common
  naming patterns, and a CI workflow.

Binary files are detected by a NUL byte and counted but not line-counted. Files
over 2 MiB are counted for size but skipped for lines and TODOs, so pointing it
at a repo with a big checked-in asset stays fast.

## Tests

```
make test
```

Unit tests cover the language map, byte and number formatting, line and TODO
counting, binary detection, test-file and license detection, the `.gitignore`
pattern matcher, and full scans of a generated tree (with and without ignore
rules).

## License

GPL-3.0-or-later and LGPL-3.0-or-later, see [COPYING](COPYING) and
[COPYING.lesser](COPYING.lesser). Copyright (C) 2026 Shamil Habeeb Nelli.
