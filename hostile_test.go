package pdfkern

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image/color"
	"io"
	"os"
	"regexp"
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

// A small file must not take much memory or time, and must not stop the program. The memory is all that was ever used.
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

	// One stream with a large dictionary, used 20,000 times.
	repeated := file(catalog, onePage, "<</Type/Page/Contents["+strings.Repeat("4 0 R ", 20_000)+"]>>",
		"<</X["+strings.Repeat("0 ", 20_000)+"]/Length 1>>\nstream\nq\nendstream")
	filters := file(catalog, onePage, "<</Type/Page/Contents[4 0 R 4 0 R]>>",
		"<</Filter["+strings.Repeat("/AHx ", 20_000)+"]/DecodeParms["+strings.Repeat("5 0 R ", 20_000)+"]/Length 1>>\nstream\n>\nendstream",
		"<</X["+strings.Repeat("0 ", 20_000)+"]>>")
	// Every object is a string with all the later objects, or a comment with them.
	nested := func(before, after string) []byte {
		const n = 20_000
		b := []byte("%PDF-1.4\n1 0 obj" + catalog + "endobj\n2 0 obj" + onePage + "endobj\n")
		rows := fmt.Appendf(nil, "%010d 00000 n \n%010d 00000 n \n", 9, bytes.Index(b, []byte("2 0 obj")))
		at := len(b)
		b = append(b, "3 0 obj<</Type/Page/Resources<</A["...)
		for i := range n {
			b = fmt.Appendf(b, "%d 0 R ", i+4)
		}
		b = append(b, "]>>>>endobj\n"...)
		rows = fmt.Appendf(rows, "%010d 00000 n \n", at)
		for i := range n {
			rows = fmt.Appendf(rows, "%010d 00000 n \n", len(b))
			b = fmt.Appendf(b, "%d 0 obj%s", i+4, before)
		}
		b = append(b, after...)
		return fmt.Appendf(b, "\nxref\n0 %d\n0000000000 65535 f \n%strailer\n<</Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", n+4, rows, len(b)+1)
	}

	zeros := strings.Repeat("0 ", 200_000)
	shared := []string{catalog, onePage, "", "<</X[" + zeros + "]>>"} // many streams with one large dictionary for their filter
	var refs strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&refs, "%d 0 R ", i+5)
		shared = append(shared, "<</Filter/AHx/DecodeParms 4 0 R/Length 1>>\nstream\n>\nendstream")
	}
	shared[2] = "<</Type/Page/Contents[" + refs.String() + "]>>"
	kids, leaves := strings.Builder{}, []string{catalog, "", "[" + zeros + "0]"} // many pages with one large object in their box
	for i := range 3000 {
		fmt.Fprintf(&kids, "%d 0 R ", i+4)
		leaves = append(leaves, "<</Type/Page/MediaBox[0 0 3 0 R 3 0 R]>>")
	}
	leaves[1] = "<</Kids[" + kids.String() + "]>>"
	leaves[2] = "%" + zeros + "\n9"
	after := append([]string{}, leaves...)
	after[2] = "9 %" + zeros
	bomb := pack(append([]byte(">"), make([]byte, 32<<20)...)) // what a filter cuts off
	bombs := []string{catalog, onePage, ""}
	refs.Reset()
	for i := range 40 {
		fmt.Fprintf(&refs, "%d 0 R ", i+4)
		bombs = append(bombs, fmt.Sprintf("<</Filter[/Fl/AHx]/Length %d>>\nstream\n%s\nendstream", len(bomb), bomb))
	}
	bombs[2] = "<</Type/Page/Contents[" + refs.String() + "]>>"
	cut := []string{catalog, "", bombs[3]} // the same for many pages
	kids.Reset()
	for i := range 40 {
		fmt.Fprintf(&kids, "%d 0 R ", i+4)
		cut = append(cut, "<</Type/Page/Contents[3 0 R 3 0 R]>>")
	}
	cut[1] = "<</Kids[" + kids.String() + "]>>"
	chain := []byte("%PDF-1.4\n") // each table is in the comment of the one before
	const tables, width = 20_000, 32
	for i := range tables {
		chain = fmt.Appendf(chain, "%-*s", width, fmt.Sprintf("xref trailer<</Prev %d%%", 9+width*(i+1)))
	}
	chain = append(chain, "\n>>\nstartxref\n9\n"...)

	use := func(data []byte) func() error {
		return func() error {
			s, err := Open(data)
			if err != nil {
				return err
			}
			d := New("", "", "", "")
			for n := range s.PageCount() {
				p, err := d.ImportPage(s, n+1)
				if err != nil {
					return err
				}
				d.AddPage()
				d.UseTemplate(p, 0, 0, 0, 0)
			}
			return d.Output(io.Discard)
		}
	}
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
		"one content many times":  {use(repeated), ""},
		"content in a circle":     {use(file(catalog, onePage, "<</Type/Page/Contents[4 0 R]>>", "4 0 R")), "circle"},
		"one large parameter":     {use(file(shared...)), "overlap"},
		"one large box":           {open(file(leaves...)), "overlap"},
		"output that is cut off":  {use(file(bombs...)), "too large"},
		"tables in comments":      {open(chain), "overlap"},
		"comment after a number":  {open(file(after...)), "overlap"},
		"output for many pages":   {use(file(cut...)), "too large"},
		"many filters":            {use(filters), "too many filters"},
		"objects in strings":      {use(nested("(", strings.Repeat(")", 20_000))), "overlap"},
		"objects in comments":     {use(nested("%", "\n0 ")), "overlap"},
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
		most := uint64(200)
		if label == "output that is cut off" || label == "output for many pages" || label == "one large parameter" { // up to the limit for one page or document
			most = 2500 // with the race detector; without a limit it is more than that
		}
		if used, took := (after.TotalAlloc-before.TotalAlloc)>>20, time.Since(start); used > most || took > time.Minute {
			t.Errorf("%s: %d MB in %v", label, used, took)
		}
	}
}

