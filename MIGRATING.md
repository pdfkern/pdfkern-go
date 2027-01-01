# Moving from gofpdf

`jung-kurt/gofpdf` and `go-pdf/fpdf` are archived. pdfkern has the same names for most methods, so most programs need only
the steps below.

1. Change the import and the package name:

   ```sh
   go get github.com/pdfkern/pdfkern-go
   ```

   ```go
   import "github.com/pdfkern/pdfkern-go"

   pdf := pdfkern.New("P", "mm", "A4", "fonts")
   ```

   The type is `*pdfkern.Document` where you had `*gofpdf.Fpdf`, and `*pdfkern.ImageInfo` for `*gofpdf.ImageInfoType`.
2. Compile, and change what the compiler finds with the tables below.
3. Look at your documents. The section "What looks different" says what can move.

## Methods with other arguments

| gofpdf | pdfkern |
| --- | --- |
| `SetProtection(flags, user, owner)` | `SetProtection(pdfkern.Protection{UserPassword: user, OwnerPassword: owner, Permissions: pdfkern.PermPrint})`. The cipher is AES-256; `Cipher: pdfkern.RC4` gives the old one |
| `UseTemplate(t)` | `UseTemplate(t, 0, 0, 0, 0)`: a position and a size, where 0 keeps the size |
| `gofpdf.CreateTemplate(...)` | `pdf.CreateTemplate(...)` or `pdf.CreateTemplateCustom(...)`. A template belongs to its document |
| `template.Size()` | returns a width and a height. A template is a struct, without `Serialize`, `FromPage` and the like |
| `gofpdi` and `ImportTemplates` | `ImportPageFromFile(path, page)`, then `UseTemplate` |

## Methods that are not here

| gofpdf | Do this |
| --- | --- |
| `AddFont`, `AddFontFromBytes`, `AddFontFromReader`, `SetFontLoader` | `AddUTF8Font` or `AddUTF8FontFromBytes` with the TrueType file. The JSON files of `makefont` are not needed |
| `UnicodeTranslatorFromDescriptor` | Remove it: all texts are UTF-8, also with the standard fonts |
| `RTL`, `LTR` | Remove them. Hebrew and Arabic run from right to left on their own. Do not reverse such a text yourself |
| `RegisterAlias` | For the number of pages, `AliasNbPages`. For a table of contents, `SetPage` goes back to its page to write the numbers |
| `CurveCubic` | `CurveBezierCubic`, which has the control points before the end |
| `SplitLines` | `SplitText` |
| `GetStringSymbolWidth` | `GetStringWidth` |
| `SetCatalogSort` | Remove it: equal documents always have equal bytes |
| `HTMLBasicNew`, `SVGBasicWrite` | Not yet |
| `RawWriteStr`, `RawWriteBuf`, `GetFontDesc`, `ImageTypeFromMime`, `String` | Nothing |

Outside of `Fpdf`:

| gofpdf | Do this |
| --- | --- |
| `NewCustom` with a page size of your own | `New`, then `AddPageSize(w, h)` for each page |
| `ImageInfoType.SetDpi` | Give `ImageOptions` the dpi as a negative width, such as -300. -1 does not read it from the file |
| `SetDefaultCompression`, `SetDefaultCreationDate`, `SetDefaultModificationDate` | The same methods without `Default`, on each document |
| `NewGrid`, `Tickmarks`, `StateGet`, `ComparePDFs`, `MakeFont`, the interface `Pdf`, the methods of `SizeType` and `PointType` | Nothing |

## What looks different

- **Kerning.** Letters such as "AV" stand closer together with a TrueType font, so a line can hold a word more.
  `SetKerning(false)` gives the old widths.
- **Lines of Chinese and Japanese** break between characters, not only at spaces.
- **`SetWordSpacing`** works with TrueType fonts and counts when a text is aligned.
- **`SetTextRenderingMode`** takes 0 to 3. Use `ClipText` for the modes that clip.
- **`SetTextSpotColor`** uses its tint.
- **`WriteAligned`** puts each line on a line of its own, and centres it exactly.
- **`SetPage`** can also go to the last page. The footer of a page is drawn once.
- **Templates** start with the settings of the document, and end what they set. They have the transparency of the moment of
  `UseTemplate`.
- **Mistakes** such as an unknown layer, an unknown style of a shape or a clipping that is not ended are errors of
  `Output`.

## Moving from lavluda/gopdf

`gopdf` was the name of this library until v0.3.0. Change the import and the package name. `RoundedRect` and
`RegisterImage` have the arguments of gofpdf now: `RoundedRect(x, y, w, h, r, "1234", style)` and
`RegisterImage(file, "")`. Kerning is new, see above; it is off with `SetTFPDFCompat(true)`.
