// Package pdfkern makes PDF documents: text in any TrueType font, images, drawings, and the pages of existing PDF files.
//
// The names and the behaviour of the methods follow gofpdf, so that code can move with few changes. A Document keeps
// its first error: later calls do nothing, and Output returns it.
//
// The position (0, 0) is the top-left corner of a page. All lengths are in the unit of the document, except font sizes,
// which are in points. A Document must not be used by two goroutines at the same time.
package pdfkern

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// SizeType is a width and a height.
type SizeType struct{ Wd, Ht float64 }

// PointType is a position on a page.
type PointType struct{ X, Y float64 }

// pageSizes are the known page sizes in points, upright.
var pageSizes = map[string]SizeType{
	"a0": {2383.94, 3370.39}, "a1": {1683.78, 2383.94}, "a2": {1190.55, 1683.78}, "a3": {841.89, 1190.55},
	"a4": {595.28, 841.89}, "a5": {419.53, 595.28}, "a6": {297.64, 419.53},
	"letter": {612, 792}, "legal": {612, 1008}, "tabloid": {792, 1224},
}

type rgb [3]int

// state is what a header or a footer gets back as it was.
type state struct {
	font          *font
	family, style string
	fontSize      float64 // points
	lineWidth     float64
	draw, fill    rgb
	text          rgb
	lineCap, join int
	dash          []float64
	dashPhase     float64
	alpha         alphaState
}

type alphaState struct {
	value float64
	blend string
}

type page struct {
	w, h      float64 // points
	content   []byte
	resources map[string]any
	links     []pageLink
}

// Document is a PDF document that is being made. New makes one.
type Document struct {
	state
	err     error
	k       float64 // points in a unit
	fontDir string

	pages      []*page
	page       *page // nil before the first page
	closed     bool
	defaultW   float64 // the size of the pages of AddPage
	defaultH   float64
	w, h, x, y float64
	left, top  float64
	right      float64
	cellMargin float64
	lastHeight float64
	nested     int // the clippings and transformations that are not ended

	autoBreak   bool
	breakMargin float64
	acceptBreak func() bool
	header      func()
	footer      func()
	inHeader    bool // in the header or the footer: no automatic page break

	usesAlpha bool // SetAlpha was called

	fonts    map[string]*font
	allFonts []*font // also those that another font replaced
	fallback []string
	// fallbackOf is the fallback of single families, by the key of the family without a style.
	fallbackOf map[string][]string
	tfpdf      bool
	alias      string
	images     map[string]*ImageInfo
	pictures   map[[32]byte]*picture
	imports    map[importKey]*Template
	sources    map[string]*Source
	ids        map[any]int // the numbers of the resources

	links      []linkTarget
	bookmarks  []bookmark
	info       dict
	created    time.Time
	plain      bool // no compression
	protection *Protection
}

// New starts a document.
//
// The orientation is "P" (portrait) or "L" (landscape), the unit "pt", "mm", "cm" or "in", and the size "A0" to "A6",
// "Letter", "Legal" or "Tabloid". When empty they are "P", "mm" and "A4". fontDir is the folder of AddUTF8Font.
func New(orientation, unit, size, fontDir string) *Document {
	d := &Document{
		fontDir: fontDir, fonts: map[string]*font{}, images: map[string]*ImageInfo{}, pictures: map[[32]byte]*picture{},
		imports: map[importKey]*Template{}, sources: map[string]*Source{}, ids: map[any]int{}, created: time.Now(),
		info: dict{"Producer": str("github.com/pdfkern/pdfkern-go")},
	}
	switch strings.ToLower(unit) {
	case "pt", "point":
		d.k = 1
	case "", "mm":
		d.k = 72 / 25.4
	case "cm":
		d.k = 72 / 2.54
	case "in", "inch":
		d.k = 72
	default:
		d.k = 1
		d.SetErrorf("pdfkern: the unit %q is not known", unit)
	}
	if size == "" {
		size = "a4"
	}
	s, ok := pageSizes[strings.ToLower(size)]
	if !ok {
		s = pageSizes["a4"]
		d.SetErrorf("pdfkern: the page size %q is not known", size)
	}
	d.defaultW, d.defaultH = d.orient(orientation, SizeType{s.Wd / d.k, s.Ht / d.k})
	d.w, d.h = d.defaultW, d.defaultH
	margin := 28.35 / d.k // 1 cm
	d.left, d.top, d.right, d.cellMargin = margin, margin, margin, margin/10
	d.lineWidth, d.fontSize = 0.567/d.k, 12
	d.alpha = alphaState{1, "Normal"}
	d.SetAutoPageBreak(true, 2*margin)
	return d
}

// orient turns an upright size.
func (d *Document) orient(orientation string, size SizeType) (w, h float64) {
	switch strings.ToUpper(orientation) {
	case "", "P", "PORTRAIT":
	case "L", "LANDSCAPE":
		return size.Ht, size.Wd
	default:
		d.SetErrorf("pdfkern: the orientation %q is not known", orientation)
	}
	return size.Wd, size.Ht
}

