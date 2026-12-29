// Command apply_patch applies a unified diff using only the Go
// standard library, so verification never depends on git, patch or
// python3 being present in the container image.
//
// Usage: go run audit/apply_patch.go <target-dir> <patch-file>
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type hunk struct {
	oldStart int
	lines    []string
}

type filePatch struct {
	oldPath string
	newPath string
	hunks   []hunk
}

func stripPrefix(p string) string {
	p = strings.TrimSpace(p)
	if p == "/dev/null" {
		return p
	}
	if i := strings.Index(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func parse(data string) ([]filePatch, error) {
	var patches []filePatch
	var cur *filePatch
	var curHunk *hunk
	for _, line := range strings.SplitAfter(data, "\n") {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "diff --git "):
			patches = append(patches, filePatch{})
			cur = &patches[len(patches)-1]
			curHunk = nil
		case strings.HasPrefix(line, "--- "):
			if cur == nil {
				patches = append(patches, filePatch{})
				cur = &patches[len(patches)-1]
			}
			cur.oldPath = stripPrefix(strings.TrimPrefix(line, "--- "))
			curHunk = nil
		case strings.HasPrefix(line, "+++ "):
			if cur == nil {
				return nil, fmt.Errorf("+++ without ---")
			}
			cur.newPath = stripPrefix(strings.TrimPrefix(line, "+++ "))
			curHunk = nil
		case strings.HasPrefix(line, "@@ "):
			if cur == nil {
				return nil, fmt.Errorf("hunk without file header")
			}
			// @@ -oldStart,oldCount +newStart,newCount @@
			fields := strings.Fields(line)
			if len(fields) < 3 {
				return nil, fmt.Errorf("bad hunk header %q", line)
			}
			oldSpec := strings.TrimPrefix(fields[1], "-")
			startStr := strings.Split(oldSpec, ",")[0]
			start, err := strconv.Atoi(startStr)
			if err != nil {
				return nil, fmt.Errorf("bad hunk start %q", line)
			}
			cur.hunks = append(cur.hunks, hunk{oldStart: start})
			curHunk = &cur.hunks[len(cur.hunks)-1]
		default:
			if curHunk != nil && len(line) > 0 && strings.ContainsRune(" +-\\", rune(line[0])) {
				curHunk.lines = append(curHunk.lines, line)
			}
		}
	}
	if len(patches) == 0 {
		return nil, fmt.Errorf("no file patches found")
	}
	return patches, nil
}

func applyOne(target string, fp filePatch) error {
	var src []string
	if fp.oldPath != "/dev/null" {
		raw, err := os.ReadFile(filepath.Join(target, fp.oldPath))
		if err != nil {
			return err
		}
		src = strings.SplitAfter(string(raw), "\n")
		// SplitAfter leaves a trailing empty element; drop it and
		// remember lines keep their own newline.
		if len(src) > 0 && src[len(src)-1] == "" {
			src = src[:len(src)-1]
		}
	}
	var out []string
	pos := 0 // index into src, 0-based
	for _, h := range fp.hunks {
		start := h.oldStart - 1
		if fp.oldPath == "/dev/null" {
			start = 0
		}
		if start < pos || start > len(src) {
			return fmt.Errorf("%s: hunk start %d out of order", fp.newPath, h.oldStart)
		}
		out = append(out, src[pos:start]...)
		pos = start
		for _, line := range h.lines {
			if line == "" {
				continue
			}
			body := line[1:] + "\n"
			switch line[0] {
			case ' ':
				if pos >= len(src) || src[pos] != body {
					return fmt.Errorf("%s: context mismatch near line %d", fp.newPath, pos+1)
				}
				out = append(out, src[pos])
				pos++
			case '-':
				if pos >= len(src) || src[pos] != body {
					return fmt.Errorf("%s: removal mismatch near line %d", fp.newPath, pos+1)
				}
				pos++
			case '+':
				out = append(out, body)
			case '\\':
				// "\ No newline at end of file": trim the newline
				// added for the previous output line.
				if len(out) > 0 {
					out[len(out)-1] = strings.TrimSuffix(out[len(out)-1], "\n")
				}
			}
		}
	}
	out = append(out, src[pos:]...)
	if fp.newPath == "/dev/null" {
		return os.Remove(filepath.Join(target, fp.oldPath))
	}
	dest := filepath.Join(target, fp.newPath)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, []byte(strings.Join(out, "")), 0o644)
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: apply_patch <target-dir> <patch-file>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	patches, err := parse(string(raw))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, fp := range patches {
		if err := applyOne(os.Args[1], fp); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
