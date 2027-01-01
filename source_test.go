package pdfkern

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"
)

// file builds a PDF of the given objects, numbered from 1. The first is the catalog.
func file(objects ...string) []byte {
	b := []byte("%PDF-1.4\n")
	var at []int
	for i, o := range objects {
		at = append(at, len(b))
		b = fmt.Appendf(b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := len(b)
	b = fmt.Appendf(b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, n := range at {
		b = fmt.Appendf(b, "%010d 00000 n \n", n)
	}
	return fmt.Appendf(b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
}

func content(s string) string { return fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(s), s) }

const (
	catalog = "<</Type/Catalog/Pages 2 0 R>>"
	onePage = "<</Type/Pages/Kids[3 0 R]/Count 1/MediaBox[0 0 300 300]/Resources<<>>>>"
	redBox  = "1 0 0 rg 100 50 40 20 re f" // from 100,50 to 140,70
)

func use(t *testing.T, data []byte) (*Document, *Template) {
	t.Helper()
	s, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	d := New("P", "pt", "", "")
	p, err := d.ImportPage(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	d.AddPageSize(w, h)
	d.UseTemplate(p, 0, 0, 0, 0)
	return d, p
}

func TestImportCropsAndTurnsAsAViewer(t *testing.T) {
	red, white := color.RGBA{255, 0, 0, 255}, color.RGBA{255, 255, 255, 255}
	for _, c := range []struct {
		rotate, w, h, x, y int // the size, and the middle of the box from the top left
	}{{0, 200, 100, 80, 50}, {90, 100, 200, 50, 80}, {180, 200, 100, 120, 50}, {270, 100, 200, 50, 120}, {-90, 100, 200, 50, 120}} {
		d, p := use(t, file(catalog, onePage,
			fmt.Sprintf("<</Type/Page/Parent 2 0 R/CropBox[40 10 240 110]/Rotate %d/Contents 4 0 R>>", c.rotate), content(redBox)))
		if w, h := p.Size(); w != float64(c.w) || h != float64(c.h) {
			t.Fatalf("turned by %d: the size is %v x %v", c.rotate, w, h)
		}
		img := render(t, output(t, d))
		wantColor(t, img, c.x, c.y, red)
		wantColor(t, img, c.w-c.x, c.h-c.y+12*(c.h/200), white)
	}
}

// A page that sets no colour and no line width has a black line of 1 point, also in a document with other ones.
func TestImportStartsWithTheStateOfANewPage(t *testing.T) {
	s, err := Open(file(catalog, onePage, "<</Type/Page/Contents 4 0 R>>", content("0 150 m 300 150 l S 0 0 50 50 re f")))
	if err != nil {
		t.Fatal(err)
	}
	d := New("P", "pt", "", "")
	d.SetLineWidth(40)
	d.SetDrawColor(255, 0, 0)
	d.SetFillColor(255, 0, 0)
	d.AddPageSize(300, 300)
	p, err := d.ImportPage(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.UseTemplate(p, 0, 0, 0, 0)
	img := render(t, output(t, d))
	wantColor(t, img, 150, 140, color.RGBA{255, 255, 255, 255})
	wantColor(t, img, 20, 280, color.RGBA{0, 0, 0, 255})
}

// The same content may come several times, and a template may come from a document with another unit.
func TestImportRepeatsContentAndConvertsUnits(t *testing.T) {
	s, err := Open(file(catalog, onePage, "<</Type/Page/Contents[4 0 R 5 0 R 4 0 R]>>", content("1 0 0 1 50 0 cm"), content("1 0 0 rg")+"", "0"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := New("P", "mm", "", "").ImportPage(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	d := New("P", "pt", "", "")
	d.SetCompression(false)
	d.AddPageSize(300, 300)
	d.UseTemplate(p, 0, 0, 0, 0)
	out := string(output(t, d))
	if !strings.Contains(out, "1 0 0 1 50 0 cm\n1 0 0 rg\n1 0 0 1 50 0 cm\n") {
		t.Error("the content is not repeated")
	}
	if !strings.Contains(out, "1 0 0 1 0 0 cm /X1 Do") {
		t.Errorf("the page is in the wrong place: %q", d.page.content)
	}
}

func TestImportReadsTheLastRevision(t *testing.T) {
	old := file(catalog, onePage, "<</Type/Page/Parent 2 0 R/Contents 4 0 R>>", content("0 0 1 rg 0 0 300 300 re f"))
	first := bytes.LastIndex(old, []byte("xref\n0"))
	at := len(old)
	data := fmt.Appendf(old, "4 0 obj\n%s\nendobj\n", content("1 0 0 rg 0 0 300 300 re f"))
	start := len(data)
	data = fmt.Appendf(data, "xref\n4 1\n%010d 00000 n \ntrailer\n<</Size 5/Root 1 0 R/Prev %d>>\nstartxref\n%d\n%%%%EOF\n", at, first, start)
	d, _ := use(t, data)
	wantColor(t, render(t, output(t, d)), 150, 150, color.RGBA{255, 0, 0, 255})
}

// The objects are in an object stream and the table is a stream with a predictor, as most programs write today.
func TestImportReadsObjectStreams(t *testing.T) {
	objects := []string{catalog, onePage, "<</Type/Page/Parent 2 0 R/Contents[5 0 R 6 0 R]>>"}
	var head, body string
	for i, o := range objects {
		head += fmt.Sprintf("%d %d ", i+1, len(body))
		body += o + " "
	}
	b := []byte("junk\n%PDF-1.5\n")
	const junk = 5
	at := map[int]int{}
	add := func(n int, d string, data []byte) {
		at[n] = len(b) - junk
		b = fmt.Appendf(b, "%d 0 obj\n<<%s/Length %d>>\nstream\n%s\nendstream\nendobj\n", n, d, len(data), data)
	}
	add(4, fmt.Sprintf("/Type/ObjStm/N 3/First %d/Filter/FlateDecode", len(head)), pack([]byte(head+body)))
	add(5, "/Filter/FlateDecode", pack([]byte("1 0 0 rg 0 0")))
	add(6, "/Filter[/ASCIIHexDecode]", []byte(fmt.Sprintf("%X>", " 300 300 re f")))
	at[7] = len(b) - junk
	var rows []byte
	above := make([]byte, 6)
	for n := range 8 {
		row := make([]byte, 6)
		switch {
		case n >= 1 && n <= 3:
			row[0], row[4], row[5] = 2, 4, byte(n-1)
		case n >= 4:
			row[0] = 1
			binary.BigEndian.PutUint32(row[1:], uint32(at[n]))
		}
		rows = append(rows, 2)
		for i := range row {
			rows = append(rows, row[i]-above[i])
		}
		above = row
	}
	start := len(b) - junk
	add(7, "/Type/XRef/Size 8/W[1 4 1]/Root 1 0 R/Filter/FlateDecode/DecodeParms<</Predictor 12/Columns 6>>", pack(rows))
	b = fmt.Appendf(b, "startxref\n%d\n%%%%EOF\n", start)
	d, _ := use(t, b)
	wantColor(t, render(t, output(t, d)), 150, 150, color.RGBA{255, 0, 0, 255})
}

func TestImportOfAnOwnDocumentKeepsTheTextAndSharesObjects(t *testing.T) {
	a := newTest(t)
	for range 3 {
		a.AddPage()
		a.Cell(0, 10, "Привет (one)")
	}
	pdf := output(t, a)
	s, err := Open(pdf)
	if err != nil {
		t.Fatal(err)
	}
	b := New("", "", "", "")
	for n := 1; n <= s.PageCount(); n++ {
		p, err := b.ImportPage(s, n)
		if err != nil {
			t.Fatal(err)
		}
		b.AddPage()
		b.UseTemplate(p, 0, 0, 0, 0)
	}
	b.SetProtection(Protection{})
	out := output(t, b)
	if len(out) > len(pdf)*13/10 {
		t.Errorf("the file grew from %d to %d bytes", len(pdf), len(out))
	}
	if n := strings.Count(tool(t, out, "pdftotext"), "Привет (one)"); n != 3 {
		t.Errorf("the text is there %d times", n)
	}
	if _, err := b.ImportPage(s, 4); err == nil {
		t.Error("a page that does not exist is no error")
	}
}

func TestValuesOfASource(t *testing.T) {
	for in, want := range map[string]any{
		`(\061\101\377\060\7\18\1234\400)`: str("1A\xFF0\x07\x018S4\x00"),
		"(a\r\nb\rc\nd\\\r\ne\\re)":        str("a\r\nb\rc\nde\re"),
		"+inf":                             keyword("+inf"),
		"1_0":                              keyword("1_0"),
		"0x1p2":                            keyword("0x1p2"),
		"-.5":                              -0.5,
	} {
		l := lexer{data: []byte(in)}
		if got, err := l.value(0); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q is %#v, want %#v, error %v", in, got, want, err)
		}
	}
}

func TestADamagedFileIsAnError(t *testing.T) {
	good := file(catalog, onePage, "<</Type/Page/Contents 4 0 R>>", content(redBox))
	for label, data := range map[string][]byte{
		"empty":       nil,
		"no pdf":      []byte("hello"),
		"cut":         good[:len(good)/2],
		"circle":      file(catalog, "<</Kids[2 0 R]>>"),
		"no pages":    file(catalog, "<</Kids[]>>"),
		"self":        file("1 0 R"),
		"deep":        file(catalog, strings.Repeat("[", 100_000)),
		"huge table":  []byte("%PDF-1.4\nxref\n0 999999999999\nstartxref\n9\n"),
		"wrong place": bytes.Replace(good, []byte("startxref\n"), []byte("startxref\n1"), 1),
	} {
		if _, err := Open(data); err == nil {
			t.Errorf("%s: no error", label)
		}
	}
}

func FuzzOpen(f *testing.F) {
	f.Add(file(catalog, onePage, "<</Type/Page/Contents 4 0 R>>", content(redBox)))
	d := New("", "", "", "")
	d.AddPage()
	d.SetFont("Times", "", 12)
	d.Cell(0, 10, "x")
	var b bytes.Buffer
	d.Output(&b)
	f.Add(b.Bytes())
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Open(data)
		if err != nil {
			return
		}
		d := New("", "", "", "")
		for n := 1; n <= min(s.PageCount(), 5); n++ {
			p, err := d.ImportPage(s, n)
			if err != nil {
				t.Fatal(err)
			}
			d.AddPage()
			d.UseTemplate(p, 0, 0, 0, 0)
		}
		d.Output(&bytes.Buffer{})
	})
}
