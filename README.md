# pdfkern

Make PDF files in Go: text in any TrueType font, images, drawings, and pages of existing PDF files, with encryption.
Pure Go, no dependencies. The methods have the names of `gofpdf`, which is archived.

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

## What it does

| | |
| --- | --- |
| Text | `Text`, `Cell`, `MultiCell`, `Write`, justified text, underline, strike out, the number of pages |
| Other scripts | Arabic letters are joined, Hebrew and Arabic run from right to left, also mixed with English; Thai, Hebrew and Arabic marks are placed by the font |
| Fonts | TrueType, with only the used glyphs in the file; the 14 standard fonts; fallback fonts, also for one family |
| Images | PNG, JPEG and GIF, with transparency; equal images are stored once |
| Drawing | lines, rectangles, circles, polygons, curves, clipping, rotation, scaling, transparency |
| Pages | headers, footers, automatic page breaks, links, bookmarks |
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

HTML, tables, forms, signatures, PDF/A and gradients. It does not shape Indic scripts, has no colour emoji, and takes no
fonts with PostScript outlines (most `.otf` files). Arabic needs a font with the presentation forms of Unicode, such as
Noto Sans Arabic. A Thai line can end inside a word. It cannot import encrypted or
damaged files, or a page with several content streams that are packed with LZW. Layers of an imported page are all shown.

## Tests

Several tests need [poppler](https://poppler.freedesktop.org) (`pdftotext`, `pdfinfo`, `pdftoppm`) and are skipped without
it.

```sh
go test ./...
go test -run xxx -fuzz FuzzOpen -fuzztime 1m .
```

This library was `github.com/lavluda/gopdf` until v0.3.0. To move, change the import path and the package name.

MIT License. The font in `testdata` has its own licence.
