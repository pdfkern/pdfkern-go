package pdfkern

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image/color"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// xrefStream ends a PDF with a cross-reference stream as object n.
func xrefStream(b []byte, n int, d string, rows []byte) []byte {
	start := len(b)
	b = fmt.Appendf(b, "%d 0 obj\n<</Type/XRef/Root 1 0 R/Filter/FlateDecode%s/Length %d>>\nstream\n", n, d, len(rows))
	return fmt.Appendf(append(b, rows...), "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n", start)
}

// objectStream is a PDF whose objects 1 to n are in the object stream 900.
func objectStream(filter string, starts func(i int) int, n int, body string) []byte {
	var head strings.Builder
	for i := range n {
		fmt.Fprintf(&head, "%d %d ", i+1, starts(i))
	}
	data := pack([]byte(head.String() + body))
	b := []byte("%PDF-1.5\n")
	at := len(b)
	b = fmt.Appendf(b, "900 0 obj\n<</Type/ObjStm/N %d/First %d/Filter%s/Length %d>>\nstream\n%s\nendstream\nendobj\n", n, head.Len(), filter, len(data), data)
	rows := []byte{}
	for range n {
		rows = append(rows, 2, 0, 0, 900>>8, 900&0xFF)
	}
	rows = append(rows, 1, 0, 0, 0, byte(at))
	return xrefStream(b, 901, fmt.Sprintf("/W[1 4 0]/Index[1 %d 900 1]", n), pack(rows))
}

