package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func fixture(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLinuxBrowserSelection(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux browser search order")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, name := range []string{"microsoft-edge", "chromium"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"": "chromium", "msedge": "microsoft-edge", "chrome": "chromium"} {
		got, err := findBrowser(name)
		if err != nil || got != filepath.Join(dir, want) {
			t.Errorf("findBrowser(%q) = %q, %v; want %s", name, got, err, want)
		}
	}
}

func TestPlan(t *testing.T) {
	root := t.TempDir()
	a := fixture(t, filepath.Join(root, "a.md"), "")
	b := fixture(t, filepath.Join(root, "sub", "a.MD"), "")
	fixture(t, filepath.Join(root, "other.txt"), "")
	out := filepath.Join(t.TempDir(), "pdfs")
	p, err := planJobs([]string{root}, options{output: out})
	if err != nil || len(p.jobs) != 1 || p.jobs[0].input != a {
		t.Fatalf("shallow: %+v %v", p, err)
	}
	p, err = planJobs([]string{root, b}, options{output: out, recurse: true})
	if err != nil || len(p.jobs) != 2 || p.skipped != 1 || p.jobs[1].output != filepath.Join(out, "sub", "a.pdf") {
		t.Fatalf("recursive: %+v %v", p, err)
	}
	if _, err := planJobs([]string{root}, options{output: "bad.pdf"}); err == nil {
		t.Error("folder accepted a single PDF output")
	}
	dest := fixture(t, filepath.Join(out, "a.pdf"), "previous")
	if err := run(t.Context(), []string{a, b, "-o", out, "--overwrite"}); err == nil {
		t.Error("collision accepted")
	}
	assertContents(t, dest, "previous")
}

func assertContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("unexpected file at %s: %v", path, err)
	}
}

func TestPublish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.pdf")
	if err := commitPDF(path, []byte("old"), false); err != nil {
		t.Fatal(err)
	}
	if err := commitPDF(path, []byte("new"), false); err == nil {
		t.Fatal("replaced a concurrent writer")
	}
	assertContents(t, path, "old")
	if err := commitPDF(path, []byte("new"), true); err != nil {
		t.Fatal(err)
	}
	assertContents(t, path, "new")
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatalf("unremoved temporary file: %v %v", files, err)
	}
}

func TestEmbeddedEditor(t *testing.T) {
	for _, name := range []string{"web/index.html", "web/preview.html"} {
		data, err := site.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllSubmatch(data, -1) {
			path := filepath.ToSlash(filepath.Join("web", string(ref[1])))
			if _, err := fs.Stat(site, path); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	handler := http.FileServerFS(site)
	for path, want := range map[string]int{"/web/": 200, "/render.js": 200, "/themes/night.css": 200, "/tests/html.md": 404, "/go.mod": 404} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s returned %d, want %d", path, w.Code, want)
		}
	}
}

// Run the real executable away from the source tree, with only the fixtures.
func TestExecutable(t *testing.T) {
	binary := os.Getenv("MDPDF_TEST_EXE")
	if binary == "" {
		t.Skip("set MDPDF_TEST_EXE to test a built binary with Edge or Chrome")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "笔记 #100%")
	for _, name := range []string{"html.md", "math.md", "extensions.md", "diagrams.md", "test.svg"} {
		data, err := os.ReadFile(filepath.Join("tests", name))
		if err != nil {
			t.Fatal(err)
		}
		fixture(t, filepath.Join(dir, name), string(data))
	}
	invoke := func(t *testing.T, code int, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	for _, tc := range []struct {
		name, theme                string
		images, formulas, diagrams int
	}{
		{"html", "github", 1, 2, 0}, {"math", "newsprint", 0, 10, 0},
		{"extensions", "pixyll", 0, 3, 0}, {"diagrams", "night", 0, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := invoke(t, 0, tc.name+".md", "-t", tc.theme)
			lines := strings.Split(output, "\n")
			var r result
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &r); err != nil || !r.OK || r.Images != tc.images || r.Formulas != tc.formulas || r.Diagrams != tc.diagrams {
				t.Fatal(output)
			}
			pdf, err := os.ReadFile(filepath.Join(dir, tc.name+".pdf"))
			if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("/Outlines")) {
				t.Fatalf("missing PDF or outline: %v", err)
			}
		})
	}
	invoke(t, 1, "html.md")
	t.Run("recursive batch", func(t *testing.T) {
		fixture(t, filepath.Join(dir, "notes", "top.md"), "# Top")
		fixture(t, filepath.Join(dir, "notes", "sub", "top.md"), "# Nested")
		output := invoke(t, 0, "notes", "-r", "-o", "pdfs")
		if !strings.Contains(output, "2 succeeded, 0 skipped, 0 failed") {
			t.Fatal(output)
		}
		for _, rel := range []string{"top.pdf", "sub/top.pdf"} {
			pdf, err := os.ReadFile(filepath.Join(dir, "pdfs", rel))
			if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				t.Fatalf("invalid output %s: %v", rel, err)
			}
		}
		output = invoke(t, 0, "notes", "-r", "-o", "pdfs")
		if !strings.Contains(output, "0 succeeded, 2 skipped, 0 failed") {
			t.Fatal(output)
		}
	})
	fixture(t, filepath.Join(dir, "bad.md"), `$\definitelyInvalidCommand$`)
	fixture(t, filepath.Join(dir, "missing.md"), "![missing](missing.png)")
	fixture(t, filepath.Join(dir, "custom.css"), "@page { size: A5; }")
	old := fixture(t, filepath.Join(dir, "out", "bad.pdf"), "previous")
	output := invoke(t, 1, "bad.md", "missing.md", "html.md", "html.md", "-o", "out", "--overwrite", "--css", "custom.css", "-t", "whitey")
	if !strings.Contains(output, "1 succeeded, 1 skipped, 2 failed") {
		t.Fatal(output)
	}
	assertContents(t, old, "previous")
	if _, err := os.Stat(filepath.Join(dir, "out", "html.pdf")); err != nil {
		t.Fatal(err)
	}
}
