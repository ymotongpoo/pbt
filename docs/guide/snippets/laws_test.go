// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

package snippets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"go.ymotongpoo.com/pbt"
)

// snippet: partial-cleanup
type release func() error
type opener func(int) (release, error)

func cleanupProperty(openAll func(opener) ([]release, error)) pbt.Property {
	return func(t *pbt.T) {
		fail := pbt.IntRange(0, 3).Draw(t, "fail at")
		first := errors.New("open failed")
		var opened, closed, want [4]int
		for i := range want {
			t.Cover(fail == i, 1, fmt.Sprintf("open %d fails", i))
		}
		for i := range fail {
			want[i] = 1
		}
		open := func(i int) (release, error) {
			if i == fail {
				return nil, first
			}
			opened[i]++
			return func() error {
				closed[i]++
				return errors.New("close failed")
			}, nil
		}
		_, err := openAll(open)
		if !errors.Is(err, first) {
			t.Fatalf("got %v, want %v", err, first)
		}
		if opened != want || closed != want {
			t.Fatalf("opened %v, closed %v, want %v", opened, closed, want)
		}
	}
}

func TestPartialCleanup(t *testing.T) {
	pbt.Check(t, cleanupProperty(openFiles), pbt.CheckCoverage())
}

// snippet: end

func openFiles(open opener) ([]release, error) {
	var files []release
	for i := range 4 {
		closeFile, err := open(i)
		if err != nil {
			for _, closeFile := range files {
				_ = closeFile()
			}
			return nil, err
		}
		files = append(files, closeFile)
	}
	return files, nil
}

func TestPartialCleanupReport(t *testing.T) {
	// A close error stops cleanup before it reaches the remaining files.
	stopEarly := func(open opener) ([]release, error) {
		var files []release
		for i := range 4 {
			closeFile, err := open(i)
			if err != nil {
				for _, closeFile := range files {
					if closeFile() != nil {
						break
					}
				}
				return nil, err
			}
			files = append(files, closeFile)
		}
		return files, nil
	}
	report := failureReport(t, t.Name(), cleanupProperty(stopEarly), pbt.Seed(1), pbt.NoReplay())
	mustContain(t, report, "opened [1 1 0 0], closed [1 0 0 0], want [1 1 0 0]")
}

// The commands capture the harness so that the test can switch stores
// without drawing a second program.
type fileHarness struct {
	store fs.FS
	write func(name, value string) error
	reads []string
}

func (h *fileHarness) commands() pbt.CommandGen {
	check := func(_ pbt.Env, got any) error {
		if got != nil {
			return got.(error)
		}
		return nil
	}
	return pbt.Custom("file operation", func(t *pbt.T) pbt.Command {
		name := pbt.SampledFrom([]string{"a", "b"}).Draw(t, "")
		if pbt.Bool().Draw(t, "") {
			value := pbt.SampledFrom([]string{"", "x", "yz"}).Draw(t, "")
			return pbt.Command{
				Name: "write", Args: []any{name, value},
				Run:  func(pbt.Env) any { return h.write(name, value) },
				Post: check,
			}
		}
		return pbt.Command{
			Name: "read", Args: []any{name},
			Run: func(pbt.Env) any {
				data, err := fs.ReadFile(h.store, name)
				if errors.Is(err, fs.ErrNotExist) {
					h.reads = append(h.reads, "missing")
					return nil
				}
				h.reads = append(h.reads, fmt.Sprintf("%q", data))
				return err
			},
			Post: check,
		}
	})
}

// snippet: provider
func fileProperty(write func(fstest.MapFS, string, string)) pbt.Property {
	return func(t *pbt.T) {
		h := &fileHarness{}
		prog := pbt.Commands(nil, h.commands, pbt.Length(1, 12)).Draw(t, "ops")

		dir, err := os.MkdirTemp("", "files")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		h.store = os.DirFS(dir)
		h.write = func(name, value string) error {
			return os.WriteFile(filepath.Join(dir, name), []byte(value), 0600)
		}
		prog.RunSequential(t)
		disk := h.reads

		mem := fstest.MapFS{}
		h.store, h.reads = mem, nil
		h.write = func(name, value string) error {
			write(mem, name, value)
			return nil
		}
		prog.RunSequential(t)
		t.Cover(len(disk) > 0, 20, "read a file")
		if !slices.Equal(disk, h.reads) {
			t.Fatalf("disk %v, fake %v", disk, h.reads)
		}
	}
}

func TestFileAgreement(t *testing.T) {
	pbt.Check(t, fileProperty(func(mem fstest.MapFS, name, value string) {
		mem[name] = &fstest.MapFile{Data: []byte(value)}
	}), pbt.CheckCoverage())
}

// snippet: end

func TestFileAgreementReport(t *testing.T) {
	// This fake appends to an existing file instead of truncating it.
	appendFile := func(mem fstest.MapFS, name, value string) {
		if mem[name] == nil {
			mem[name] = &fstest.MapFile{}
		}
		mem[name].Data = append(mem[name].Data, value...)
	}
	report := failureReport(t, t.Name(), fileProperty(appendFile), pbt.Seed(1), pbt.NoReplay())
	mustContain(t, report, `write("b", "x")`, `write("b", "")`, `read("b")`, `disk [""], fake ["x"]`)
}

// snippet: value-work
func batchProperty(lookup func([]int, func(int) int) []int) pbt.Property {
	return func(t *pbt.T) {
		keys := pbt.SliceOfN(pbt.IntRange(0, 3), 0, 12).Draw(t, "keys")
		values := [4]int{17, 5, 0, -4}
		var calls [4]int
		fetch := func(k int) int {
			calls[k]++
			return values[k]
		}
		var want []int
		seen := map[int]bool{}
		for _, k := range keys {
			want = append(want, values[k])
			seen[k] = true
		}
		t.Cover(len(seen) < len(keys), 10, "repeated key")
		got := lookup(keys, fetch)
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for k, n := range calls {
			if n > 1 {
				t.Fatalf("fetch(%d) ran %d times, want at most 1 for result %v", k, n, got)
			}
		}
	}
}

func TestBatchLookup(t *testing.T) {
	pbt.Check(t, batchProperty(lookupBatch), pbt.CheckCoverage())
}

// snippet: end

func lookupBatch(keys []int, fetch func(int) int) []int {
	cache := map[int]int{}
	var out []int
	for _, k := range keys {
		if _, ok := cache[k]; !ok {
			cache[k] = fetch(k)
		}
		out = append(out, cache[k])
	}
	return out
}

func TestBatchLookupReport(t *testing.T) {
	uncached := func(keys []int, fetch func(int) int) []int {
		var out []int
		for _, k := range keys {
			out = append(out, fetch(k))
		}
		return out
	}
	report := failureReport(t, t.Name(), batchProperty(uncached), pbt.Seed(1), pbt.NoReplay())
	mustContain(t, report, "[]int{0, 0}", "fetch(0) ran 2 times, want at most 1 for result [17 17]")
}
