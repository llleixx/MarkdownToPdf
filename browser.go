package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func findBrowser(name string) (string, error) {
	if name != "" && name != "msedge" && name != "chrome" {
		return exec.LookPath(name)
	}
	browsers := []struct {
		alias, windows, mac string
		commands            []string
	}{
		{"msedge", "Microsoft/Edge/Application/msedge.exe", "Microsoft Edge", []string{"msedge", "microsoft-edge", "microsoft-edge-stable"}},
		{"chrome", "Google/Chrome/Application/chrome.exe", "Google Chrome", []string{"chrome", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"}},
	}
	// Prefer the Chrome/Chromium install on Linux. Edge can be present
	// without a working sandbox helper, including on hosted Ubuntu images.
	if runtime.GOOS == "linux" {
		slices.Reverse(browsers)
	}
	for _, b := range browsers {
		if name != "" && name != b.alias {
			continue
		}
		var candidates []string
		switch runtime.GOOS {
		case "windows":
			for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
				if root := os.Getenv(key); root != "" {
					candidates = append(candidates, filepath.Join(root, b.windows))
				}
			}
		case "darwin":
			apps := []string{b.mac}
			if b.alias == "chrome" {
				apps = append(apps, "Chromium")
			}
			for _, app := range apps {
				appPath := filepath.Join("Applications", app+".app", "Contents", "MacOS", app)
				candidates = append(candidates, filepath.Join("/", appPath))
				if home, err := os.UserHomeDir(); err == nil {
					candidates = append(candidates, filepath.Join(home, appPath))
				}
			}
		}
		for _, candidate := range append(candidates, b.commands...) {
			if path, err := exec.LookPath(candidate); err == nil {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("could not find Edge, Chrome or Chromium; use --browser with an executable path")
}

func fileURL(path string) string {
	path = filepath.ToSlash(path)
	u := url.URL{Scheme: "file", Path: path}
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(path, "//") {
			host, rest, _ := strings.Cut(path[2:], "/")
			u.Host, u.Path = host, "/"+rest
		} else {
			u.Path = "/" + path
		}
	}
	return u.String()
}

type result struct {
	OK       bool   `json:"ok"`
	Images   int    `json:"images"`
	Formulas int    `json:"formulas"`
	Diagrams int    `json:"diagrams"`
	Error    string `json:"error,omitempty"`
}

// Use the editor's actual preview, including its theme loader and print styles.
// Pass the Markdown as JSON data, never as HTML or executable JavaScript.
const renderJS = `(async ({source, theme, css, base, title}) => {
 document.title = title;
 await setTheme(theme);
 if (css) {
  await new Promise((resolve,reject) => {
   const link = document.createElement('link');
   link.rel = 'stylesheet';
   link.href = css;
   link.onload = resolve;
   link.onerror = () => reject(new Error('Cannot load ' + css));
   document.head.append(link);
  });
 }
 return renderMarkdown(document.getElementById('write'),source,{
  resolveImage: src => src ? new URL(src, base).href : ''
 });
})`

func render(parent context.Context, preview, input string, o options) ([]byte, result, error) {
	var stats result
	source, err := os.ReadFile(input)
	if err != nil {
		return nil, stats, err
	}
	args, err := json.Marshal(map[string]string{
		"source": strings.TrimPrefix(string(source), "\ufeff"), "theme": o.theme, "css": o.css,
		"base": fileURL(input), "title": filepath.Base(input),
	})
	if err != nil {
		return nil, stats, err
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	// Windows compatibility shims can make Edge relaunch outside the CDP pipe.
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, "__COMPAT_LAYER")
	})
	ctx, closeBrowser := chromedp.NewContext(ctx, chromedp.WithAllocatorOptions(
		chromedp.NoInheritEnv, chromedp.Env(env...),
		chromedp.ExecPath(o.browser), chromedp.Flag("allow-file-access-from-files", true),
	))
	defer closeBrowser()
	if _, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: "print"}); err != nil {
		return nil, stats, fmt.Errorf("start browser: %w", err)
	}
	defer chromedp.Cancel(ctx)
	if err := chromedp.Do(ctx, chromedp.Navigate(preview)); err != nil {
		return nil, stats, err
	}
	stats, err = chromedp.Run(ctx, chromedp.Evaluate[result](renderJS+"("+string(args)+")", chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, stats, err
	}
	if !stats.OK {
		return nil, stats, fmt.Errorf("rendering failed: %s", stats.Error)
	}
	pdf, err := chromedp.Call(ctx, page.PrintToPDF, page.PrintToPDFParams{
		PrintBackground: new(true), PreferCSSPageSize: new(true), DisplayHeaderFooter: new(false),
		GenerateDocumentOutline: new(true), GenerateTaggedPDF: new(true),
	})
	if err != nil {
		return nil, stats, err
	}
	if !bytes.HasPrefix(pdf.Data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf.Data), []byte("%%EOF")) {
		return nil, stats, fmt.Errorf("browser returned an incomplete PDF")
	}
	return pdf.Data, stats, nil
}
