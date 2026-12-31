package pdfkern

// spotColor is an ink of its own for the print, with a mix of the four usual inks for a screen.
type spotColor struct {
	name string
	cmyk [4]byte // percent
}

// AddSpotColor names an ink. The parts of cyan, magenta, yellow and black, from 0 to 100, are what a screen shows.
func (d *Document) AddSpotColor(name string, c, m, y, k byte) {
	if d.spots[name] != nil {
		d.SetErrorf("pdfkern: the spot colour %q was added before", name)
		return
	}
	if d.spots == nil {
		d.spots = map[string]*spotColor{}
	}
	d.spots[name] = &spotColor{name, [4]byte{min(c, 100), min(m, 100), min(y, 100), min(k, 100)}}
}

func (d *Document) spotInk(name string, tint byte) (ink, bool) {
	s := d.spots[name]
	if s == nil {
		d.SetErrorf("pdfkern: the spot colour %q was not added", name)
	}
	return ink{spot: s, tint: int(min(tint, 100))}, s != nil
}

// SetDrawSpotColor sets the colour of lines to an ink of AddSpotColor. The tint is from 0 (nothing) to 100.
func (d *Document) SetDrawSpotColor(name string, tint byte) {
	if c, ok := d.spotInk(name, tint); ok {
		if d.draw = c; d.drawing() {
			d.putColor(c, "RG")
		}
	}
}

// SetFillSpotColor is SetDrawSpotColor for filled shapes and cells.
func (d *Document) SetFillSpotColor(name string, tint byte) {
	if c, ok := d.spotInk(name, tint); ok {
		if d.fill = c; d.drawing() {
			d.putColor(c, "rg")
		}
	}
}

// SetTextSpotColor is SetDrawSpotColor for texts.
func (d *Document) SetTextSpotColor(name string, tint byte) {
	if c, ok := d.spotInk(name, tint); ok {
		d.text = c
	}
}

func (c ink) parts() (name string, cyan, magenta, yellow, black byte) {
	if c.spot == nil {
		return "", 0, 0, 0, 0
	}
	v := c.spot.cmyk
	return c.spot.name, v[0], v[1], v[2], v[3]
}

// GetDrawSpotColor is the ink of lines. The name is empty when their colour is an RGB one.
func (d *Document) GetDrawSpotColor() (name string, c, m, y, k byte) { return d.draw.parts() }

// GetFillSpotColor is the ink of filled shapes, as in GetDrawSpotColor.
func (d *Document) GetFillSpotColor() (name string, c, m, y, k byte) { return d.fill.parts() }

// GetTextSpotColor is the ink of texts, as in GetDrawSpotColor.
func (d *Document) GetTextSpotColor() (name string, c, m, y, k byte) { return d.text.parts() }

func (s *spotColor) write(w *writer) ref {
	full := array{}
	for _, v := range s.cmyk {
		full = append(full, float64(v)/100)
	}
	return w.add(array{name("Separation"), name(s.name), name("DeviceCMYK"), blend(array{0, 0, 0, 0}, full)})
}

// blend is the function that goes from one colour to another.
func blend(from, to array) dict {
	return dict{"FunctionType": 2, "Domain": array{0, 1}, "C0": from, "C1": to, "N": 1}
}

// gradient is a blending of two colours. The places are those of LinearGradient.
type gradient struct {
	from, to       rgb
	x1, y1, x2, y2 float64
	r              float64 // of a radial one
	radial         bool
}

// LinearGradient fills a rectangle with a blending of two colours, from (r1, g1, b1) to (r2, g2, b2).
//
// The blending goes from the point (x1, y1) to (x2, y2). In these points, (0, 0) is the bottom-left corner of the
// rectangle and (1, 1) the top-right one.
func (d *Document) LinearGradient(x, y, w, h float64, r1, g1, b1, r2, g2, b2 int, x1, y1, x2, y2 float64) {
	d.gradient(x, y, w, h, gradient{colorOf(r1, g1, b1).rgb, colorOf(r2, g2, b2).rgb, x1, y1, x2, y2, 0, false})
}

