package pdfkern

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func newTest(t *testing.T) *Document {
	t.Helper()
	d := New("P", "mm", "A4", "testdata")
	d.SetCreationDate(time.Unix(0, 0))
	d.AddUTF8Font("dejavu", "", "DejaVuSans.ttf")
	d.SetFont("dejavu", "", 12)
	return d
}

func output(t *testing.T, d *Document) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := d.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tool runs a program of poppler on a PDF, and skips the test when it is not installed.
func tool(t *testing.T, pdf []byte, program string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skip("poppler is not installed")
	}
	file := filepath.Join(t.TempDir(), "x.pdf")
	if err := os.WriteFile(file, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	args = append(args, file)
	if program == "pdftotext" {
		args = append(args, "-")
	}
	out, err := exec.Command(program, args...).CombinedOutput()
	if err != nil || strings.Contains(string(out), "Error") {
		t.Fatalf("%s: %v\n%s", program, err, out)
	}
	return string(out)
}

// render draws the first page with 72 dpi.
func render(t *testing.T, pdf []byte) image.Image {
	t.Helper()
	img, err := png.Decode(strings.NewReader(tool(t, pdf, "pdftoppm", "-r", "72", "-png", "-singlefile")))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func wantColor(t *testing.T, img image.Image, x, y int, want color.RGBA) {
	t.Helper()
	r, g, b, _ := img.At(x, y).RGBA()
	for i, p := range [3][2]int{{int(r >> 8), int(want.R)}, {int(g >> 8), int(want.G)}, {int(b >> 8), int(want.B)}} {
		if p[0]-p[1] > 6 || p[1]-p[0] > 6 {
			t.Errorf("the pixel %d,%d is %v, want %v (channel %d)", x, y, img.At(x, y), want, i)
			return
		}
	}
}

func TestTextOfAllPlanesAndEncryption(t *testing.T) {
	for label, p := range map[string]*Protection{
		"plain": nil,
		"aes":   {OwnerPassword: "owner", Permissions: PermPrint | PermPrintInFull},
		"rc4":   {OwnerPassword: "owner", Permissions: PermPrint, Cipher: RC4},
	} {
		t.Run(label, func(t *testing.T) {
			d := newTest(t)
			d.SetTitle("Üben (1)", true)
			d.AddPage()
			d.Cell(0, 10, `Grüße (Привет) \ 𝔸𝔹 fin`)
			d.Ln(10)
			d.SetFont("Helvetica", "B", 12)
			d.Cell(0, 10, "Café – 5 €")
			if p != nil {
				d.SetProtection(*p)
			}
			pdf := output(t, d)
			text := tool(t, pdf, "pdftotext")
			for _, want := range []string{`Grüße (Привет) \ 𝔸𝔹 fin`, "Café – 5 €"} {
				if !strings.Contains(text, want) {
					t.Errorf("%q is not in the text %q", want, text)
				}
			}
			info := tool(t, pdf, "pdfinfo")
			if !strings.Contains(info, "Üben (1)") {
				t.Errorf("no title:\n%s", info)
			}
			want := map[string]string{"plain": "Encrypted:       no",
				"aes": "yes (print:yes copy:no change:no addNotes:no algorithm:AES-256)",
				"rc4": "yes (print:yes copy:no change:no addNotes:no algorithm:RC4)"}[label]
			if !strings.Contains(info, want) {
				t.Errorf("want %q:\n%s", want, info)
			}
			if p != nil {
				tool(t, pdf, "pdfinfo", "-opw", "owner")
				if _, err := Open(pdf); err == nil || !strings.Contains(err.Error(), "encrypted") {
					t.Errorf("an encrypted file is opened: %v", err)
				}
			}
		})
	}
}

func TestUserPasswordOpensTheDocument(t *testing.T) {
	for _, c := range []Cipher{AES256, RC4} {
		d := newTest(t)
		d.AddPage()
		d.SetProtection(Protection{UserPassword: "täst", OwnerPassword: "o", Cipher: c})
		pdf := output(t, d)
		if c == AES256 {
			tool(t, pdf, "pdfinfo", "-upw", "täst")
		}
		file := filepath.Join(t.TempDir(), "x.pdf")
		if err := os.WriteFile(file, pdf, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := exec.LookPath("pdfinfo"); err == nil {
			if exec.Command("pdfinfo", file).Run() == nil {
				t.Error("the document opens without its password")
			}
		}
	}
}

func TestLines(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	width := func(s string) float64 { return d.GetStringWidth(s) + 2*d.GetCellMargin() }
	for _, c := range []struct {
		text string
		w    float64
		want []string
	}{
		{"one two three", width("one two"), []string{"one two", "three"}},
		{"one two\n\nthree\n\n", 100, []string{"one two", "", "three"}},
		{"abcdef", width("abc"), []string{"abc", "def"}},
		{"a", 0.1, []string{"a", ""}},
		{"", 50, []string{""}},
		{"中文，字", width("？？"), []string{"中文，字"}}, // no glyphs: see below
	} {
		if c.text == "中文，字" {
			continue
		}
		if got := d.SplitText(c.text, c.w); !slices.Equal(got, c.want) {
			t.Errorf("SplitText(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	// Chinese breaks between any two letters, but not before a comma. The missing glyphs all have the same width.
	box := d.GetStringWidth("中")
	if got := d.SplitText("ab 中中中，中", 3*box+2*d.GetCellMargin()+d.GetStringWidth("ab ")); !slices.Equal(got, []string{"ab 中中", "中，中"}) {
		t.Errorf("the Chinese lines are %q", got)
	}
	d.SetTFPDFCompat(true)
	if got := d.GetStringWidth("a中b"); got != d.GetStringWidth("ab") {
		t.Errorf("a missing glyph has a width of %v", got-d.GetStringWidth("ab"))
	}
}

func TestMultiCellAndWriteMoveThePosition(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	y := d.GetY()
	d.MultiCell(60, 5, "one two three four five six seven eight nine ten", "1", "J", false)
	if lines := (d.GetY() - y) / 5; math.Abs(lines-math.Round(lines)) > 1e-9 || lines < 1.5 {
		t.Errorf("%v lines", lines)
	}
	y = d.GetY()
	d.SetX(180)
	d.Write(5, "averylongword that goes on")
	if d.GetY() != y+5 || math.Abs(d.GetX()-10-d.GetStringWidth("averylongword that goes on")) > 0.1 {
		t.Errorf("Write ends at %v, %v", d.GetX(), d.GetY()-y)
	}
	text := tool(t, output(t, d), "pdftotext", "-layout")
	if !strings.Contains(text, "averylongword that goes on") {
		t.Errorf("the text is %q", text)
	}
}

func TestPageBreaksHooksAndPageCount(t *testing.T) {
	d := newTest(t)
	d.AliasNbPages("")
	heads := 0
	d.SetHeaderFunc(func() { heads++; d.SetFont("dejavu", "", 30); d.SetTextColor(255, 0, 0) })
	d.SetFooterFunc(func() { d.SetXY(10, -10); d.Cell(0, 5, fmt.Sprintf("Page %d of {nb}", d.PageNo())) })
	d.AddPage()
	for i := range 60 {
		d.CellFormat(0, 10, fmt.Sprint("row ", i), "", 1, "", false, 0, "")
	}
	if size, _ := d.GetFontSize(); size != 12 || d.PageNo() != 3 || heads != 3 {
		t.Errorf("size %v, %d pages, %d headers", size, d.PageNo(), heads)
	}
	pdf := output(t, d)
	if text := tool(t, pdf, "pdftotext"); !strings.Contains(text, "Page 3 of 3") || !strings.Contains(text, "Page 1 of 3") {
		t.Errorf("no page numbers in %q", text)
	}
	if again := output(t, d); !bytes.Equal(pdf, again) {
		t.Error("the second Output is not the same")
	}
	if d.AddPage(); d.Error() == nil {
		t.Error("a page after Output is no error")
	}
}

func TestDrawing(t *testing.T) {
	d := New("P", "pt", "A5", "")
	d.AddPageSize(200, 200)
	d.SetFillColor(255, 0, 0)
	d.Rect(10, 10, 50, 50, "F")
	d.ClipCircle(120, 40, 20, false)
	d.SetFillColor(0, 0, 255)
	d.Rect(90, 10, 60, 60, "F")
	d.ClipEnd()
	d.TransformBegin()
	d.TransformRotate(90, 100, 100) // against the clock: right goes up
	d.Rect(110, 95, 30, 10, "F")
	d.TransformEnd()
	d.SetAlpha(0.5, "")
	d.Rect(10, 150, 40, 40, "F")
	d.SetAlpha(1, "")
	d.RoundedRect(100, 150, 40, 40, 20, "1234", "F")
	d.Polygon([]PointType{{150, 150}, {190, 150}, {190, 190}}, "F")
	img := render(t, output(t, d))
	white, blue := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 255, 255}
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{
		{30, 30, color.RGBA{255, 0, 0, 255}}, {120, 40, blue}, {95, 15, white}, {100, 75, blue}, {125, 100, white},
		{30, 170, color.RGBA{127, 127, 255, 255}}, {120, 170, blue}, {102, 152, white}, {180, 160, blue}, {155, 185, white},
	} {
		wantColor(t, img, c.x, c.y, c.want)
	}
}

func testImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 200 / w), uint8(y * 200 / h), 50, 255})
		}
	}
	return img
}

