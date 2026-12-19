# rmlines-go

Reading and writing the reMarkable `.rm` v6 page format from Go: the page and its strokes, typed text and its paragraphs, highlights and images — and
writing fresh pages the tablet accepts. The root package reads and writes local pages.

Idiomatic cgo bindings over **[rmlines-lib](https://github.com/altessa-s/rmlines-lib)**, the portable C23 library, whose sources are vendored into
this module: `go get` builds it with no system library to install. It reads the same pages to the same strokes, text and styles as rmlines-lib and
**[rmlines-swift](https://github.com/altessa-s/rmlines-swift)**, and writes the same draft to the same bytes.

Part of **[Slate Drive](https://slatedrive.app)** ([repository](https://github.com/altessa-s/slatedrive)), the macOS app that shows a reMarkable
library in Finder.

## Why it exists

A notebook on disk is a CRDT of tagged blocks, not a picture. Turning one into the other is two jobs: **read the file**, then **draw what was read**.
This module is the first job, for Go: a converter, a sync service or a test harness written in Go reaches the same parser the C and Swift consumers
do, rather than a second reading of the format that drifts from the first.

## Handwriting recognition

The optional `github.com/altessa-s/rmlines-go/handwriting` package accepts the
pen strokes of a page or selection. Call
`handwriting.Recognize(ctx, client, gateway, strokes, "en-US")` with an HTTP
client that supplies your session's bearer token and the account's regional
HTTPS gateway. Supply strokes in drawing order and resolve text anchors to scene coordinates.
Recognition skips highlighters and clips only pen strokes drawn before an active eraser.
The ordinary eraser (tool 6) needs at least two points. The masked eraser (tool 22)
also erases with a single point, using a disk of the eraser's width. The area
eraser (tool 8) is ignored at every point count, matching the renderer.
The result contains the recognized text and words with optional bounding
boxes in JIIX millimetres. Recognition completes locally when no visible pen ink remains.

## Requirements

- Go 1.24 or newer, with cgo enabled (`CGO_ENABLED=1`, the default wherever a C compiler is found).
- A **C23 compiler**: clang 19 or newer, or GCC 13 or newer. Not every compiler that takes a C23 flag is one: the library spells its constants with
  `constexpr`, which clang 18 does not read. Apple's clang in a current Xcode qualifies. MSVC does not, so on Windows that means clang.

The C is compiled with `-std=c2x`, the one spelling GCC 13, GCC 14 and clang 19 all take. Point `CC` at the compiler when the default one is too old:

```sh
CC=clang-19 go build ./...
```

## Installing

```sh
go get github.com/altessa-s/rmlines-go
```

```go
import "github.com/altessa-s/rmlines-go"   // package rmlines
```

## Reading

```go
data, err := os.ReadFile("testdata/v6-samples/Normal_AB.rm")
if err != nil {
	log.Fatal(err)
}
page, err := rmlines.Parse(data)
switch {
case errors.Is(err, rmlines.ErrUnsupportedVersion):
	var rmErr *rmlines.Error
	errors.As(err, &rmErr)
	fmt.Println("a page of version", rmErr.Version)
	return
case err != nil:
	log.Fatal(err)
}
if page.Text != nil { // a page of ink alone carries no typed text
	for _, p := range page.Text.Paragraphs {
		fmt.Println(p.Text)
	}
}
fmt.Println(len(page.Strokes), "strokes,", page.SkippedBlocks, "blocks lost")
```

Everything `Parse` answers is a Go value. The page is read in C, copied out field by field, and the C memory is released before `Parse` returns:
nothing the caller holds points into it, and there is nothing to close.

Optional values are pointers throughout: `Stroke.ARGB`, `Stroke.Anchor`, `Stroke.SourceID`, `Highlight.Text`, `Paragraph.Format`,
`TextBlock.ColumnWidth`, `Page.Text`, `Page.PaperSize`. Nil means the file did not say, which is a different answer from nought.

Five errors reach this caller, each matched with `errors.Is`:

| Error | When |
|---|---|
| `ErrUnsupportedVersion` | A `.rm` whose header names a generation this reader does not read. `Error.Version` is the number. |
| `ErrUnsupportedFormat` | Bytes that do not begin as a page at all. The first 32 of them travel in `Error.Message`. |
| `ErrUnsupportedBlockVersion` | A known v6 block that needs a newer reader. `Error.Version` is the minimum reader version, `Error.Value` the block type. |
| `ErrUnexpectedEOF` | The stream is shorter than a header, or a block declares a length past the end of the file. |
| `ErrOutOfMemory` | An allocation failed, or a count or a length is larger than a Go `int` holds. The whole page is lost, not quietly shortened. |

A block that will not read — a length past the block, a NaN coordinate — does not fail the page. It is stepped over, the loss is added to
`Page.SkippedBlocks`, and a line goes to the logger.

## Writing

```go
heading := uint8(rmlines.StyleHeading)
points := []rmlines.DraftPoint{rmlines.DefaultPoint(0, 100), rmlines.DefaultPoint(100, 100)}
draft := &rmlines.Draft{
	Author: [16]byte{0x0a, 0x41, 0x8e, 0x1a},
	Sheet:  rmlines.Sheet{ScreenWidth: 1404, ScreenHeight: 1872, CanvasWidth: 1404, CanvasHeight: 1872},
	Column: rmlines.ColumnOf(rmlines.ColumnMedium),
	Paragraphs: []rmlines.DraftParagraph{
		{Text: "Heading", Style: &heading},
		{Text: "Body"},
	},
	Strokes: []rmlines.DraftStroke{rmlines.DefaultStroke(rmlines.ToolFineliner2, rmlines.ColorBlack, points)},
}
data, err := rmlines.Write(draft)
if err != nil {
	log.Fatal(err)
}
page, err := rmlines.Parse(data)
if err != nil {
	log.Fatal(err)
}
fmt.Println(page.Text.Paragraphs[0].Text, page.Text.Paragraphs[0].Format.HeadingLevel())
```

`DefaultPoint` and `DefaultStroke` fill in the defaults a point and a stroke usually carry, as the C library does. Text is UTF-8; ill-formed bytes are
written as U+FFFD, and every count and anchor is taken from the text as written. The same draft writes the same bytes, every time.

The writer builds **fresh pages only**. It never edits an existing file; that contract is the editor's, below. Two refusals, and both mean nothing was
written:

- `ErrAnchorOutOfRange` — ink fastened to a paragraph the draft has not got. Written anyway it would hang on nothing and vanish without a trace.
- `ErrTooManyToNumber` — more items of one kind than a page's identifier ranges can name; `Error.Message` says of what.

A paragraph or an image file name holding a NUL byte is refused with `ErrInvalidArgument`: the C library reads them as C strings, and a NUL would cut
them short in silence. So is a paragraph holding a newline, an all-zero `Author`, non-finite stroke or image geometry, and a pen colour that does not
belong to the stroke's tool.

## Editing

For partially merged concurrent edits from several devices, the underlying library applies its implemented CRDT rules, verified for these page shapes with synthetic files only.

```go
data, err := os.ReadFile("testdata/v6-samples/Wikipedia_highlighted_p1.rm")
if err != nil {
	log.Fatal(err)
}
marker, err := rmlines.HighlighterItems(data)
if err != nil {
	log.Fatal(err)
}
edited, err := rmlines.EraseItems(data, marker)
if err != nil {
	log.Fatal(err)
}
page, err := rmlines.Parse(edited)
if err != nil {
	log.Fatal(err)
}
fmt.Println(len(marker), "marks erased,", len(page.Highlights), "left")
```

Every parsed stroke and highlight carries the identifier the page calls it by (`ItemID`, spelled `author:counter` by `String` and read back by
`ParseItemID`), and that is the handle an edit finds it by. `EraseItems` erases the way the tablet's own eraser does: the item stays as a tombstone,
and every other byte goes out as it came in. The result is read back before it is returned, and the refusals mean nothing was written:

- `ErrItemsNotFound` — an identifier is not a living stroke or highlight of this page. The edit does not guess which items were meant.
- `ErrUnverified` — the edited page did not parse back to what the original held less the erased items.

`HighlighterItems` finds the marker on hidden layers too, since showing the layer again would bring it back. A page with a block that would not read
is refused with `ErrIncompletePage` rather than answered in part.

### Edit sessions

`OpenSession` opens a private copy of a page for several edits in a row, each one a revision that `Undo` and `Redo` move between:

```go
data, err := os.ReadFile("testdata/v6-samples/Normal_A_stroke_2_layers.rm")
if err != nil {
	log.Fatal(err)
}
s, err := rmlines.OpenSession(data)
if err != nil {
	log.Fatal(err)
}
defer s.Close()
if err := s.AddLayer(0, "Overlay", rmlines.ItemID{Author: 1, Counter: 900000}); err != nil {
	fmt.Println(err)
	return
}
added, err := s.Layers()
if err != nil {
	fmt.Println(err)
	return
}
s.Undo()
before, err := s.Layers()
if err != nil {
	fmt.Println(err)
	return
}
s.Redo()
edited, err := s.Bytes()
if err != nil {
	fmt.Println(err)
	return
}
page, err := rmlines.Parse(edited)
if err != nil {
	fmt.Println(err)
	return
}
fmt.Println(len(before), "layers before,", len(added), "after;", len(page.Strokes), "strokes kept")
```

The operations are `SetNodeName` and `SetNodeVisible`, `InsertStroke`, `TransformStroke` and `TransformStrokes`, `CutStroke`, `Erase`,
`ReplaceText`, and `AddLayer`, `MoveLayer` and `DeleteLayer`; `Layers` lists the live root layers. An operation that creates items takes the first
of the fresh identifiers it needs, as its doc comment says how many, and refuses ones the page already uses. `Bytes` returns the current revision,
read back like an `EraseItems` result. A Session is safe for concurrent use; `Close` releases it and its history.

## Diagnostics

```go
rmlines.SetLogger(func(level rmlines.LogLevel, message string) {
	log.Printf("rmlines %v: %s", level, message)
})
defer rmlines.SetLogger(nil)
// What a parse could not read is reported to the function above.
```

Silence until a logger is set, and silence again after `SetLogger(nil)`. The logger runs on a separate goroutine, synchronously with the parse that
produced the line, without inheriting goroutine-bound state such as `runtime.LockOSThread`. Shared state needs its own guard; the logger
may be replaced at any time, from any goroutine. Every value in every message is a count, a block type or a raw style
number: the page's writing, its text and its file names never reach it.

A panic or `runtime.Goexit` in the logger is contained and loses only that line; the parse goes on and releases its memory. The C
side installs its sink once, on the first logger, and keeps it; `SetLogger(nil)` silences the Go side, so from then on lines are formatted in C and
dropped. A line is a few dozen bytes, built only where something was lost or unknown.

## Design

**Values, not handles.** A parsed page is plain Go data. Copying it out costs one pass over the page; in return no finaliser, no `Close` and no
lifetime rule reaches the caller, and a page can be kept and shared between goroutines like any other value.

**C memory for C pointers.** A draft is a graph of pointers, and cgo forbids handing C Go memory that holds Go pointers. `Write` builds the whole draft
in C memory and frees it as one before it returns; the tests run clean under `GOEXPERIMENT=cgocheck2`.

**No state between calls.** Each parse, write and erase works in an arena of its own, so any number of them may run at once. The logger is the one
process-wide setting, held atomically on both sides.

**The whole contract.** 48 of the 50 functions rmlines-lib exports are called: the predicates on tools, styles and formats, the checkbox state of a
line, the column helpers and the header version go to C rather than restating the tablet's numbers in a second place. The two left are
`rm_log_silence`, because `SetLogger(nil)` silences the Go side and leaves the C sink installed, and `rm_page_set_template`, which names the template of a C page;
a parsed page here is a Go value by then, and `Page.WithTemplate` and `Page.WithoutTemplate` do the same to it.

**Read, do not draw.** `InkUnitsPerRawWidth` says what a number in the file means (raw width ÷ 4 is a width on the page). Palettes, blend modes, type
metrics and templates belong to a renderer.

## Layout

| Path | What is in it |
|---|---|
| `*.go` | The API: `page.go` (the model and `Parse`), `write.go`, `edit.go`, `session.go`, `itemid.go`, `enums.go`, `errors.go`, `log.go` |
| `clib_*.c` | One line each, compiling a vendored C source into the package: cgo builds only the C files of the package directory |
| `clib_digest.h` | Generated: the vendored tag and a digest of `internal/clib`, which a test holds the vendored tree to |
| `log_bridge.c` | The C sink that hands diagnostic lines to Go |
| `internal/clib/` | The vendored rmlines-lib: `src/`, `include/rmlines/`, its `LICENSE` and the tag it was taken at in `VERSION` |
| `scripts/update-clib.sh` | Re-vendors rmlines-lib from a checkout, swapping the tree in whole and rewriting the digest: `scripts/update-clib.sh ../rmlines-lib` |
| `testdata/` | Pages written on the tablet, and a third-party sample corpus under `v6-samples/` |

```sh
go test -race ./...
go test -run='^$' -fuzz=FuzzParse -fuzztime=30s .
```

## Bindings

- **[rmlines-lib](https://github.com/altessa-s/rmlines-lib)** — the C23 library these bindings compile, with a `rmdump` tool.
- **[rmlines-swift](https://github.com/altessa-s/rmlines-swift)** — the same page format as a Swift package.

## See also

- **[rmdoc-go](https://github.com/altessa-s/rmdoc-go)** — the `.rmdoc` container for Go: the archive a document and its pages travel in.
- **[rmmarks-go](https://github.com/altessa-s/rmmarks-go)** — marked text for Go: which words a highlight covers, and how OCR from cropped strips
  returns to the page.
- **[rmrender-go](https://github.com/altessa-s/rmrender-go)** — reMarkable pages and documents drawn from Go to PNG and PDF.

## Acknowledgements

The `.rm` format is not published by reMarkable. This module is built on openly available information and on the research of third-party developers
who documented the format, among them [rmscene](https://github.com/ricklupton/rmscene) and
[remarkable_rust](https://github.com/hiteshjoshi/remarkable_rust).

## License

MIT — see [LICENSE](LICENSE). The vendored C under `internal/clib/` is rmlines-lib, under its own MIT licence beside it. The sample corpus under
`testdata/v6-samples/` comes from [remarkable_rust](https://github.com/hiteshjoshi/remarkable_rust) and carries its own licence beside it.

reMarkable is a trademark of reMarkable AS. This project is not affiliated with, endorsed by or sponsored by reMarkable AS.
