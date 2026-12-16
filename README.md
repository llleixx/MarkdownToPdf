# Markdown to PDF

Convert Markdown in the [web editor](https://llleixx.github.io/MarkdownToPdf/)
or download the CLI for Windows, Linux or macOS from [Releases](https://github.com/llleixx/MarkdownToPdf/releases).
Both use the same preview page, renderer and print styles. Bundled JavaScript,
fonts and CSS work offline. Remote images still need a network connection.

## Command line

Choose the download for your operating system and CPU.

| Platform | x64 (Intel or AMD) | ARM64 |
| --- | --- | --- |
| Windows | `mdpdf.exe` | `mdpdf-arm64.exe` |
| Linux | `mdpdf-linux-amd64.tar.gz` | `mdpdf-linux-arm64.tar.gz` |
| macOS | `mdpdf-darwin-amd64.tar.gz` | `mdpdf-darwin-arm64.tar.gz` (Apple silicon) |

The Windows executables run directly. On Linux or macOS, extract the archive
with `tar -xzf <archive>` to get a single executable named `mdpdf`. All builds
include the editor and rendering assets. PDF export requires Edge, Chrome
or Chromium installed on the same machine. Go and Node.js are only development tools.

The examples assume `mdpdf` is on your PATH. You can also run it from its
directory using `./mdpdf` or the corresponding Windows EXE filename.
On Windows, you can drop Markdown files onto the EXE.

```sh
mdpdf notes.md
mdpdf notes.md -o output/notes.pdf -t newsprint
mdpdf notes.md --css custom.css --browser chrome --overwrite
mdpdf a.md b.md -o pdfs
mdpdf notes -r -o pdfs
mdpdf serve
mdpdf --help
```

- By default each input gets a PDF beside it. `-o` / `--output` ending in
  `.pdf` names a file for one explicit source. Other values name an output directory.
- Directories select `.md` files. `-r` / `--recursive` includes subdirectories
  and keeps their relative paths. Duplicate sources are skipped. If two sources
  target the same PDF, both fail before either writes to that destination.
- Existing files cause a single-file error or a batch skip. `--overwrite`
  replaces a PDF only after successful rendering. Batch processing continues
  after a failure and exits with status 1 if any job failed.
- `-t` / `--theme` accepts `github` (default), `newsprint`, `night`, `pixyll`
  and `whitey`.
- `--browser` accepts `msedge`, `chrome` or a Chromium executable path.
  Each export uses a temporary browser profile. Local images resolve relative
  to the source document. Invalid formulas, diagrams or images fail the export.
- `serve` exposes only bundled files at <http://127.0.0.1:8080/web/>.
  Choose another port with `serve --port 9090`. Press Ctrl+C to stop.
  The editor uses the browser print dialog. CLI exports include PDF bookmarks.

## Web editor

Online: **https://llleixx.github.io/MarkdownToPdf/**

Open `web/index.html` in Edge or Chrome. No installation or build is needed.

- Open or drop Markdown files and images. Import a folder to keep relative image paths.
- Switch between documents; edits are kept in memory. Close prompts before discarding unsaved edits.
- Use **Save .md** to download the edited Markdown. Changes do not overwrite the source file.
- **Sync Scroll** toggles scrolling by relative document progress. Tab / Shift+Tab indent and unindent.
- **Export PDF** opens the browser print dialog. Choose **Save as PDF**, disable headers and footers,
  and enable background graphics to preserve theme backgrounds.

Each PDF export contains the current document only. Imported documents and images
are kept for the current page session, so save edits before leaving.

For static hosting, publish `index.html`, `render.js`, `web/`, `themes/` and `assets/`
and use `/web/` as the entry point. Publishing only the `web` folder will omit the
shared renderer, themes, and libraries. Edge is the primary tested web browser;
other browsers may differ in printing and file/folder drag-and-drop behavior.

GitHub Pages deploys automatically on pushes to `main`, using
`.github/workflows/pages.yml`. Only the web editor and its runtime resources are
published to the site; Go sources and test documents are excluded from the site artifact.

## Supported content

- Headings, links, lists, quotes, tables, fenced code, and strikethrough.
- `${toc}`, `[toc]`, or `[[toc]]` on a separate line for a linked table of contents.
- Task lists, footnotes, definition lists, abbreviations, emoji shortcodes,
  `==highlight==`, `++insert++`, `H~2~O`, and `x^2^`.
- KaTeX formulas with dollar or bracket delimiters, and `mermaid` fenced diagrams.
- Syntax highlighting for common named languages; unknown languages remain plain text.
- Common embedded HTML layout, sanitized with DOMPurify before insertion.
- Shared table wrapping/scaling when a table would overflow the available width.

Themes control visual style; `themes/print-common.css` controls common spacing,
paper layout, table of contents, and print behavior. Theme resemblance is the goal;
pagination does not aim to exactly reproduce Typora.

## Project layout

```text
main.go                     Go CLI, embedded resources and local server
batch.go                    Input planning and safe PDF writes
browser.go                  Headless Chromium export via chromedp
render.js                   Shared Markdown, HTML, math, diagram, and table rendering
web/                        Static editor and isolated preview styles
themes/                     Theme CSS/assets and print-common.css
assets/vendor/              Bundled libraries and their license files
tests/                      Fixtures, regression scripts, and Typora reference PDFs
```

Preview CSS is isolated from the editor UI; rendering and print CSS are shared with
the CLI. Keep library and theme license/credit files when distributing the project.
`assets/vendor/katex/dist/fonts` contains the math fonts referenced by KaTeX CSS.
KaTeX keeps all font families/styles in WOFF2 format only; duplicate WOFF/TTF
fallbacks are omitted. This distribution change is recorded in `assets/vendor/katex/PATCHES.txt`.

## Build and release

Use Go 1.26.2 or newer. From the repository root, run `go build .` or use
`-o` to name the binary. For example, in Bash on any supported platform:

```sh
exe="mdpdf$(go env GOEXE)"
go build -trimpath -ldflags="-s -w" -o "$exe" .
go vet ./...
MDPDF_TEST_EXE="$exe" go test -count=1 -v ./...
```

Without `MDPDF_TEST_EXE`, Go skips the browser integration tests. With it,
the suite runs the binary from a separate directory using the installed browser.

`.github/workflows/release.yml` builds both CPU architectures on Windows,
Linux and macOS. Each runner tests its native binary with a headless browser
and cross-compiles the other architecture. Pull requests, pushes to `main`
and manual runs produce a combined `mdpdf-release` artifact with all six
downloads and `checksums.txt`. Pushing a tag in the form `vMAJOR.MINOR.PATCH`
(for example `v1.0.0`) publishes these files to GitHub Releases after checks pass.
The independent Pages workflow continues deploying the static editor from `main`.

## Additional development checks

Optional parser regression tests require Node.js, with no package installation:

```sh
node tests/blockquote.cjs
node tests/extensions.cjs
```

The PDFs named `tests/lec3_*.pdf` are original Typora references for manual comparison.
`tests/action-test.md` is a small Quicker integration sample.

The prebuilt Markdown plugin bundle is included. Only maintainers changing its
imports need npm and the optional rebuild step:

```sh
cd assets/vendor/markdown-extensions
npm ci
npm run build
```

The texmath vendor patch is documented in `assets/vendor/markdown-it-texmath/PATCHES.txt`.