// Error is the first error of the document, or nil.
func (d *Document) Error() error { return d.err }

// Ok reports that the document has no error.
func (d *Document) Ok() bool { return d.err == nil }

// Err reports that the document has an error.
func (d *Document) Err() bool { return d.err != nil }

// SetError gives the document an error, unless it has one.
func (d *Document) SetError(err error) {
	if d.err == nil {
		d.err = err
	}
}

// SetErrorf is SetError with a formatted text.
func (d *Document) SetErrorf(format string, args ...any) { d.SetError(fmt.Errorf(format, args...)) }

// onPage reports that something can be drawn.
func (d *Document) onPage(what string) bool {
	if d.err == nil && (d.page == nil || d.closed) {
		d.SetErrorf("pdfkern: there is no page for %s, call AddPage first", what)
	}
	return d.err == nil
}

// AddPage starts a page of the size of New.
func (d *Document) AddPage() { d.AddPageSize(d.defaultW, d.defaultH) }

// AddPageFormat starts a page of another size. The size is the upright one: "L" turns it. See AddPageSize.
func (d *Document) AddPageFormat(orientation string, size SizeType) {
	w, h := d.orient(orientation, size)
	d.AddPageSize(w, h)
}

// AddPageSize starts a page that is w wide and h high.
func (d *Document) AddPageSize(w, h float64) {
	if d.err != nil {
		return
	}
	if d.closed {
		d.SetError(errors.New("pdfkern: the document is finished"))
		return
	}
	if !(w > 0 && h > 0) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		d.SetErrorf("pdfkern: a page of %v x %v is not possible", w, h)
		return
	}
	d.endPage()
	if d.err != nil {
		return
	}
	d.page = &page{w: w * d.k, h: h * d.k, resources: map[string]any{}}
	d.pages = append(d.pages, d.page)
	d.w, d.h, d.x, d.y = w, h, d.left, d.top
	d.putState()
	d.runHook(d.header)
}

// endPage draws the footer of the current page.
func (d *Document) endPage() {
	if d.page == nil {
		return
	}
	if d.nested > 0 {
		d.SetError(errors.New("pdfkern: a clipping or a transformation is not ended on its page"))
		return
	}
	d.runHook(d.footer)
}

// runHook calls a header or a footer and sets the font and the colours back.
func (d *Document) runHook(hook func()) {
	if hook == nil || d.inHeader {
		return
	}
	saved, nested := d.state, d.nested
	d.inHeader = true
	hook()
	d.inHeader = false
	if d.nested != nested {
		d.SetError(errors.New("pdfkern: a header or a footer does not end its clipping or transformation"))
	}
	d.state = saved
	if d.err == nil {
		d.putState()
	}
}

// SetHeaderFunc sets what is drawn at the start of every page.
func (d *Document) SetHeaderFunc(draw func()) { d.header = draw }

// SetFooterFunc sets what is drawn at the end of every page.
func (d *Document) SetFooterFunc(draw func()) { d.footer = draw }

// SetAutoPageBreak turns the automatic page break on or off. margin is the distance from the bottom of the page.
func (d *Document) SetAutoPageBreak(auto bool, margin float64) {
	d.autoBreak, d.breakMargin = auto, margin
}

// GetAutoPageBreak is what SetAutoPageBreak set.
func (d *Document) GetAutoPageBreak() (auto bool, margin float64) { return d.autoBreak, d.breakMargin }

// PageBreakTrigger is the y below which a cell breaks the page.
func (d *Document) PageBreakTrigger() float64 { return d.h - d.breakMargin }

// SetAcceptPageBreakFunc sets the function that decides about an automatic page break. With false the page goes on. It
// may move the position, for example to the next column.
func (d *Document) SetAcceptPageBreakFunc(accept func() bool) { d.acceptBreak = accept }

// breakPage starts a page when something of the height h does not fit any more. The x stays.
func (d *Document) breakPage(h float64) {
	if d.inHeader || d.y+h <= d.PageBreakTrigger() {
		return
	}
	accept := d.autoBreak
	if d.acceptBreak != nil {
		accept = d.acceptBreak()
	}
	if accept {
		x := d.x
		d.AddPageSize(d.w, d.h)
		d.x = x
	}
}

// PageNo is the number of the current page, or 0 before the first one.
func (d *Document) PageNo() int { return len(d.pages) }

// PageCount is the number of pages so far.
func (d *Document) PageCount() int { return len(d.pages) }

// GetPageSize is the size of the current page.
func (d *Document) GetPageSize() (width, height float64) { return d.w, d.h }

// GetMargins is the left, top, right and bottom margin.
func (d *Document) GetMargins() (left, top, right, bottom float64) {
	return d.left, d.top, d.right, d.breakMargin
}

// SetMargins sets the margins. A negative right one is the same as left.
func (d *Document) SetMargins(left, top, right float64) {
	if right < 0 {
		right = left
	}
	d.SetLeftMargin(left)
	d.top, d.right = top, right
}