// RadialGradient is LinearGradient with a blending from the point (x1, y1) to the circle around (x2, y2) with the
// radius r. A radius of 1 is the size of the rectangle.
func (d *Document) RadialGradient(x, y, w, h float64, r1, g1, b1, r2, g2, b2 int, x1, y1, x2, y2, r float64) {
	d.gradient(x, y, w, h, gradient{colorOf(r1, g1, b1).rgb, colorOf(r2, g2, b2).rgb, x1, y1, x2, y2, r, true})
}

func (d *Document) gradient(x, y, w, h float64, g gradient) {
	if !d.onPage("a gradient") {
		return
	}
	for _, v := range []float64{g.x1, g.y1, g.x2, g.y2, g.r} {
		if v-v != 0 { // not a number, or without an end
			d.SetErrorf("pdfkern: a gradient with %v is not possible", v)
			return
		}
	}
	if g.r < 0 {
		d.SetErrorf("pdfkern: a gradient with the radius %v is not possible", g.r)
		return
	}
	d.putf("q ")
	d.putRect(x, y, w, h)
	d.putf("W n %n 0 0 %n %n %n cm /%s sh Q\n", w*d.k, h*d.k, x*d.k, (d.h-y-h)*d.k, d.resource(g))
}

func (g gradient) write(w *writer) ref {
	color := func(c rgb) array { return array{float64(c[0]) / 255, float64(c[1]) / 255, float64(c[2]) / 255} }
	o := dict{"ShadingType": 2, "ColorSpace": name("DeviceRGB"), "Coords": array{g.x1, g.y1, g.x2, g.y2},
		"Extend": array{true, true}, "Function": blend(color(g.from), color(g.to))}
	if g.radial {
		o["ShadingType"], o["Coords"] = 3, array{g.x1, g.y1, 0, g.x2, g.y2, g.r}
	}
	return w.add(o)
}

// layer is a part of the drawing that a reader can hide.
type layer struct {
	name    string
	visible bool
}

// AddLayer makes a layer and returns its number for BeginLayer. A reader of the document can show or hide it; visible is
// how it starts.
func (d *Document) AddLayer(name string, visible bool) int {
	d.layers = append(d.layers, &layer{name, visible})
	return len(d.layers) - 1
}

// BeginLayer puts what is drawn next on a layer of AddLayer. It ends the layer before it.
func (d *Document) BeginLayer(id int) {
	if d.EndLayer(); !d.onPage("a layer") {
		return
	}
	if id < 0 || id >= len(d.layers) {
		d.SetErrorf("pdfkern: the layer %d does not exist", id)
		return
	}
	d.layer = d.layers[id]
	d.putf("/OC /%s BDC\n", d.resource(d.layer))
}

// EndLayer ends the layer of BeginLayer. The end of a page does it too.
func (d *Document) EndLayer() {
	if d.layer != nil && d.err == nil {
		d.putf("EMC\n")
		d.layer = nil
	}
}

// OpenLayerPane lets a viewer show the list of the layers when it opens the document.
func (d *Document) OpenLayerPane() { d.layerPane = true }

func (l *layer) write(w *writer) ref {
	return w.add(dict{"Type": name("OCG"), "Name": textString(l.name)})
}

// writeLayers is what the catalog says about the layers.
func (d *Document) writeLayers(w *writer) (dict, error) {
	all, on, off := array{}, array{}, array{}
	for _, l := range d.layers {
		r, err := w.resource(l)
		if err != nil {
			return nil, err
		}
		if all = append(all, r); l.visible {
			on = append(on, r)
		} else {
			off = append(off, r)
		}
	}
	return dict{"OCGs": all, "D": dict{"Order": all, "ON": on, "OFF": off}}, nil
}
