// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package pbt

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// persistHeader is the first line of a saved test case. The version suffix
// lets the format change later.
const persistHeader = "go.ymotongpoo.com/pbt v1"

func (r *runner) saveDir() string {
	return filepath.Join(r.cfg.testdata, sanitizeName(r.tb.Name()))
}

// sanitizeName turns a test name into a relative path. Subtests become
// subdirectories; characters outside a conservative set become underscores.
func sanitizeName(name string) string {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		var b strings.Builder
		for _, c := range p {
			switch {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-', c == '.':
				b.WriteRune(c)
			default:
				b.WriteByte('_')
			}
		}
		s := b.String()
		if s == "" || s == "." || s == ".." {
			s = "_" + s
		}
		parts[i] = s
	}
	return filepath.Join(parts...)
}

// encodeCase serializes a test case. The comment lines carry the drawn
// values for readers and HealthStale; the size and choices drive replay.
func encodeCase(t *T) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s\n", persistHeader)
	fmt.Fprintf(&b, "size %d\n", t.size)
	for _, d := range t.draws {
		fmt.Fprintf(&b, "# %s\n", strings.ReplaceAll(formatDraw(d), "\n", " "))
	}
	b.WriteString("choices")
	for i, c := range t.choices {
		if i%16 == 0 {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.FormatUint(c, 10))
	}
	b.WriteByte('\n')
	return b.Bytes()
}

func decodeCase(data []byte) (size int, choices []uint64, err error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<24)
	if !sc.Scan() || sc.Text() != persistHeader {
		return 0, nil, fmt.Errorf("missing header %q", persistHeader)
	}
	inChoices := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "size "):
			size, err = strconv.Atoi(strings.TrimPrefix(line, "size "))
			if err != nil {
				return 0, nil, fmt.Errorf("bad size line %q", line)
			}
		case line == "choices":
			inChoices = true
		case inChoices:
			for _, f := range strings.Fields(line) {
				c, err := strconv.ParseUint(f, 10, 64)
				if err != nil {
					return 0, nil, fmt.Errorf("bad choice %q", f)
				}
				choices = append(choices, c)
			}
		default:
			return 0, nil, fmt.Errorf("unexpected line %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		return 0, nil, err
	}
	if !inChoices {
		return 0, nil, fmt.Errorf("no choices section")
	}
	return size, choices, nil
}

func caseFileName(size int, choices []uint64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d\n", size)
	for _, c := range choices {
		fmt.Fprintf(h, "%d ", c)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func (r *runner) save(t *T) (string, error) {
	dir := r.saveDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := caseFileName(t.size, t.choices)
	if r.cfg.maxFailures > 1 {
		identity := sha256.Sum256([]byte(t.failKey))
		name += "-" + hex.EncodeToString(identity[:8])
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, encodeCase(t), 0o644); err != nil {
		return "", err
	}
	if r.output != nil {
		r.output.paths[t.failKey] = path
	}
	return path, nil
}

// replayFile runs a saved case and records its outcome. It returns nil if
// the file could not be read or decoded.
func (r *runner) replayFile(path, source string) *T {
	r.tb.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		r.invalidReplay(path, source, "cannot read", err)
		return nil
	}
	size, choices, err := decodeCase(data)
	if err != nil {
		r.invalidReplay(path, source, "skipping", err)
		return nil
	}
	t := r.newCase(choices, size, nil)
	t.savedReplay = true
	r.runCase(t)
	saved := jsonSavedCase{Path: path, Source: source, Stale: r.checkStale(path, data, t)}
	switch {
	case t.discarded:
		saved.Status = "discarded"
	case t.failed:
		saved.Status = "fails"
		saved.Identity = t.failKey
	default:
		saved.Status = "passes"
	}
	r.recordSavedCase(saved)
	if r.output != nil && (source == "replay" || saved.Status == "fails") {
		r.output.paths[t.failKey] = path
	}
	if source == "replay" {
		switch saved.Status {
		case "passes":
			r.tb.Logf("[pbt] replayed %s: the property passes on it", path)
		case "discarded":
			message := "the case was discarded"
			if t.discardReason != "" {
				message += " (" + t.discardReason + ")"
			}
			r.tb.Logf("[pbt] replayed %s: %s", path, message)
		}
	} else if r.cfg.verbose && saved.Status == "passes" {
		r.tb.Logf("[pbt] saved counterexample %s passes; go test replays it until the file is deleted", path)
	}
	return t
}

func (r *runner) invalidReplay(path, source, action string, err error) {
	r.tb.Helper()
	r.recordSavedCase(jsonSavedCase{Path: path, Source: source, Status: "invalid", Error: err.Error()})
	if source == "replay" {
		r.outputStatus("error")
		r.tb.Errorf("[pbt] cannot replay %s: %v", path, err)
	} else {
		r.tb.Logf("[pbt] %s %s: %v", action, path, err)
	}
}

func (r *runner) recordSavedCase(saved jsonSavedCase) {
	if r.cfg.reportJSON != "" {
		r.output.report.SavedCases = append(r.output.report.SavedCases, saved)
	}
}

// replaySaved runs the testdata cases up to the failure limit and returns
// the case that reached it. When stopped, it only lists the remaining files
// for the JSON report.
func (r *runner) replaySaved(stopped bool) (failure *T, failurePath string) {
	r.tb.Helper()
	if r.cfg.noReplay || (stopped && r.cfg.reportJSON == "") {
		return nil, ""
	}
	dir := r.saveDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ""
	}
	explicitPath := comparablePath(r.cfg.replayFile)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if r.cfg.replayFile != "" && comparablePath(path) == explicitPath {
			continue
		}
		if stopped {
			r.recordSavedCase(jsonSavedCase{Path: path, Source: "testdata", Status: "not_replayed"})
			continue
		}
		t := r.replayFile(path, "testdata")
		if t == nil || t.discarded || !t.failed {
			continue
		}
		if r.cfg.maxFailures > 1 {
			r.collectSavedFailure(t, path)
			if len(r.failures) < r.cfg.maxFailures {
				continue
			}
		}
		if r.cfg.reportJSON == "" {
			return t, path
		}
		failure, failurePath = t, path
		stopped = true
	}
	return failure, failurePath
}

// comparablePath makes a relative and an absolute spelling of one file
// compare equal, so that a file given to -pbt.replay is not replayed twice.
func comparablePath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}