// A small file must not take much memory or time, and must not stop the program.
func TestHostileInputStaysSmall(t *testing.T) {
	font, err := os.ReadFile("testdata/DejaVuSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	broken, _ := parseTrueType(font)
	loca := bytes.Index(font, broken.tables["loca"])
	badFont := bytes.Clone(font)
	for g := range broken.glyphs + 1 { // each second glyph is all outlines
		binary.BigEndian.PutUint32(badFont[loca+4*g:], uint32(g%2*len(broken.tables["glyf"])))
	}
	widePNG := func() []byte {
		b := []byte("\x89PNG\r\n\x1a\n")
		chunk := func(kind string, data []byte) {
			b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
			body := append([]byte(kind), data...)
			b = binary.BigEndian.AppendUint32(append(b, body...), crc32.ChecksumIEEE(body))
		}
		chunk("IHDR", append(binary.BigEndian.AppendUint32(nil, 200_000_000), 0, 0, 0, 1, 8, 6, 0, 0, 0))
		chunk("IDAT", pack(make([]byte, 1000)))
		chunk("IEND", nil)
		return b
	}()
	var kids strings.Builder
	many := []string{catalog, "", "[" + strings.Repeat("0 ", 200_000) + "]"}
	for i := range 3000 {
		fmt.Fprintf(&kids, "%d 0 R ", i+4)
		many = append(many, "<</Type/Page>>")
	}
	many[1] = "<</Rotate 3 0 R/Kids[" + kids.String() + "]>>"
	sameplace := objectStream("/FlateDecode", func(i int) int { return 0 }, 800, "["+strings.Repeat("0 ", 100_000)+"]")

	open := func(data []byte) func() error {
		return func() error { _, err := Open(data); return err }
	}
	for label, c := range map[string]struct {
		do   func() error
		want string // a part of the error
	}{
		"length refers to itself": {open(file(catalog, "3 0 R", "<</Length 3 0 R>>\nstream\nx\nendstream")), "dictionary"},
		"filter refers to itself": {open(objectStream(" 5 0 R", func(i int) int { return 2 * i }, 9, strings.Repeat("0 ", 9))), "is a reference"},
		"many entries":            {open(xrefStream([]byte("%PDF-1.5\n"), 1, "/W[1 0 0]/Size 20000000", pack(make([]byte, 20_000_000)))), "too large"},
		"objects at one place":    {open(sameplace), "same place"},
		"one array, many pages":   {open(file(many...)), ""},
		"wide image":              {func() error { _, err := readPicture(widePNG); return err }, "too large"},
		"font repeats outlines":   {func() error { _, err := parseTrueType(badFont); return err }, "damaged"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		if err := c.do(); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the error is %v", label, err)
		}
		runtime.ReadMemStats(&after)
		if used, took := (after.TotalAlloc-before.TotalAlloc)>>20, time.Since(start); used > 200 || took > 5*time.Second {
			t.Errorf("%s: %d MB in %v", label, used, took)
		}
	}
}

func TestImportOfAFileForOldAndNewPrograms(t *testing.T) {
	b := file(catalog, onePage, "<</Type/Page/Contents 4 0 R>>", content("1 0 0 rg 0 0 300 300 re f"))
	at := bytes.Index(b, []byte("4 0 obj"))
	b = b[:bytes.Index(b, []byte("xref\n0"))]
	stream := len(b)
	rows := pack([]byte{1, 0, 0, byte(at >> 8), byte(at)})
	b = fmt.Appendf(b, "5 0 obj\n<</Type/XRef/Size 6/Index[4 1]/W[1 4 0]/Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream\nendobj\n", len(rows), rows)
	start := len(b)
	b = append(b, "xref\n0 5\n0000000000 65535 f \n"...)
	for n := 1; n <= 3; n++ {
		b = fmt.Appendf(b, "%010d 00000 n \n", bytes.Index(b, fmt.Appendf(nil, "%d 0 obj", n)))
	}
	b = fmt.Appendf(b, "0000000000 00000 f \ntrailer\n<</Size 6/Root 1 0 R/XRefStm %d>>\nstartxref\n%d\n%%%%EOF\n", stream, start)
	d, _ := use(t, b)
	wantColor(t, render(t, output(t, d)), 150, 150, color.RGBA{255, 0, 0, 255})
}

func TestImportKeepsSmallNumbers(t *testing.T) {
	d, _ := use(t, file(catalog, "<</Kids[3 0 R]/MediaBox[0 0 300 300]>>", "<</Type/Page/Contents 4 0 R/Resources<</XObject<</A 5 0 R>>>>>>", content("/A Do"),
		"<</Subtype/Form/BBox[0 0 90000000 90000000]/Matrix[0.000004 0 0 0.000004 0 0]/Length 35>>\nstream\n1 0 0 rg 0 0 90000000 90000000 re f \nendstream"))
	wantColor(t, render(t, output(t, d)), 150, 150, color.RGBA{255, 0, 0, 255})
}

func TestAHeaderDoesNotChangeThePage(t *testing.T) {
	d := New("P", "pt", "", "")
	d.SetHeaderFunc(func() { d.SetAlpha(0.2, ""); d.SetFillColor(0, 0, 255) })
	d.SetFillColor(255, 0, 0)
	d.AddPageSize(100, 100)
	d.Rect(0, 0, 100, 100, "F")
	wantColor(t, render(t, output(t, d)), 50, 50, color.RGBA{255, 0, 0, 255})

	d = New("P", "pt", "", "")
	d.SetFooterFunc(func() { d.TransformBegin() })
	d.AddPage()
	if d.Output(&bytes.Buffer{}) == nil {
		t.Error("a footer that does not end its transformation is no error")
	}
}

func TestAReplacedFontKeepsItsText(t *testing.T) {
	d := newTest(t)
	d.AliasNbPages("")
	d.SetFont("Arial", "", 12)
	d.AddPage()
	d.Cell(0, 10, "old {nb}.")
	d.Ln(10)
	d.AddUTF8Font("Arial", "", "DejaVuSans.ttf")
	d.SetFont("Arial", "", 12)
	d.Cell(0, 10, "new {nb}.")
	d.Ln(10)
	d.SetFont("Times", "", 12)
	d.Cell(0, 10, "last {nb}.")
	text := tool(t, output(t, d), "pdftotext")
	for _, want := range []string{"old 1.", "new 1.", "last 1."} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %q", want, text)
		}
	}
}

func TestTheSameDocumentHasTheSameBytes(t *testing.T) {
	var first []byte
	for range 20 {
		d := newTest(t)
		d.AddPage()
		for _, font := range []string{"Times", "Helvetica", "Courier", "dejavu"} {
			d.SetFont(font, "", 10)
			d.Cell(0, 10, "text")
		}
		pdf := output(t, d)
		s, err := Open(pdf)
		if err != nil {
			t.Fatal(err)
		}
		d = New("", "", "", "")
		d.SetCreationDate(time.Unix(0, 0))
		p, _ := d.ImportPage(s, 1)
		d.AddPage()
		d.UseTemplate(p, 0, 0, 0, 0)
		pdf = append(pdf, output(t, d)...)
		if first == nil {
			first = pdf
		} else if !bytes.Equal(first, pdf) {
			t.Fatal("the documents differ")
		}
	}
}
