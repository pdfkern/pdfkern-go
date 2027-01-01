package pdfkern

import (
	"bytes"
	"errors"
	"fmt"
	"math"
)

type importKey struct {
	source *Source
	page   int
}

// Template is a page of an existing PDF file, or a drawing of CreateTemplate. UseTemplate draws it.
type Template struct {
	source *Source
	page   sourcePage // of a drawing only the box
	k      float64

	drawn *page // of CreateTemplate
	owner *Document
}

// Tpl is the document in the function of CreateTemplate.
type Tpl struct{ *Document }

// CreateTemplate makes a drawing of the size of the page, which UseTemplate can draw many times. It is stored once. In
// the function, all that draws goes to the template. It cannot start pages or set bookmarks and page boxes, and its links
// are lost. What the function sets, such as colours and margins, ends with it. Unless it calls SetAlpha, the drawing has
// the transparency of the moment of UseTemplate.
func (d *Document) CreateTemplate(draw func(*Tpl)) *Template {
	return d.CreateTemplateCustom(PointType{}, SizeType{d.w, d.h}, draw)
}

// CreateTemplateCustom is CreateTemplate for a part of the page: the rectangle of a size with its top-left corner at a
// point. What is drawn outside of it is cut off.
func (d *Document) CreateTemplateCustom(corner PointType, size SizeType, draw func(*Tpl)) *Template {
	if d.err != nil {
		return nil
	}
	if d.closed || !(size.Wd > 0 && size.Ht > 0) || math.IsInf(size.Wd+size.Ht, 0) {
		d.SetErrorf("pdfkern: a template of %v x %v is not possible", size.Wd, size.Ht)
		return nil
	}
	saved, setup, onto, layer, nested, inside := d.state, d.setup, d.page, d.layer, d.nested, d.inTemplate
	drawn := &page{resources: map[string]any{}}
	d.page, d.layer, d.nested, d.inTemplate = drawn, nil, 0, true
	d.w, d.h, d.x, d.y = corner.X+size.Wd, corner.Y+size.Ht, d.left, d.top
	d.alpha = alphaState{} // that of UseTemplate
	d.putState()
	draw(&Tpl{d})
	d.EndLayer()
	if d.nested != 0 {
		d.SetErrorf("pdfkern: a template does not end its clipping or transformation")
	}
	d.state, d.setup, d.page, d.layer, d.nested, d.inTemplate = saved, setup, onto, layer, nested, inside
	if d.err != nil {
		return nil
	}
	box := [4]float64{corner.X * d.k, 0, (corner.X + size.Wd) * d.k, size.Ht * d.k}
	return &Template{page: sourcePage{box: box}, k: d.k, drawn: drawn, owner: d}
}

// UseTemplateScaled is UseTemplate with a point and a size.
func (d *Document) UseTemplateScaled(t *Template, corner PointType, size SizeType) {
	d.UseTemplate(t, corner.X, corner.Y, size.Wd, size.Ht)
}

// Size is the size of the page as a viewer shows it, in the unit of the document that made the template.
func (t *Template) Size() (width, height float64) { return t.size(t.k) }

// size is Size for a unit of k points.
func (t *Template) size(k float64) (width, height float64) {
	b := t.page.box
	width, height = (b[2]-b[0])/k, (b[3]-b[1])/k
	if t.page.rotate%180 != 0 {
		width, height = height, width
	}
	return width, height
}

// ImportPage takes a page of a PDF file, the first one being 1. What several pages share is stored once.
//
// Links, notes and form fields of the page are not taken.
func (d *Document) ImportPage(source *Source, page int) (*Template, error) {
	if page < 1 || page > source.PageCount() {
		return nil, fmt.Errorf("pdfkern: there is no page %d, the file has %d", page, source.PageCount())
	}
	key := importKey{source, page}
	if d.imports[key] == nil {
		d.imports[key] = &Template{source: source, page: source.pages[page-1], k: d.k}
	}
	return d.imports[key], nil
}

