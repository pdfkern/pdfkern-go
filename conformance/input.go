package main

import (
	"bytes"
	"encoding/ascii85"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pdfkern/pdfkern-go"
)

// writeInput writes the files that the cases read.
func writeInput(in string) {
	save := func(name string, data []byte) { check(os.WriteFile(filepath.Join(in, name), data, 0o644)) }
	for _, name := range []string{"DejaVuSans.ttf", "NotoSansHebrew-Light.ttf", "NotoSansArabic-Light.ttf", "NotoSansThai-Light.ttf",
		"DejaVuSans-LICENSE.txt", "NotoSans-LICENSE.txt"} {
		b, err := os.ReadFile(filepath.Join("..", "testdata", name))
		check(err)
		save(name, b)
		if name == "DejaVuSans.ttf" { // without anchors and with the older table for the kerning
			save("NoGPOS.ttf", bytes.Replace(b, []byte("GPOS"), []byte("GPOX"), 1))
		}
	}
	writeImages(save)
	for name, data := range sources() {
		save(name+".pdf", data)
	}
}

func writeImages(save func(string, []byte)) {
	const w, h = 23, 17
	box := image.Rect(0, 0, w, h)
	rgb, rgba, deep := image.NewNRGBA(box), image.NewNRGBA(box), image.NewNRGBA64(box)
	gray, gray16, rgb16 := image.NewGray(box), image.NewGray16(box), image.NewRGBA64(box)
	colors := color.Palette{color.NRGBA{}, color.NRGBA{100, 100, 50, 255}, color.NRGBA{200, 10, 50, 255}, color.NRGBA{20, 10, 250, 255}}
	holes, solid := image.NewPaletted(box, colors), image.NewPaletted(box, colors[1:])
	for y := range h {
		for x := range w {
			c := color.NRGBA{uint8(x * 200 / w), uint8(y * 200 / h), uint8(x * y), 255}
			rgb.SetNRGBA(x, y, c)
			c.A = uint8(x * 11)
			rgba.SetNRGBA(x, y, c)
			deep.SetNRGBA64(x, y, color.NRGBA64{uint16(x * 2800), uint16(y * 3800), 0x1234, uint16(x * y * 170)})
			gray.SetGray(x, y, color.Gray{uint8(x * y)})
			gray16.SetGray16(x, y, color.Gray16{uint16(x * y * 170)})
			rgb16.SetRGBA64(x, y, color.RGBA64{uint16(x * 2800), uint16(y * 3800), 0x1234, 0xFFFF})
			holes.SetColorIndex(x, y, uint8((x+y)%4))
			solid.SetColorIndex(x, y, uint8((x+y)%3))
		}
	}
	for name, img := range map[string]image.Image{"rgb": rgb, "rgba": rgba, "rgba16": deep, "gray": gray, "gray16": gray16, "rgb16": rgb16,
		"palette-holes": holes, "palette": solid} {
		var b bytes.Buffer
		check(png.Encode(&b, img))
		save(name+".png", b.Bytes())
	}
	// What the encoder of Go does not write: gray with alpha, transparent gray and RGB, and interlaced pictures.
	var ga, g1, t2, g2 []byte
	for y := range h {
		ga, g1, t2, g2 = append(ga, byte(y%5)), append(g1, 0), append(t2, 0), append(g2, 0)
		for x := range w {
			ga = append(ga, byte(x*9+y), byte(x*y))
			c := rgb.NRGBAAt(x/4, y/4)
			t2 = append(t2, c.R, c.G, c.B)
		}
		for range (w + 7) / 8 {
			g1 = append(g1, byte(y*37))
		}
		for range (2*w + 7) / 8 {
			g2 = append(g2, byte(y*37))
		}
	}
	save("gray-alpha.png", rawPNG(w, h, 8, 4, 0, nil, ga))
	var full, hole []byte // opaque with each filter, and the same with one pixel that is not
	for y := range byte(10) {
		for _, rows := range []*[]byte{&full, &hole} {
			*rows = append(*rows, y%5)
			for x := range byte(8) {
				a := byte(0) // what each filter leaves of 255
				switch {
				case y == 0 || y%5 == 0 || y%5 == 1 && x == 0:
					a = 255
				case y%5 == 3 && x == 0:
					a = 128
				}
				if rows == &hole && y == 9 && x == 7 {
					a = 200
				}
				*rows = append(*rows, x*9, y*7, 30, a)
			}
		}
	}
	save("opaque-filters.png", rawPNG(8, 10, 8, 6, 0, nil, full))
	save("hole-filters.png", rawPNG(8, 10, 8, 6, 0, nil, hole))
	save("bad-filter.png", rawPNG(1, 2, 8, 6, 0, nil, []byte{0, 1, 2, 3, 4, 5, 1, 2, 3, 4}))
	save("gray1.png", rawPNG(w, h, 1, 0, 0, nil, g1))
	save("gray2-trns.png", rawPNG(w, h, 2, 0, 0, []byte{0, 2}, g2))
	c := rgb.NRGBAAt(2, 2)
	save("rgb-trns.png", rawPNG(w, h, 8, 2, 0, []byte{0, c.R, 0, c.G, 0, c.B}, t2))
	save("interlaced.png", rawPNG(w, h, 8, 6, 1, nil, interlace(rgba)))

	var b bytes.Buffer
	check(jpeg.Encode(&b, rgb, &jpeg.Options{Quality: 90}))
	save("rgb.jpg", b.Bytes())
	save("cut.jpg", b.Bytes()[:b.Len()/2])
	b.Reset()
	check(jpeg.Encode(&b, gray, nil))
	save("gray.jpg", b.Bytes())
	b.Reset()
	check(gif.Encode(&b, holes, nil))
	save("holes.gif", b.Bytes())
	b.Reset()
	check(gif.Encode(&b, solid, nil))
	save("solid.gif", b.Bytes())
	save("cut.png", rawPNG(w, h, 8, 4, 0, nil, ga)[:90])
	save("short.png", rawPNG(w, h, 8, 4, 0, nil, ga[:200]))
	save("wide.png", rawPNG(200_000_000, 1, 8, 6, 0, nil, make([]byte, 1000)))
}

