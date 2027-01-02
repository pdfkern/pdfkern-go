# pdfkern

Make PDF files in Go: text in any TrueType font, images, drawings, and pages of existing PDF files, with encryption.
Pure Go, no dependencies. The methods have the names of `gofpdf`, which is archived: see [Moving from gofpdf](MIGRATING.md).

```sh
go get github.com/pdfkern/pdfkern-go
```

```go
pdf := pdfkern.New("P", "mm", "A4", "fonts")
pdf.AddUTF8Font("dejavu", "", "DejaVuSans.ttf")
pdf.SetFont("dejavu", "", 14)
pdf.AddPage()
pdf.Cell(0, 10, "Grüße, Привет")
err := pdf.OutputFileAndClose("hello.pdf") // also has every error from before
```

`OutputFileAndClose` writes a temporary file and then renames it, so that after an error a file that was there before stays as it
is. The new file keeps its permissions, but not its owner and group, and other hard links keep the old content.
Saving fails, and keeps the old file, for a file of another user in a sticky folder (such as `/tmp`) and for a file that
is a mount point of its own (such as a single file in a container). A file in a folder where no file can be made is written directly, and an error can destroy it. On Windows,
which is not tested, a file that another program holds open may not be replaced.

## Fill in an existing PDF

```go
page, err := pdf.ImportPageFromFile("certificate.pdf", 1)
if err != nil {
	return err
}
width, height := page.Size()
pdf.AddPageSize(width, height)
pdf.UseTemplate(page, 0, 0, 0, 0)
pdf.Text(60, 140, name)
pdf.SetProtection(pdfkern.Protection{OwnerPassword: secret, Permissions: pdfkern.PermPrint})
```

`pdfkern.Open` reads a PDF from memory. The result can be shared by many documents and goroutines.

## Tables

```go
table := pdf.NewTable(0, 0, 25) // widths; the columns with 0 share the rest by their text
table.HeaderStyle = pdfkern.CellStyle{Style: "B", Fill: pdfkern.RGB(40, 60, 90), Color: pdfkern.RGB(255, 255, 255)}
table.Columns = []pdfkern.CellStyle{{}, {}, {Align: "R"}}
table.Stripe = pdfkern.RGB(238, 242, 248)
table.AddHeader("Item", "Description", "Price") // on every page
table.AddRow("Paper", "A4, white", 4.5)
table.AddRow("Ink", pdfkern.TableCell{Runs: []pdfkern.Run{{Text: "Black, "}, {Text: "new", Style: "B"}}}, 12)
table.AddStyledRow(pdfkern.CellStyle{Style: "B"}, pdfkern.TableCell{Text: "Sum", ColSpan: 2}, 16.5)
table.Draw()
```

A TrueType font needs `AddUTF8Font` for "B" too before a header can be bold. `RowSpan` joins rows. A row goes to the
next page as a whole when it fits there, and is cut between two lines when it is higher than a page.

## What it does

| | |
| --- | --- |
| Text | `Text`, `Cell`, `MultiCell`, `Write`, kerning, justified text, underline, strike out, small text above or below the line, the number of pages |
| Other scripts | Arabic letters are joined, Hebrew and Arabic run from right to left, also mixed with English; Thai, Hebrew and Arabic marks are on their letters, Hebrew ones also when the font does not place them |
| Fonts | TrueType, with only the used glyphs in the file; the 14 standard fonts; fallback fonts, also for one family |
| Tables | text that breaks in the cell, repeated headers, joined rows and columns, several fonts and colours in a cell, page breaks |
| Images | PNG, JPEG and GIF, with transparency; equal images are stored once |
| Drawing | lines, rectangles, circles, arcs, polygons, curves, gradients, clipping also with text, rotation, scaling, skew, mirror, transparency, spot colours |
| Templates | a drawing that is stored once and used many times |
| Pages | headers, footers, automatic page breaks, links, bookmarks, layers, page boxes for the print, going back to a page |
| Files | attachments, for the document or a place on a page |
| Existing PDFs | draws their pages, turned and cropped as a viewer shows them |
| Protection | AES-256, or 40-bit RC4 to match old files |

## What is different from gofpdf

- Imported pages are encrypted with the rest of the document. A damaged file is an error, not a panic, and a file that was
  edited in place gives its newest pages.
- A transparent PNG is read row by row, so a picture of 100 megapixels does not need 400 MB of memory.
- Characters above U+FFFF work when the font has them.
- `AddPageSize(w, h)` takes the size as it is. `AddPageFormat` still turns it for "L".
- All texts are UTF-8, also with the standard fonts.
- `SetProtection` takes a `Protection`, `AddUTF8Font` is the only way to add a font, and the type is `Document`, not `Fpdf`.
- `SetTFPDFCompat(true)` breaks and aligns text as the PHP library tFPDF does.

## What it does not do

HTML, SVG, forms, signatures and PDF/A. The standard fonts have no kerning. It does not shape Indic scripts, has no
colour emoji, and takes no fonts with PostScript outlines (most `.otf` files). Arabic needs a font with the presentation
forms of Unicode, such as Noto Sans Arabic. A Thai line can end inside a word. An Arabic word that is longer than its
line can stick out a little. Table cells hold text, not images or other tables. It cannot import encrypted or damaged
files, or a page with several content streams that are packed with LZW. Layers of an imported page are all shown.

## Tests

Several tests need [poppler](https://poppler.freedesktop.org) (`pdftotext`, `pdfinfo`, `pdftoppm`) and are skipped without
it.

```sh
go test ./...
go test -run xxx -fuzz FuzzOpen -fuzztime 1m .
```

This library was `github.com/lavluda/gopdf` until v0.3.0. [How to move](MIGRATING.md#moving-from-lavludagopdf).

MIT License. The font in `testdata` has its own licence.
