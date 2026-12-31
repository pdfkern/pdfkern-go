package pdfkern

import (
	"bytes"
	"fmt"
)

type importKey struct {
	source *Source
	page   int
}

// Template is a page of an existing PDF file. UseTemplate draws it.
type Template struct {
	source *Source
	page   sourcePage
	k      float64
}

// Size is the size of the page as a viewer shows it.
func (t *Template) Size() (width, height float64) {
	b := t.page.box
	width, height = (b[2]-b[0])/t.k, (b[3]-b[1])/t.k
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
		d.imports[key] = &Template{source, source.pages[page-1], d.k}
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

// UseTemplate draws a page of ImportPage with its top-left corner at (x, y). Without a width and a height it keeps its
// size; when only one is 0, it follows from the other.
func (d *Document) UseTemplate(t *Template, x, y, w, h float64) {
	if !d.onPage("a template") {
		return
	}
	if t == nil {
		d.SetErrorf("pdfkern: the template is nil")
		return
	}
	width, height := t.Size()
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
	if t.page.resources != nil {
		form["Resources"] = w.copy(t.source, t.page.resources)
	} else {
		form["Resources"] = dict{}
	}
	if group := w.copy(t.source, t.page.group); group != nil {
		form["Group"] = group
	}
	contents, err := t.source.list(t.page.contents)
	if err != nil {
		return 0, err
	}
	var streams []stream
	for _, v := range contents {
		if v, err = t.source.resolve(v); err != nil {
			return 0, err
		}
		if s, ok := v.(stream); ok {
			streams = append(streams, s)
		}
	}
	if len(streams) == 1 { // it can stay packed
		for _, key := range []name{"Filter", "DecodeParms"} {
			if v := streams[0].dict[key]; v != nil {
				form[key] = w.copy(t.source, v)
			}
		}
		return w.addPacked(form, streams[0].data), nil
	}
	var all bytes.Buffer
	for _, s := range streams {
		data, err := t.source.unpack(s)
		if err != nil {
			return 0, err
		}
		if all.Len()+len(data) > maxUnpacked {
			return 0, fmt.Errorf("the content of a page is too large")
		}
		all.Write(data)
		all.WriteByte('\n')
	}
	return w.addStream(form, all.Bytes()), nil
}