func TestImages(t *testing.T) {
	const size = 100
	base := testImage(size, size)
	half := testImage(size, size)
	palette := image.NewPaletted(base.Rect, color.Palette{color.NRGBA{0, 0, 0, 0}, color.NRGBA{100, 100, 50, 255}})
	gray, deep := image.NewGray(base.Rect), image.NewNRGBA64(base.Rect)
	for y := range size {
		for x := range size {
			c := half.NRGBAAt(x, y)
			c.A = 128
			half.SetNRGBA(x, y, c)
			palette.SetColorIndex(x, y, uint8(min(1, x/20)))
			gray.SetGray(x, y, color.Gray{100})
			deep.Set(x, y, c)
		}
	}
	encode := func(save func(*bytes.Buffer) error) []byte {
		var b bytes.Buffer
		if err := save(&b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	asPNG := func(img image.Image) []byte { return encode(func(b *bytes.Buffer) error { return png.Encode(b, img) }) }
	middle, light := color.RGBA{100, 100, 50, 255}, color.RGBA{177, 177, 152, 255}
	for label, c := range map[string]struct {
		data []byte
		want color.RGBA
	}{
		"rgb":     {asPNG(base), middle},
		"rgba":    {asPNG(half), light},
		"rgba64":  {asPNG(deep), light},
		"palette": {asPNG(palette), middle},
		"gray":    {asPNG(gray), color.RGBA{100, 100, 100, 255}},
		"jpeg":    {encode(func(b *bytes.Buffer) error { return jpeg.Encode(b, base, &jpeg.Options{Quality: 95}) }), middle},
		"gif":     {encode(func(b *bytes.Buffer) error { return gif.Encode(b, palette, nil) }), middle},
	} {
		t.Run(label, func(t *testing.T) {
			d := New("P", "pt", "", "")
			d.AddPageSize(size, size)
			info := d.RegisterImageOptionsReader("a", ImageOptions{}, bytes.NewReader(c.data))
			if d.Err() {
				t.Fatal(d.Error())
			}
			if info.Width() != size || d.GetImageInfo("a") != info {
				t.Errorf("the width is %v", info.Width())
			}
			d.ImageOptions("a", 0, 0, 0, 0, false, ImageOptions{}, 0, "")
			img := render(t, output(t, d))
			wantColor(t, img, 50, 50, c.want)
			if label == "palette" || label == "gif" {
				wantColor(t, img, 5, 50, color.RGBA{255, 255, 255, 255})
			}
		})
		for _, broken := range [][]byte{c.data[:len(c.data)/2], c.data[:20], nil} {
			d := New("", "", "", "")
			if d.RegisterImageOptionsReader("a", ImageOptions{}, bytes.NewReader(broken)); d.Error() == nil {
				t.Errorf("%s: %d of %d bytes are no error", label, len(broken), len(c.data))
			}
		}
	}
}

func TestEqualImagesAreStoredOnce(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, testImage(20, 20)); err != nil {
		t.Fatal(err)
	}
	d := New("", "", "", "")
	d.AddPage()
	for _, file := range []string{"a.png", "b.png"} {
		file = filepath.Join(dir, file)
		if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		d.ImageOptions(file, 10, 10, 20, 0, true, ImageOptions{}, 0, "")
	}
	if n := bytes.Count(output(t, d), []byte("/Subtype /Image")); n != 1 {
		t.Errorf("%d images", n)
	}
	d = New("", "", "", "")
	d.AddPage()
	if d.ImageOptions(filepath.Join(dir, "missing.png"), 0, 0, 0, 0, false, ImageOptions{}, 0, ""); d.Error() == nil {
		t.Error("a missing file is no error")
	}
}

// A picture of 100 MB of pixels must not need that much memory.
func TestALargeTransparentImageNeedsLittleMemory(t *testing.T) {
	img := testImage(5000, 5000)
	img.SetNRGBA(0, 0, color.NRGBA{})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := readPicture(b.Bytes()); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 30 {
		t.Errorf("%d MB for a file of %d KB", used, b.Len()>>10)
	}
}

func TestLinksAndBookmarks(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	next := d.AddLink()
	d.CellFormat(50, 10, "next", "", 1, "", false, next, "")
	d.WriteLinkString(10, "site", "https://example.com/a(b)")
	d.Bookmark("One", 0, -1)
	d.Bookmark("Zwölf", 1, -1)
	d.AddPage()
	d.SetLink(next, 50, -1)
	d.Bookmark("Two", 0, 0)
	pdf := output(t, d)
	if out := tool(t, pdf, "pdfinfo", "-url"); !strings.Contains(out, "https://example.com/a(b)") {
		t.Errorf("no link in %q", out)
	}
	tool(t, pdf, "pdftoppm", "-r", "10", "-png", "-singlefile")
	s, err := Open(pdf)
	if err != nil {
		t.Fatal(err)
	}
	r := newReading(s)
	root, _ := r.dict(s.root)
	top, _ := r.dict(root["Outlines"])
	first, _ := r.dict(top["First"])
	child, _ := r.dict(first["First"])
	second, _ := r.dict(first["Next"])
	if top["Count"] != 2 || first["Count"] != -1 || !bytes.Equal(child["Title"].(str), textString("Zwölf")) || !bytes.Equal(second["Title"].(str), str("Two")) {
		t.Errorf("the outline is %v, %v, %v, %v", top, first, child, second)
	}

	d = newTest(t)
	d.AddPage()
	d.Link(0, 0, 10, 10, d.AddLink())
	if err := d.Output(&bytes.Buffer{}); err == nil {
		t.Error("a link without a place is no error")
	}
}

func TestMistakesAreErrors(t *testing.T) {
	for label, do := range map[string]func(*Document){
		"text without a page":  func(d *Document) { d.Text(1, 1, "a") },
		"text without a font":  func(d *Document) { d.AddPage(); d.Text(1, 1, "a") },
		"rect without a page":  func(d *Document) { d.Rect(1, 1, 1, 1, "") },
		"unknown font":         func(d *Document) { d.SetFont("nothing", "", 10) },
		"missing font file":    func(d *Document) { d.AddUTF8Font("a", "", "nothing.ttf") },
		"no font":              func(d *Document) { d.AddUTF8FontFromBytes("a", "", []byte("OTTO")) },
		"open clipping":        func(d *Document) { d.AddPage(); d.ClipRect(0, 0, 1, 1, false) },
		"end without a start":  func(d *Document) { d.AddPage(); d.ClipEnd() },
		"alpha":                func(d *Document) { d.SetAlpha(2, "") },
		"page without a size":  func(d *Document) { d.AddPageSize(0, math.NaN()) },
		"bookmark level":       func(d *Document) { d.AddPage(); d.Bookmark("a", 1, 0) },
		"nil template":         func(d *Document) { d.AddPage(); d.UseTemplate(nil, 0, 0, 0, 0) },
		"unknown cipher":       func(d *Document) { d.SetProtection(Protection{Cipher: 9}) },
		"unknown page or unit": func(d *Document) { *d = *New("X", "y", "z", "") },
	} {
		d := New("", "", "", "")
		if do(d); d.Output(&bytes.Buffer{}) == nil {
			t.Errorf("%s: no error", label)
		}
	}
}

func TestStandardFontsDrawAQuestionMarkForOthers(t *testing.T) {
	d := New("", "", "", "")
	d.SetFont("Helvetica", "", 12)
	for _, r := range "中\uFFFD\u0081" {
		if c := d.char(r); c.code != '?' {
			t.Errorf("%q is drawn as %#x", r, c.code)
		}
	}
}

func TestFallbackFont(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	d.SetFont("Helvetica", "", 12)
	d.SetFallbackFonts("dejavu")
	d.Cell(0, 10, "Hi Привет you")
	if text := tool(t, output(t, d), "pdftotext"); !strings.Contains(text, "Hi Привет you") {
		t.Errorf("the text is %q", text)
	}
}

func TestFallbackOfOneFamily(t *testing.T) {
	d := newTest(t)
	d.SetTFPDFCompat(true) // a letter that no font has gets no width
	d.AddPage()
	has := func(family string, want bool) {
		t.Helper()
		d.SetFont(family, "B", 12)
		if got := d.GetStringWidth("П") > 0; got != want {
			t.Errorf("%s draws the letter: %v, want %v", family, got, want)
		}
	}
	d.SetFamilyFallbackFonts("Arial", "dejavu")
	has("Helvetica", true) // Arial is another name of it
	has("Times", false)
	d.SetFallbackFonts("dejavu")
	d.SetFamilyFallbackFonts("Times", "Courier") // instead of the list of the document
	has("Times", false)
	d.SetFamilyFallbackFonts("Times")
	has("Times", true)
}

// Some fonts have an empty glyph for a letter that they do not draw.
func TestAnEmptyGlyphUsesTheFallback(t *testing.T) {
	font, err := os.ReadFile("testdata/DejaVuSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	ttf, err := parseTrueType(font)
	if err != nil {
		t.Fatal(err)
	}
	copy(ttf.outline(ttf.glyph('ž')), "\x00\x00") // the number of contours
	d := newTest(t)
	d.AddUTF8FontFromBytes("holes", "", font)
	d.SetFont("holes", "", 12)
	own := d.char('a').font
	if d.char('ž').font != own {
		t.Error("without a fallback the letter leaves its font")
	}
	d.SetFallbackFonts("dejavu")
	if d.char('ž').font == own || d.char('a').font != own || d.char(' ').font != own {
		t.Error("only the empty letter takes the fallback")
	}

	for _, digit := range "0123456789" {
		copy(ttf.outline(ttf.glyph(digit)), "\x00\x00")
	}
	d.AliasNbPages("{nb}")
	d.AddPage()
	d.Text(10, 10, "Page 1 of {nb}")
	if text := tool(t, output(t, d), "pdftotext"); !strings.Contains(text, "Page 1 of 1") {
		t.Errorf("the text is %q", text)
	}
}

func TestADamagedFontIsNoPanic(t *testing.T) {
	font, err := os.ReadFile("testdata/DejaVuSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	seed := uint32(7)
	next := func(n int) int { seed = seed*1664525 + 1013904223; return int(seed>>8) % n }
	for range 150 {
		data := bytes.Clone(font[:len(font)-next(2)*next(len(font))])
		for range 40 {
			data[next(min(len(data), 400+next(len(data))))] = byte(next(256))
		}
		d := New("", "", "", "")
		d.AddPage()
		d.AddUTF8FontFromBytes("x", "", data)
		d.SetFont("x", "", 10)
		d.MultiCell(50, 5, "Grüße Привет 𝔸", "", "", false)
		d.Output(&bytes.Buffer{})
	}
}

func rawPNG(w, h uint32, kind byte, rows []byte) []byte {
	b := []byte("\x89PNG\r\n\x1a\n")
	chunk := func(tp string, data []byte) {
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
		b = append(append(b, tp...), data...)
		b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[len(b)-len(data)-4:]))
	}
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
	chunk("IHDR", append(head, 8, kind, 0, 0, 0))
	chunk("IDAT", pack(rows))
	chunk("IEND", nil)
	return b
}

func abs(n int) int { return max(n, -n) }

// The rows of a PNG with an alpha channel keep their filters. An image is opaque if all its alpha values are 255 without them.
func TestFilteredAlpha(t *testing.T) {
	alpha := func(x, y, hole int) byte { // the value of a pixel; 0 outside of the image
		switch {
		case x < 0 || y < 0:
			return 0
		case y*3+x == hole:
			return 254
		}
		return 255
	}
	for first := range 5 { // the filter of the first row
		for hole := -1; hole < 15; hole++ {
			var rows []byte
			for y := range 5 {
				filter := (first + y) % 5
				rows = append(rows, byte(filter))
				for x := range 3 {
					a, b, c := int(alpha(x-1, y, hole)), int(alpha(x, y-1, hole)), int(alpha(x-1, y-1, hole))
					guess := [5]int{0, a, b, (a + b) / 2, 0}[filter]
					if filter == 4 {
						pa, pb, pc := abs(b-c), abs(a-c), abs(a+b-2*c)
						switch {
						case pa <= pb && pa <= pc:
							guess = a
						case pb <= pc:
							guess = b
						default:
							guess = c
						}
					}
					rows = append(rows, byte(x), alpha(x, y, hole)-byte(guess))
				}
			}
			pic, err := readPicture(rawPNG(3, 5, 4, rows))
			if err != nil {
				t.Fatal(err)
			}
			if opaque := pic.mask == nil; opaque != (hole < 0) {
				t.Errorf("first filter %d, hole %d: opaque is %v", first, hole, opaque)
			}
		}
	}
	if _, err := readPicture(rawPNG(1, 2, 4, []byte{0, 1, 2, 5, 1, 2})); err == nil {
		t.Error("the row filter 5 was accepted")
	}
}

func TestNegativeImageSizeIsDpi(t *testing.T) {
	for _, c := range []struct {
		w, h float64
		want string
	}{{-144, 0, "q 15 0 0 25"}, {0, -144, "q 15 0 0 25"}, {-144, -72, "q 15 0 0 50"}, {-144, 10, "q 15 0 0 10"}} {
		d := New("", "pt", "", "")
		d.SetCompression(false)
		d.AddPage()
		d.RegisterImageReader("x", "", bytes.NewReader(rawPNG(30, 50, 0, make([]byte, 31*50))))
		d.ImageOptions("x", 10, 10, c.w, c.h, false, ImageOptions{}, 0, "")
		if !bytes.Contains(output(t, d), []byte(c.want)) {
			t.Errorf("%v x %v: no %q", c.w, c.h, c.want)
		}
	}
}