// SetLeftMargin sets the left margin. The position moves to it when it is outside.
func (d *Document) SetLeftMargin(margin float64) {
	d.left = margin
	if d.page != nil && d.x < margin {
		d.x = margin
	}
}

// SetTopMargin sets the top margin of the next pages.
func (d *Document) SetTopMargin(margin float64) { d.top = margin }

// SetRightMargin sets the right margin.
func (d *Document) SetRightMargin(margin float64) { d.right = margin }

// GetCellMargin is the space between the side of a cell and its text.
func (d *Document) GetCellMargin() float64 { return d.cellMargin }

// SetCellMargin sets the space between the side of a cell and its text.
func (d *Document) SetCellMargin(margin float64) { d.cellMargin = margin }

// GetX is the x of the position.
func (d *Document) GetX() float64 { return d.x }

// GetY is the y of the position.
func (d *Document) GetY() float64 { return d.y }

// GetXY is the position.
func (d *Document) GetXY() (x, y float64) { return d.x, d.y }

// SetX moves the position. A negative x counts from the right side.
func (d *Document) SetX(x float64) {
	if x < 0 {
		x += d.w
	}
	d.x = x
}

// SetY moves the position to y and to the left margin. A negative y counts from the bottom.
func (d *Document) SetY(y float64) {
	if y < 0 {
		y += d.h
	}
	d.x, d.y = d.left, y
}

// SetXY moves the position.
func (d *Document) SetXY(x, y float64) {
	d.SetY(y)
	d.SetX(x)
}

// PointConvert is a length in points in the unit of the document.
func (d *Document) PointConvert(points float64) float64 { return points / d.k }

// UnitToPointConvert is a length of the document in points.
func (d *Document) UnitToPointConvert(units float64) float64 { return units * d.k }

// SetTitle sets the title. Texts are always UTF-8: isUTF8 is here for code that was written for gofpdf.
func (d *Document) SetTitle(title string, isUTF8 bool) { d.setInfo("Title", title) }

// SetSubject sets the subject.
func (d *Document) SetSubject(subject string, isUTF8 bool) { d.setInfo("Subject", subject) }

// SetAuthor sets the author.
func (d *Document) SetAuthor(author string, isUTF8 bool) { d.setInfo("Author", author) }

// SetKeywords sets the keywords.
func (d *Document) SetKeywords(keywords string, isUTF8 bool) { d.setInfo("Keywords", keywords) }

// SetCreator sets the name of the program that makes the document.
func (d *Document) SetCreator(creator string, isUTF8 bool) { d.setInfo("Creator", creator) }

// SetProducer sets the name of the library that makes the document.
func (d *Document) SetProducer(producer string, isUTF8 bool) { d.setInfo("Producer", producer) }

func (d *Document) setInfo(key name, value string) {
	delete(d.info, key)
	if value != "" {
		d.info[key] = textString(value)
	}
}

// SetCreationDate sets the date of the document. Without it, it is the time of New. Two documents with the same date and
// the same content are equal byte for byte, unless they are protected.
func (d *Document) SetCreationDate(date time.Time) { d.created = date }

// SetCompression turns the compression of the pages and fonts on, as it is from the start, or off.
func (d *Document) SetCompression(compress bool) { d.plain = !compress }

// SetProtection encrypts the document.
func (d *Document) SetProtection(p Protection) {
	if p.Cipher != AES256 && p.Cipher != RC4 {
		d.SetErrorf("pdfkern: the cipher %d is not known", p.Cipher)
		return
	}
	d.protection = &p
}

// SetTFPDFCompat makes the text of the document run as in the PHP library tFPDF: a character that no font has is drawn
// as a box, but counts as nothing when a text is aligned or broken, and a line breaks only at a space, also in Chinese
// and Japanese (but not in Thai). Hebrew and Arabic still run from right to left: do not reverse them as for tFPDF. A program that moves from PHP then keeps its layout.
func (d *Document) SetTFPDFCompat(on bool) { d.tfpdf = on }

// resource is the name of a font, an image, ... on the current page.
func (d *Document) resource(v any) string {
	if d.ids[v] == 0 {
		d.ids[v] = len(d.ids) + 1
	}
	prefix := map[bool]string{true: "F", false: "X"}[isFont(v)]
	if _, ok := v.(alphaState); ok {
		prefix = "G"
	}
	id := fmt.Sprintf("%s%d", prefix, d.ids[v])
	d.page.resources[id] = v
	return id
}

func isFont(v any) bool { _, ok := v.(*font); return ok }

// putf adds to the page. %n is a number, %s a text and %d an integer.
func (d *Document) putf(format string, args ...any) {
	b := d.page.content
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			b = append(b, format[i])
			continue
		}
		i++
		switch v := args[0].(type) {
		case float64:
			b = appendNumber(b, v)
		case string:
			b = append(b, v...)
		case int:
			b = appendValue(b, v, nil)
		}
		args = args[1:]
	}
	d.page.content = b
}
