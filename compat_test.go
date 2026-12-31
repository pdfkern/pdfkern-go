package pdfkern

import (
	"image/color"
	"math"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestKerning(t *testing.T) {
	d := newTest(t)
	near := func(got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	kerned := d.GetStringWidth("AV")
	near(kerned, d.GetStringWidth("A")+d.GetStringWidth("V")+d.units(d.font.ttf.kern(d.font.ttf.glyph('A'), d.font.ttf.glyph('V'))))
	d.SetKerning(false)
	loose := d.GetStringWidth("AV")
	near(loose, d.GetStringWidth("A")+d.GetStringWidth("V"))
	if kerned >= loose {
		t.Errorf("AV is %v wide with kerning and %v without", kerned, loose)
	}
	d.SetKerning(true)
	d.SetTFPDFCompat(true)
	near(d.GetStringWidth("AV"), loose)
	d.SetTFPDFCompat(false)

	// The older table kern gives the same distances as GPOS in this font.
	f := *d.font.ttf
	f.pairs, f.kerned = nil, nil
	f.findOldPairs()
	if a, v := f.glyph('A'), f.glyph('V'); f.kern(a, v) != d.font.ttf.kern(a, v) || f.kern(a, v) == 0 {
		t.Errorf("the table kern gives %d, GPOS %d", f.kern(a, v), d.font.ttf.kern(a, v))
	}

	// A line that fits with kerning is not broken, and what is drawn is as wide as what is measured.
	w := d.GetStringWidth("AVAVAV AVAVAV") + 2*d.cellMargin
	if lines := d.SplitText("AVAVAV AVAVAV", w); len(lines) != 1 {
		t.Errorf("the lines are %q", lines)
	}
	d.AddPage()
	d.Text(20, 20, "AVAVAV To")
	if text := tool(t, output(t, d), "pdftotext"); !strings.Contains(text, "AVAVAV To") {
		t.Errorf("the text is %q", text)
	}
}

func TestKerningFromRightToLeft(t *testing.T) {
	d := newTest(t)
	// No free Hebrew font of the tests has kerning, so give this one a distance.
	alef, bet := d.char('א'), d.char('ב')
	if alef.code == 0 || bet.code == 0 {
		t.Fatal("the font has no Hebrew")
	}
	d.font.ttf.kerned = map[[2]int]int{{alef.code, bet.code}: -100}
	list := d.chars("אב") // drawn as bet, alef: the space is before alef
	if len(list) != 2 || list[0].code != bet.code || list[0].kern != 0 || list[1].kern != -100 {
		t.Errorf("the letters are %+v", list)
	}
	if list := d.chars("a אב b"); widthOf(list) != widthOf(d.logical("a אב b")) {
		t.Error("the width depends on the order")
	}
}

func TestWordSpacing(t *testing.T) {
	d := newTest(t)
	before := d.GetStringWidth("a b c")
	d.SetWordSpacing(5)
	if got := d.GetStringWidth("a b c"); math.Abs(got-before-10) > 0.01 {
		t.Errorf("two spaces add %v", got-before)
	}
}

func TestGradientsLayersAndSpotColours(t *testing.T) {
	d := New("P", "pt", "A4", "")
	d.AddPage()
	d.LinearGradient(100, 100, 100, 100, 255, 0, 0, 0, 0, 255, 0, 0, 1, 0)
	d.RadialGradient(300, 100, 100, 100, 255, 255, 255, 0, 128, 0, 0.5, 0.5, 0.5, 0.5, 0.5)
	d.AddSpotColor("Deep black", 0, 0, 0, 100)
	d.SetFillSpotColor("Deep black", 100)
	d.Rect(100, 300, 50, 50, "F")
	if name, _, _, _, k := d.GetFillSpotColor(); name != "Deep black" || k != 100 {
		t.Errorf("the spot colour is %q %d", name, k)
	}
	d.SetFillColor(255, 0, 0)
	shown, hidden := d.AddLayer("Shown", true), d.AddLayer("Hidden", false)
	d.BeginLayer(shown)
	d.Rect(200, 300, 50, 50, "F")
	d.BeginLayer(hidden)
	d.Rect(300, 300, 50, 50, "F")
	d.AddPage() // ends the layer
	d.Rect(10, 10, 10, 10, "F")
	img := render(t, output(t, d))
	wantColor(t, img, 101, 150, color.RGBA{R: 253, B: 2})
	wantColor(t, img, 150, 150, color.RGBA{R: 127, B: 128})
	wantColor(t, img, 198, 150, color.RGBA{R: 2, B: 253})
	wantColor(t, img, 350, 150, color.RGBA{R: 253, G: 254, B: 253})
	wantColor(t, img, 303, 103, color.RGBA{G: 128})
	wantColor(t, img, 225, 325, color.RGBA{R: 255})
	wantColor(t, img, 325, 325, color.RGBA{R: 255, G: 255, B: 255})
	if r, g, b, _ := img.At(125, 325).RGBA(); r>>8 > 60 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("the spot colour is drawn as %v", img.At(125, 325))
	}
}

func TestShapesAndTransformations(t *testing.T) {
	white, red := color.RGBA{R: 255, G: 255, B: 255}, color.RGBA{R: 255}
	d := New("P", "pt", "A4", "")
	d.AddPage()
	d.SetFillColor(255, 0, 0)
	d.Arc(100, 100, 50, 50, 0, 0, 180, "F")        // the upper half
	d.RoundedRect(200, 50, 100, 100, 40, "2", "F") // only the top right corner is round
	d.ClipRoundedRect(350, 50, 100, 100, 40, false)
	d.Rect(350, 50, 100, 100, "F")
	d.ClipEnd()
	d.TransformBegin()
	d.TransformMirrorHorizontal(300)
	d.Rect(500, 200, 50, 50, "F") // goes to 50
	d.TransformEnd()
	d.TransformBegin()
	d.TransformSkewX(45, 200, 300)
	d.Rect(200, 200, 20, 100, "F") // leans to the right
	d.TransformEnd()
	d.SetFont("Helvetica", "B", 200)
	d.ClipText(50, 500, "I", false)
	d.LinearGradient(0, 300, 300, 300, 255, 0, 0, 255, 0, 0, 0, 0, 1, 0)
	d.ClipEnd()
	img := render(t, output(t, d))
	for _, p := range []struct {
		x, y int
		want color.RGBA
	}{
		{100, 70, red}, {100, 120, white}, {203, 53, red}, {297, 53, white}, {297, 147, red}, {353, 53, white}, {400, 100, red},
		{75, 225, red}, {525, 225, white}, {210, 298, red}, {305, 205, red}, {205, 205, white}, {78, 430, red}, {150, 430, white},
	} {
		wantColor(t, img, p.x, p.y, p.want)
	}
}

func TestDrawnTemplate(t *testing.T) {
	d := newTest(t)
	d.AliasNbPages("")
	d.SetFillColor(0, 0, 255)
	inner := d.CreateTemplateCustom(PointType{0, 0}, SizeType{20, 20}, func(p *Tpl) {
		p.SetFillColor(255, 0, 0)
		p.Rect(0, 0, 20, 10, "F")
	})
	stamp := d.CreateTemplate(func(p *Tpl) {
		p.UseTemplate(inner, 10, 10, 0, 0)
		p.Text(10, 50, "Stamp of {nb}")
	})
	for range 3 {
		d.AddPage()
		d.UseTemplate(stamp, 0, 0, 0, 0)
		d.UseTemplateScaled(inner, PointType{100, 10}, SizeType{40, 40})
		d.Rect(100, 100, 10, 10, "F") // still blue
	}
	pdf := output(t, d)
	img := render(t, pdf)
	mm := func(v float64) int { return int(v * 72 / 25.4) }
	wantColor(t, img, mm(15), mm(12), color.RGBA{R: 255})
	wantColor(t, img, mm(15), mm(25), color.RGBA{R: 255, G: 255, B: 255})
	wantColor(t, img, mm(135), mm(28), color.RGBA{R: 255})
	wantColor(t, img, mm(105), mm(105), color.RGBA{B: 255})
	if text := tool(t, pdf, "pdftotext"); strings.Count(text, "Stamp of 3") != 3 {
		t.Errorf("the text is %q", text)
	}
}

func TestTemplateMistakesAreErrors(t *testing.T) {
	other := newTest(t)
	foreign := other.CreateTemplate(func(p *Tpl) { p.Text(1, 1, "x") })
	for label, wrong := range map[string]func(d *Document){
		"a page":                   func(d *Document) { d.CreateTemplate(func(p *Tpl) { p.AddPage() }) },
		"a bookmark":               func(d *Document) { d.CreateTemplate(func(p *Tpl) { p.Bookmark("x", 0, 0) }) },
		"an end":                   func(d *Document) { d.CreateTemplate(func(p *Tpl) { p.Close() }) },
		"an open clipping":         func(d *Document) { d.CreateTemplate(func(p *Tpl) { p.TransformBegin() }) },
		"no size":                  func(d *Document) { d.CreateTemplateCustom(PointType{}, SizeType{}, func(*Tpl) {}) },
		"another document":         func(d *Document) { d.UseTemplate(foreign, 0, 0, 0, 0) },
		"a missing layer":          func(d *Document) { d.BeginLayer(0) },
		"a missing colour":         func(d *Document) { d.SetFillSpotColor("x", 1) },
		"a skew":                   func(d *Document) { d.TransformBegin(); d.TransformSkewX(90, 0, 0) },
		"a page number":            func(d *Document) { d.SetPage(2) },
		"a page box":               func(d *Document) { d.SetPageBox("x", 0, 0, 1, 1) },
		"a gradient":               func(d *Document) { d.LinearGradient(0, 0, 1, 1, 0, 0, 0, 0, 0, 0, math.NaN(), 0, 0, 0) },
		"a page box in a template": func(d *Document) { d.CreateTemplate(func(p *Tpl) { p.SetPageBox("crop", 0, 0, 1, 1) }) },
		"a negative radius":        func(d *Document) { d.RadialGradient(0, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -1) },
		"a negative dash":          func(d *Document) { d.SetDashPattern([]float64{-1}, 0) },
		"empty dashes":             func(d *Document) { d.SetDashPattern([]float64{0, 0}, 0) },
		"a style":                  func(d *Document) { d.Rect(0, 0, 1, 1, "X") },
		"an endless arc":           func(d *Document) { d.Arc(0, 0, 1, 1, 0, 0, math.Inf(1), "") },
	} {
		d := newTest(t)
		d.AddPage()
		if wrong(d); d.Ok() {
			t.Errorf("%s is no error", label)
		}
		d.ClearError()
		if d.Err() {
			t.Errorf("%s stays after ClearError", label)
		}
	}
}

func TestSetPage(t *testing.T) {
	d := newTest(t)
	footers := ""
	d.SetFooterFuncLpi(func(last bool) {
		d.SetXY(10, -10)
		d.Cellf(0, 5, "foot %d %v", d.PageNo(), last)
		footers += string(rune('0' + d.PageNo()))
	})
	d.AddPage()
	d.Text(10, 20, "contents")
	d.AddPageSize(100, 100)
	d.Text(10, 20, "chapter")
	chapter := d.PageNo()
	d.SetPage(1)
	if w, _ := d.GetPageSize(); d.PageNo() != 1 || w < 200 {
		t.Errorf("the page is %d, %v wide", d.PageNo(), w)
	}
	d.Text(50, 20, "is on page "+string(rune('0'+chapter)))
	d.AddPage()
	if d.PageNo() != 3 {
		t.Errorf("the new page is %d", d.PageNo())
	}
	d.SetPage(1)
	pages := strings.Split(tool(t, output(t, d), "pdftotext", "-layout"), "\f")
	if footers != "123" || !strings.Contains(pages[0], "is on page 2") || !strings.Contains(pages[0], "foot 1 false") ||
		!strings.Contains(pages[1], "foot 2 false") || !strings.Contains(pages[2], "foot 3 true") {
		t.Errorf("the footers are %s, the pages %q", footers, pages)
	}
}

func TestAttachmentsAndViewerSettings(t *testing.T) {
	for label, p := range map[string]*Protection{"plain": nil, "aes": {}} {
		t.Run(label, func(t *testing.T) {
			d := newTest(t)
			d.AddPage()
			d.SetAttachments([]Attachment{{Content: []byte("one"), Filename: "Grüße.txt"}})
			note := &Attachment{Content: []byte("two"), Filename: "note.txt", Description: "A note"}
			d.AddAttachmentAnnotation(note, 10, 10, 20, 20)
			d.AddAttachmentAnnotation(note, 50, 10, 20, 20)
			d.SetDisplayMode("fullpage", "two")
			d.SetJavascript("app.alert('x')")
			d.SetXmpMetadata([]byte("<x:xmpmeta xmlns:x='adobe:ns:meta/'/>"))
			d.SetModificationDate(time.Unix(86400*365, 0))
			d.SetPageBox("trimbox", 10, 20, 100, 200)
			if p != nil {
				d.SetProtection(*p)
			}
			pdf := output(t, d)
			info := tool(t, pdf, "pdfinfo", "-box")
			for _, want := range []string{"ModDate:", "1971", "28.35    56.69   311.81   623.62", "JavaScript:      yes", "Metadata Stream: yes"} {
				if !strings.Contains(info, want) {
					t.Errorf("there is no %q in\n%s", want, info)
				}
			}
			if _, err := exec.LookPath("pdfdetach"); err != nil {
				t.Skip("poppler has no pdfdetach")
			}
			if list := tool(t, pdf, "pdfdetach", "-list"); !strings.Contains(list, "Grüße.txt") || !strings.Contains(list, "note.txt") {
				t.Errorf("the attachments are %s", list)
			}
		})
	}
}

func TestSmallTextAndAlignedText(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	d.SetXY(10, 50)
	d.Write(8, "H")
	x := d.GetX()
	d.SubWrite(8, "2", 6, -4, 0, "")
	if points, _ := d.GetFontSize(); points != 12 || math.Abs(d.GetY()-50) > 1e-9 || d.GetX() <= x {
		t.Errorf("SubWrite leaves the size %v at %v, %v", points, d.GetX(), d.GetY())
	}
	for align, want := range map[string]float64{"L": 0, "C": 0.5, "R": 1} {
		d.WriteAligned(100, 5, "first line\nab", align)
		w := d.GetStringWidth("ab") + 2*d.cellMargin
		if got := d.GetX() - d.left; math.Abs(got-w-(100-w)*want) > 1e-9 {
			t.Errorf("%s ends at %v", align, got)
		}
	}
	d.SetTextRenderingMode(3)
	d.Text(20, 100, "Hidden words")
	if text := tool(t, output(t, d), "pdftotext"); !strings.Contains(text, "Hidden words") {
		t.Errorf("the text is %q", text)
	}
}

func TestATemplateHasTheTransparencyOfItsUse(t *testing.T) {
	for _, before := range []bool{false, true} {
		d := New("P", "pt", "A4", "")
		d.AddPage()
		if before {
			d.SetAlpha(1, "")
		}
		square := d.CreateTemplate(func(p *Tpl) {
			p.TransformBegin()
			p.TransformEnd()
			p.SetFillColor(255, 0, 0)
			p.Rect(0, 0, 100, 100, "F")
			if alpha, blend := p.GetAlpha(); alpha != 1 || blend != "Normal" {
				t.Errorf("the alpha is %v %s", alpha, blend)
			}
		})
		d.SetAlpha(0.5, "")
		d.UseTemplate(square, 0, 0, 0, 0)
		wantColor(t, render(t, output(t, d)), 50, 50, color.RGBA{R: 255, G: 127, B: 127})
	}
}

func TestATemplateLeavesTheSettings(t *testing.T) {
	d := newTest(t)
	d.AddPage()
	d.SetXY(30, 40)
	before, kerned := d.setup, d.GetStringWidth("AV")
	d.CreateTemplate(func(p *Tpl) {
		p.SetMargins(100, 100, 100)
		p.SetCellMargin(50)
		p.SetAutoPageBreak(false, 0)
		p.SetKerning(false)
		p.SetFont("Helvetica", "", 40)
		p.Cell(10, 10, "x")
	})
	after := d.setup
	if after.left != before.left || after.top != before.top || after.right != before.right || after.cellMargin != before.cellMargin ||
		after.autoBreak != before.autoBreak || after.breakMargin != before.breakMargin || after.x != 30 || after.y != 40 ||
		after.lastHeight != before.lastHeight || d.GetStringWidth("AV") != kerned {
		t.Errorf("the settings are %+v, were %+v", after, before)
	}
}

func TestAHeaderDoesNotChangeTextOrLayers(t *testing.T) {
	d := newTest(t)
	hidden := d.AddLayer("Hidden", false)
	d.SetHeaderFunc(func() {
		d.Cell(0, 5, "head")
		d.SetKerning(false)
		d.BeginLayer(hidden)
	})
	d.SetTextRenderingMode(3)
	d.AddPage()
	if d.noKerning || d.layer != nil || d.textMode != 3 {
		t.Errorf("after the header: no kerning %v, layer %v, text mode %d", d.noKerning, d.layer, d.textMode)
	}
	if strings.Contains(string(d.page.content), "3 Tr") {
		t.Error("the header is invisible")
	}
}

func TestOverlappingPartsAreHoles(t *testing.T) {
	d := New("P", "pt", "A4", "")
	d.AddPage()
	for i, style := range []string{"F", "F*", "fd*", "B"} {
		x := 100 * float64(i)
		for _, r := range [][2]float64{{10, 90}, {30, 70}} { // both in the same direction
			d.MoveTo(x+r[0], r[0])
			d.LineTo(x+r[1], r[0])
			d.LineTo(x+r[1], r[1])
			d.LineTo(x+r[0], r[1])
			d.ClosePath()
		}
		d.DrawPath(style)
	}
	img := render(t, output(t, d))
	white := color.RGBA{R: 255, G: 255, B: 255}
	for i, want := range []color.RGBA{{}, white, white, {}} {
		wantColor(t, img, 100*i+50, 50, want)
		wantColor(t, img, 100*i+20, 50, color.RGBA{})
	}
}