// Files that share much between their pages are no attack.
func TestPagesMayShareMuch(t *testing.T) {
	background := content(strings.Repeat("0 0 1 1 re f\n", 8000)) // 100 KB for each page
	objects := []string{catalog, "", background}
	var kids strings.Builder
	for i := range 500 {
		fmt.Fprintf(&kids, "%d 0 R ", 2*i+4)
		objects = append(objects, fmt.Sprintf("<</Type/Page/Contents[3 0 R %d 0 R]>>", 2*i+5), content(redBox))
	}
	objects[1] = "<</Kids[" + kids.String() + "]>>"

	searched := append([]string{}, objects...) // the end of the background has to be searched
	searched[2] = regexp.MustCompile(`/Length \d+`).ReplaceAllString(background, "/Length 1 0 R")
	if searched[2] == background {
		t.Fatal("the length is the same")
	}

	kids.Reset()
	images := strings.Repeat("/Image 5000 0 R ", 1000) // a list for each page, packed to nearly nothing
	body := catalog + " "
	starts := []int{0, len(body)}
	for i := range 800 {
		fmt.Fprintf(&kids, "%d 0 R ", i+3)
	}
	body += "<</Kids[" + kids.String() + "]>> "
	for range 800 {
		starts = append(starts, len(body))
		body += "<</Type/Page/Resources<</XObject<<" + images + ">>>>>> "
	}
	packed := objectStream("/FlateDecode", func(i int) int { return starts[i] }, len(starts), body)

	for label, data := range map[string][]byte{"a background": file(objects...), "a background without a length": file(searched...), "lists in an object stream": packed} {
		s, err := Open(data)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			continue
		}
		d := New("", "", "", "")
		for n := range s.PageCount() {
			p, err := d.ImportPage(s, n+1)
			if err != nil {
				t.Fatal(err)
			}
			d.AddPage()
			d.UseTemplate(p, 0, 0, 0, 0)
		}
		if err := d.Output(io.Discard); err != nil || d.PageCount() < 500 {
			t.Errorf("%s: %d pages, error %v", label, d.PageCount(), err)
		}
	}
}

// A file with objects in each other gives the same result for a page, whatever was read from it before.
func TestAPageDoesNotDependOnEarlierDocuments(t *testing.T) {
	s, err := Open(file(catalog, "<</Kids[3 0 R 4 0 R]/MediaBox[0 0 300 300]>>", "<</Type/Page/Contents 5 0 R>>",
		"<</Type/Page/Contents 5 0 R/Resources<</A 6 0 R>>>>", content(redBox), "("+strings.Repeat("x", 100_000)+")"))
	if err != nil {
		t.Fatal(err)
	}
	draw := func(page int) []byte {
		d := New("", "", "", "")
		d.SetCreationDate(time.Unix(0, 0))
		p, err := d.ImportPage(s, page)
		if err != nil {
			t.Fatal(err)
		}
		d.AddPage()
		d.UseTemplate(p, 0, 0, 0, 0)
		return output(t, d)
	}
	first := draw(1)
	for range 300 { // much more than the limit of one document
		draw(2)
	}
	if !bytes.Equal(first, draw(1)) {
		t.Error("the page has changed")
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