func rawPNG(w, h uint32, depth, kind, interlaced byte, trns, rows []byte) []byte {
	b := []byte("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
		body := append([]byte(kind), data...)
		b = binary.BigEndian.AppendUint32(append(b, body...), crc32.ChecksumIEEE(body))
	}
	size := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
	chunk("IHDR", append(size, depth, kind, 0, 0, interlaced))
	if trns != nil {
		chunk("tRNS", trns)
	}
	packed := pack(rows)
	chunk("IDAT", packed[:len(packed)/2]) // in two parts
	chunk("IDAT", packed[len(packed)/2:])
	chunk("IEND", nil)
	return b
}

func interlace(img *image.NRGBA) (rows []byte) {
	for _, p := range [7][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
		for y := p[1]; y < img.Rect.Dy(); y += p[3] {
			if p[0] >= img.Rect.Dx() {
				break
			}
			rows = append(rows, 0)
			for x := p[0]; x < img.Rect.Dx(); x += p[2] {
				c := img.NRGBAAt(x, y)
				rows = append(rows, c.R, c.G, c.B, c.A)
			}
		}
	}
	return rows
}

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

// ascii85Stream has a line break in the data, and "z" for four zero bytes that start a group.
func ascii85Stream(filter, s string) string {
	data := make([]byte, ascii85.MaxEncodedLen(len(s)))
	data = data[:ascii85.Encode(data, []byte(s))]
	text := string(data[:7]) + "\n" + string(data[7:]) + "~>"
	return fmt.Sprintf("<</Filter%s/Length %d>>\nstream\n%s\nendstream", filter, len(text), text)
}

func content(s string) string { return fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(s), s) }

const (
	catalog = "<</Type/Catalog/Pages 2 0 R>>"
	onePage = "<</Type/Pages/Kids[3 0 R]/Count 1/MediaBox[0 0 300 300]/Resources<<>>>>"
	redBox  = "1 0 0 rg 100 50 40 20 re f"
)

