// Command mdpdf exports Markdown through the same preview page as GitHub Pages.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"
)

var version = "dev"

// Include runtime assets and notices, never npm's build tree or local documents.
//
//go:embed index.html web/*.html web/*.css web/*.js render.js themes
//go:embed assets/vendor/*.js assets/vendor/*.LICENSE assets/vendor/*/LICENSE
//go:embed assets/vendor/katex/dist/katex.min.* assets/vendor/katex/dist/fonts assets/vendor/katex/PATCHES.txt
//go:embed assets/vendor/markdown-it-texmath/*.txt assets/vendor/markdown-it-texmath/texmath.js
//go:embed assets/vendor/markdown-extensions/*.txt assets/vendor/markdown-extensions/*.LICENSE
//go:embed assets/vendor/*/*.min.js
var site embed.FS

type options struct {
	output, theme, css, browser string
	recurse, overwrite          bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "mdpdf:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "serve" {
		return serve(ctx, args[1:])
	}
	var o options
	flags := pflag.NewFlagSet("mdpdf", pflag.ContinueOnError)
	flags.StringVarP(&o.output, "output", "o", "", "output .pdf (one file only) or directory")
	flags.StringVarP(&o.theme, "theme", "t", "github", "github, newsprint, night, pixyll or whitey")
	flags.StringVar(&o.browser, "browser", "", "msedge, chrome or Chromium executable path")
	flags.StringVar(&o.css, "css", "", "additional CSS file")
	flags.BoolVarP(&o.recurse, "recursive", "r", false, "include subdirectories")
	flags.BoolVar(&o.overwrite, "overwrite", false, "replace existing PDFs only after success")
	showVersion := flags.BoolP("version", "v", false, "print version")
	flags.Usage = func() {
		fmt.Println("Usage: mdpdf FILE|DIR [FILE|DIR ...] [options]\n       mdpdf serve [--port 8080]\n\nExamples:\n  mdpdf notes.md -o notes.pdf\n  mdpdf notes -r -o pdfs -t newsprint\n\nOptions:")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println("mdpdf", version)
		return nil
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return errors.New("provide a Markdown file or directory")
	}
	if o.theme == "original" {
		o.theme = "github"
	}
	switch o.theme {
	case "github", "newsprint", "night", "pixyll", "whitey":
	default:
		return fmt.Errorf("unknown theme %q", o.theme)
	}
	if o.css != "" {
		css, err := filepath.Abs(o.css)
		if err != nil {
			return err
		}
		fi, err := os.Stat(css)
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(css), ".css") {
			return errors.New("--css requires a CSS file")
		}
		o.css = fileURL(css)
	}
	return exportAll(ctx, flags.Args(), o)
}

func serve(ctx context.Context, args []string) error {
	flags := pflag.NewFlagSet("mdpdf serve", pflag.ContinueOnError)
	port := flags.Uint16("port", 8080, "local HTTP port (0 picks an available port)")
	flags.Usage = func() { fmt.Println("Usage: mdpdf serve [--port 8080]"); flags.PrintDefaults() }
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("serve takes no file arguments")
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: http.FileServerFS(site), ReadHeaderTimeout: 5 * time.Second}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	fmt.Printf("Open http://%s/web/ (Ctrl+C to stop)\n", listener.Addr())
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