// ImportPageFromFile is ImportPage for a file, which is read once for the document.
func (d *Document) ImportPageFromFile(path string, page int) (*Template, error) {
	source := d.sources[path]
	if source == nil {
		var err error
		if source, err = OpenFile(path); err != nil {
			return nil, err
		}
		d.sources[path] = source
	}
	t, err := d.ImportPage(source, page)
	if err != nil {
		return nil, fmt.Errorf("%w (%s)", err, path)
	}
	return t, nil
}

// UseTemplate draws a page of ImportPage or a drawing of CreateTemplate with its top-left corner at (x, y). Without a width and a height it keeps its
// size; when only one is 0, it follows from the other.
func (d *Document) UseTemplate(t *Template, x, y, w, h float64) {
	if !d.onPage("a template") {
		return
	}
	if t == nil {
		d.SetErrorf("pdfkern: the template is nil")
		return
	}
	if t.drawn != nil && t.owner != d {
		d.SetErrorf("pdfkern: the template belongs to another document")
		return
	}
	width, height := t.size(d.k)
	switch {
	case w == 0 && h == 0:
		w, h = width, height
	case w == 0:
		w = h * width / height
	case h == 0:
		h = w * height / width
	}
	// The page expects the state in which every page starts, not the colours and lines of this document.
	d.putf("q 0 g 0 G 1 w 0 J 0 j 10 M [] 0 d ")
	d.putf("%n 0 0 %n %n %n cm /%s Do Q\n", w/width, h/height, x*d.k, (d.h-y-h)*d.k, d.resource(t))
}

func (t *Template) write(w *writer) (ref, error) {
	b := t.page.box
	matrix := array{1, 0, 0, 1, -b[0], -b[1]}
	switch t.page.rotate {
	case 90:
		matrix = array{0, -1, 1, 0, -b[1], b[2]}
	case 180:
		matrix = array{-1, 0, 0, -1, b[2], b[3]}
	case 270:
		matrix = array{0, 1, -1, 0, b[3], -b[0]}
	}
	form := dict{"Type": name("XObject"), "Subtype": name("Form"), "BBox": array{b[0], b[1], b[2], b[3]}, "Matrix": matrix}
	if t.drawn != nil {
		resources, err := w.resources(t.drawn)
		if err != nil {
			return 0, err
		}
		form["Resources"] = resources
		return w.addStream(form, t.owner.finish(t.drawn)), nil
	}
	source := w.reading(t.source)
	source.unpacked = 0
	if t.page.resources != nil {
		form["Resources"] = w.copy(t.source, t.page.resources)
	} else {
		form["Resources"] = dict{}
	}
	if group := w.copy(t.source, t.page.group); group != nil {
		form["Group"] = group
	}
	// Pages can share these, and each has its own copy.
	if err := source.scan(len(appendValue(nil, form, nil))); err != nil {
		return 0, err
	}
	contents, err := source.list(t.page.contents)
	if err != nil {
		return 0, err
	}
	streams, order := map[int]stream{}, []int{}
	read := map[int]any{} // a page may use one stream many times: read it once
	for _, v := range contents {
		n := 0
		for range 32 {
			r, ok := v.(srcRef)
			if !ok {
				break
			}
			n = r.n
			if _, ok := read[n]; !ok {
				if read[n], err = source.object(n); err != nil {
					return 0, err
				}
			}
			v = read[n]
		}
		switch v := v.(type) {
		case stream:
			streams[n] = v
			order = append(order, n)
		case srcRef:
			return 0, errors.New("references go in a circle")
		}
	}
	if len(order) == 1 { // it can stay packed
		s := streams[order[0]]
		for _, key := range []name{"Filter", "DecodeParms"} {
			if v := s.dict[key]; v != nil {
				form[key] = w.copy(t.source, v)
			}
		}
		return w.addPacked(form, s.data), nil
	}
	var all bytes.Buffer
	unpacked := map[int][]byte{}
	for _, n := range order {
		data, ok := unpacked[n]
		if !ok {
			if data, err = source.unpack(streams[n]); err != nil {
				return 0, err
			}
			unpacked[n] = data
		}
		if all.Len()+len(data) > maxUnpacked {
			return 0, fmt.Errorf("the content of a page is too large")
		}
		all.Write(data)
		all.WriteByte('\n')
	}
	return w.addStream(form, all.Bytes()), nil
}