// sources are the PDF files. Those with a name that starts with "bad-" are damaged.
func sources() map[string][]byte {
	good := file(catalog, onePage, "<</Type/Page/Contents 4 0 R>>", content(redBox))
	m := map[string][]byte{
		"good":           good,
		"bad-empty":      nil,
		"bad-no-pdf":     []byte("hello"),
		"bad-cut":        good[:len(good)/2],
		"bad-circle":     file(catalog, "<</Kids[2 0 R]>>"),
		"bad-no-pages":   file(catalog, "<</Kids[]>>"),
		"bad-self":       file("1 0 R"),
		"bad-deep":       file(catalog, strings.Repeat("[", 100_000)),
		"bad-huge-table": []byte("%PDF-1.4\nxref\n0 999999999999\nstartxref\n9\n"),
		"bad-place":      bytes.Replace(good, []byte("startxref\n"), []byte("startxref\n1"), 1),
		"bad-length":     file(catalog, "3 0 R", "<</Length 3 0 R>>\nstream\nx\nendstream"),
		"object-stream":  objectStream(),
		"two-contents":   file(catalog, onePage, "<</Type/Page/Contents[4 0 R 5 0 R]>>", content("1 0 0 rg 0 0"), content(" 300 300 re f")),
		"repeated":       file(catalog, onePage, "<</Type/Page/Contents[4 0 R 5 0 R 4 0 R 6 0 R]>>", content("1 0 0 1 50 0 cm"), content(redBox), "<<>>"),
		"ascii85":        file(catalog, onePage, "<</Type/Page/Contents[4 0 R 5 0 R]>>", ascii85Stream("/ASCII85Decode", "1 0 0 rg\x00\x00\x00\x00 0 0 90 90 re f"), ascii85Stream("/A85", "0 1 0 rg 9 9 9 9 re f")),
		"small-numbers":  file(catalog, "<</Kids[3 0 R]/MediaBox[0 0 300.123456789 300]>>", "<</Type/Page/Contents 4 0 R/Resources<</XObject<</A 5 0 R>>>>>>", content("/A Do"), "<</Subtype/Form/BBox[0 0 90000000 90000000]/Matrix[0.000004 0 0 -.000004 +0 4.]/Length 35>>\nstream\n1 0 0 rg 0 0 90000000 90000000 re f \nendstream"),
		"strings-and-more": file(catalog, onePage, "<</Type/Page/Contents 4 0 R/Resources<</Properties<</A 5 0 R/B#20b 6 0 R>>>>/UserUnit 2>>", content(redBox), `<</A(a\(b\)\n\101\7\061\377\060 (nested) \
x`+"one\r\ntwo\rthree"+`)/B<48 65 6C6>/C true/D null/E[1 -2 3.50 .5 /N#41me]/F 4 0 R/G 3 0 R>>`, "[5 0 R 6 0 R 99 0 R % a comment\n/x]"),
	}
	for _, turn := range []int{0, 90, 180, 270, -90, 450} {
		m[fmt.Sprintf("turned%d", turn)] = file(catalog, onePage,
			fmt.Sprintf("<</Type/Page/Parent 2 0 R/CropBox[40 10 240.5 110]/Rotate %d/Contents 4 0 R>>", turn), content(redBox))
	}
	old := file(catalog, onePage, "<</Type/Page/Parent 2 0 R/Contents 4 0 R>>", content("0 0 1 rg 0 0 300 300 re f"))
	first, at := bytes.LastIndex(old, []byte("xref\n0")), len(old)
	edited := fmt.Appendf(old, "4 0 obj\n%s\nendobj\n", content(redBox))
	start := len(edited)
	m["edited"] = fmt.Appendf(edited, "xref\n4 1\n%010d 00000 n \ntrailer\n<</Size 5/Root 1 0 R/Prev %d>>\nstartxref\n%d\n%%%%EOF\n", at, first, start)

	// A document of this library with two pages that share a font and a picture, packed by it.
	d := pdfkern.New("P", "mm", "A5", "")
	d.SetCreationDate(time.Unix(0, 0))
	font, err := os.ReadFile("../testdata/DejaVuSans.ttf")
	check(err)
	d.AddUTF8FontFromBytes("dejavu", "", font)
	d.SetFont("dejavu", "", 12)
	for range 2 {
		d.AddPage()
		d.Cell(0, 10, "Привет (one)")
		d.RegisterImageReader("x", "", bytes.NewReader(rawPNG(2, 1, 8, 6, 0, nil, []byte{0, 255, 0, 0, 128, 0, 255, 0, 255})))
		d.Image("x", 20, 50, 10, 0, false, "", 0, "")
	}
	var b bytes.Buffer
	check(d.Output(&b))
	m["own"] = b.Bytes()
	d = pdfkern.New("P", "mm", "A5", "")
	d.AddPage()
	d.SetCreationDate(time.Unix(0, 0))
	d.SetProtection(pdfkern.Protection{OwnerPassword: "o", Cipher: pdfkern.RC4}) // AES has random parts
	b = bytes.Buffer{}
	check(d.Output(&b))
	m["bad-encrypted"] = b.Bytes()
	return m
}

// objectStream is a PDF with its objects in an object stream, and a table that is a stream with a predictor.
func objectStream() []byte {
	var head, body string
	for i, o := range []string{catalog, onePage, "<</Type/Page/Parent 2 0 R/Contents[5 0 R 6 0 R]>>"} {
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
	return fmt.Appendf(b, "startxref\n%d\n%%%%EOF\n", start)
}
