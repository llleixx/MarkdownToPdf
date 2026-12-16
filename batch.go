package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type job struct{ input, output string }
type plan struct {
	jobs            []job
	destinations    map[string]int
	single          bool
	skipped, failed int
}

func key(path string) string {
	// Protect outputs on the default case-insensitive Windows and macOS volumes.
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

func (p *plan) fail(path string, err error) {
	fmt.Fprintf(os.Stderr, "Failed %s: %v\n", path, err)
	p.failed++
}

func planJobs(inputs []string, o options) (plan, error) {
	p := plan{destinations: make(map[string]int)}
	if len(inputs) == 1 {
		fi, err := os.Stat(inputs[0])
		if err != nil {
			return p, err
		}
		p.single = fi.Mode().IsRegular()
	}
	explicit := strings.EqualFold(filepath.Ext(o.output), ".pdf")
	if explicit && !p.single {
		return p, errors.New("a .pdf output requires one input file")
	}
	if o.output != "" {
		dest, err := filepath.Abs(o.output)
		if err != nil {
			return p, err
		}
		o.output = dest
	}
	seen := make(map[string]bool)
	add := func(path, relative string) {
		if seen[key(path)] {
			fmt.Println("Skipped duplicate:", path)
			p.skipped++
			return
		}
		seen[key(path)] = true
		out := path
		if explicit {
			out = o.output
		} else {
			if o.output != "" {
				out = filepath.Join(o.output, relative)
			}
			out = strings.TrimSuffix(out, filepath.Ext(out)) + ".pdf"
		}
		p.jobs = append(p.jobs, job{path, out})
		p.destinations[key(out)]++
	}
	for _, input := range inputs {
		root, err := filepath.Abs(input)
		if err != nil {
			p.fail(input, err)
			continue
		}
		info, err := os.Stat(root)
		if err != nil {
			p.fail(input, err)
			continue
		}
		if info.Mode().IsRegular() {
			add(root, info.Name())
			continue
		}
		if !info.IsDir() {
			p.fail(input, errors.New("expected a regular file or directory"))
			continue
		}
		found := false
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != root && !o.recurse {
				return fs.SkipDir
			}
			if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			found = true
			add(path, rel)
			return nil
		})
		if err != nil {
			p.fail(input, err)
		} else if !found {
			fmt.Println("Skipped empty folder:", input)
			p.skipped++
		}
	}
	// An explicit input might itself be another job's proposed output.
	for _, j := range p.jobs {
		if seen[key(j.output)] {
			p.destinations[key(j.output)]++
		}
	}
	return p, nil
}

func exportAll(ctx context.Context, inputs []string, o options) error {
	p, err := planJobs(inputs, o)
	if err != nil {
		return err
	}
	var preview string
	succeeded := 0
	for _, j := range p.jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.destinations[key(j.output)] > 1 {
			p.fail(j.input, fmt.Errorf("output collision: %s", j.output))
			continue
		}
		if fi, err := os.Lstat(j.output); err == nil {
			if !fi.Mode().IsRegular() {
				p.fail(j.output, errors.New("destination is not a regular file"))
				continue
			}
			if !o.overwrite {
				if p.single {
					return fmt.Errorf("%s already exists; use --overwrite to replace it", j.output)
				}
				fmt.Println("Skipped existing PDF:", j.output)
				p.skipped++
				continue
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			p.fail(j.output, err)
			continue
		}
		if preview == "" {
			o.browser, err = findBrowser(o.browser)
			if err != nil {
				return err
			}
			dir, err := os.MkdirTemp("", "mdpdf-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if err := os.CopyFS(dir, site); err != nil {
				return err
			}
			preview = fileURL(filepath.Join(dir, "web", "preview.html"))
		}
		if err := os.MkdirAll(filepath.Dir(j.output), 0755); err != nil {
			p.fail(j.output, err)
			continue
		}
		pdf, stats, err := render(ctx, preview, j.input, o)
		if err != nil {
			p.fail(j.input, err)
			continue
		}
		if err := commitPDF(j.output, pdf, o.overwrite); err != nil {
			p.fail(j.output, err)
			continue
		}
		fmt.Println("Exported:", j.output)
		if p.single {
			json.NewEncoder(os.Stdout).Encode(stats)
		}
		succeeded++
	}
	if !p.single {
		fmt.Printf("Summary: %d succeeded, %d skipped, %d failed.\n", succeeded, p.skipped, p.failed)
	}
	if p.failed > 0 {
		return fmt.Errorf("%d export(s) failed", p.failed)
	}
	return nil
}

// Stage on the destination volume. Never replace a file that appeared
// during rendering unless the caller explicitly requested replacement.
func commitPDF(path string, data []byte, overwrite bool) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".mdpdf-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if overwrite {
		return os.Rename(file.Name(), path)
	}
	return publishNew(file.Name(), path)
}
