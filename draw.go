package pdfkern

import (
	"math"
	"strings"
)

func (d *Document) putColor(c rgb, op string) {
	d.putf("%n %n %n %s ", float64(c[0])/255, float64(c[1])/255, float64(c[2])/255, op)
}

// putState writes the colours, the lines and the transparency on a page.
func (d *Document) putState() {
	d.putColor(d.draw, "RG")
	d.putColor(d.fill, "rg")
	d.putf("%n w %d J %d j ", d.lineWidth*d.k, d.lineCap, d.join)
	d.putDash()
	if d.usesAlpha {
		d.putf("/%s gs\n", d.resource(d.alpha))
	}
}

func (d *Document) putDash() {
	d.putf("[")
	for _, v := range d.dash {
		d.putf("%n ", v*d.k)
	}
	d.putf("] %n d\n", d.dashPhase*d.k)
}

// drawing reports that a page is open, so that a change of the state must be written on it.
func (d *Document) drawing() bool { return d.err == nil && d.page != nil && !d.closed }

func colorOf(r, g, b int) rgb {
	return rgb{min(max(r, 0), 255), min(max(g, 0), 255), min(max(b, 0), 255)}
}

// SetDrawColor sets the colour of lines, with values from 0 to 255.
func (d *Document) SetDrawColor(r, g, b int) {
	d.draw = colorOf(r, g, b)
	if d.drawing() {
		d.putColor(d.draw, "RG")
	}
}

// SetFillColor sets the colour of filled shapes and cells, with values from 0 to 255.
func (d *Document) SetFillColor(r, g, b int) {
	d.fill = colorOf(r, g, b)
	if d.drawing() {
		d.putColor(d.fill, "rg")
	}
}

// SetTextColor sets the colour of texts, with values from 0 to 255.
func (d *Document) SetTextColor(r, g, b int) { d.text = colorOf(r, g, b) }

// GetDrawColor is the colour of lines.
func (d *Document) GetDrawColor() (r, g, b int) { return d.draw[0], d.draw[1], d.draw[2] }

// GetFillColor is the colour of filled shapes.
func (d *Document) GetFillColor() (r, g, b int) { return d.fill[0], d.fill[1], d.fill[2] }

// GetTextColor is the colour of texts.
func (d *Document) GetTextColor() (r, g, b int) { return d.text[0], d.text[1], d.text[2] }

// SetLineWidth sets the width of lines.
func (d *Document) SetLineWidth(width float64) {
	d.lineWidth = width
	if d.drawing() {
		d.putf("%n w ", width*d.k)
	}
}

// GetLineWidth is the width of lines.
func (d *Document) GetLineWidth() float64 { return d.lineWidth }

// SetLineCapStyle sets the end of lines: "butt", "round" or "square".
func (d *Document) SetLineCapStyle(style string) {
	d.lineCap = map[string]int{"round": 1, "square": 2}[style]
	if d.drawing() {
		d.putf("%d J ", d.lineCap)
	}
}

// SetLineJoinStyle sets the corners of lines: "miter", "round" or "bevel".
func (d *Document) SetLineJoinStyle(style string) {
	d.join = map[string]int{"round": 1, "bevel": 2}[style]
	if d.drawing() {
		d.putf("%d j ", d.join)
	}
}

// SetDashPattern sets the lengths of the dashes and gaps of lines, and where in the pattern a line starts. Without
// lengths, lines are solid.
func (d *Document) SetDashPattern(lengths []float64, phase float64) {
	d.dash, d.dashPhase = append([]float64(nil), lengths...), phase
	if d.drawing() {
		d.putDash()
	}
}

// SetAlpha sets the transparency from 0 (nothing is seen) to 1, for all that is drawn from now on. The blend mode is
// "Normal" when empty, or a mode of PDF such as "Multiply" or "Screen".
func (d *Document) SetAlpha(alpha float64, blend string) {
	switch blend {
	case "":
		blend = "Normal"
	case "Normal", "Multiply", "Screen", "Overlay", "Darken", "Lighten", "ColorDodge", "ColorBurn", "HardLight",
		"SoftLight", "Difference", "Exclusion", "Hue", "Saturation", "Color", "Luminosity":
	default:
		d.SetErrorf("pdfkern: the blend mode %q is not known", blend)
		return
	}
	if !(alpha >= 0 && alpha <= 1) {
		d.SetErrorf("pdfkern: the alpha %v is not between 0 and 1", alpha)
		return
	}
	d.alpha, d.usesAlpha = alphaState{alpha, blend}, true
	if d.drawing() {
		d.putf("/%s gs\n", d.resource(d.alpha))
	}
}

// GetAlpha is what SetAlpha set.
func (d *Document) GetAlpha() (alpha float64, blend string) { return d.alpha.value, d.alpha.blend }

// paint is the operator that draws a path with a style: "D" or "" for the line, "F" to fill it, "FD" for both.
func paint(style string) string {
	fill, line := strings.Contains(strings.ToUpper(style), "F"), strings.Contains(strings.ToUpper(style), "D")
	switch {
	case fill && line:
		return "B"
	case fill:
		return "f"
	}
	return "S"
}

// Line draws a line.
func (d *Document) Line(x1, y1, x2, y2 float64) {
	if d.onPage("a line") {
		d.MoveTo(x1, y1)
		d.LineTo(x2, y2)
		d.DrawPath("D")
	}
}

// Rect draws a rectangle with its top-left corner at (x, y). The style is "D" or "" for the line, "F" to fill it and
// "FD" for both, as for all shapes.
func (d *Document) Rect(x, y, w, h float64, style string) {
	if d.onPage("a rectangle") {
		d.putRect(x, y, w, h)
		d.DrawPath(style)
	}
}

func (d *Document) putRect(x, y, w, h float64) {
	d.putf("%n %n %n %n re ", x*d.k, (d.h-y)*d.k, w*d.k, -h*d.k)
}

// RoundedRect is Rect with round corners of the radius r.
func (d *Document) RoundedRect(x, y, w, h, r float64, style string) {
	if !d.onPage("a rectangle") {
		return
	}
	r = max(0, min(r, w/2, h/2))
	c := r * (1 - bend)
	d.MoveTo(x+r, y)
	d.LineTo(x+w-r, y)
	d.CurveBezierCubicTo(x+w-c, y, x+w, y+c, x+w, y+r)
	d.LineTo(x+w, y+h-r)
	d.CurveBezierCubicTo(x+w, y+h-c, x+w-c, y+h, x+w-r, y+h)
	d.LineTo(x+r, y+h)
	d.CurveBezierCubicTo(x+c, y+h, x, y+h-c, x, y+h-r)
	d.LineTo(x, y+r)
	d.CurveBezierCubicTo(x, y+c, x+c, y, x+r, y)
	d.ClosePath()
	d.DrawPath(style)
}

// bend is how far the control points of a quarter of a circle are, for a radius of 1.
const bend = 0.5522847498

// Circle draws a circle around (x, y).
func (d *Document) Circle(x, y, r float64, style string) { d.Ellipse(x, y, r, r, 0, style) }

// Ellipse draws an ellipse around (x, y), turned by an angle in degrees against the clock.
func (d *Document) Ellipse(x, y, rx, ry, angle float64, style string) {
	if d.onPage("an ellipse") {
		d.putEllipse(x, y, rx, ry, angle)
		d.DrawPath(style)
	}
}

func (d *Document) putEllipse(x, y, rx, ry, angle float64) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	at := func(u, v float64) (float64, float64) {
		return x + u*rx*cos + v*ry*sin, y - u*rx*sin + v*ry*cos
	}
	d.MoveTo(at(1, 0))
	for _, q := range [][6]float64{
		{1, bend, bend, 1, 0, 1}, {-bend, 1, -1, bend, -1, 0}, {-1, -bend, -bend, -1, 0, -1}, {bend, -1, 1, -bend, 1, 0},
	} {
		x1, y1 := at(q[0], q[1])
		x2, y2 := at(q[2], q[3])
		x3, y3 := at(q[4], q[5])
		d.CurveBezierCubicTo(x1, y1, x2, y2, x3, y3)
	}
	d.ClosePath()
}

// Polygon draws the closed shape between the points.
func (d *Document) Polygon(points []PointType, style string) {
	if len(points) > 2 && d.onPage("a polygon") {
		d.putPolygon(points)
		d.DrawPath(style)
	}
}

func (d *Document) putPolygon(points []PointType) {
	d.MoveTo(points[0].X, points[0].Y)
	for _, p := range points[1:] {
		d.LineTo(p.X, p.Y)
	}
	d.ClosePath()
}

// MoveTo starts a path. DrawPath draws it.
func (d *Document) MoveTo(x, y float64) { d.path("%n %n m ", x*d.k, (d.h-y)*d.k) }

// LineTo adds a line to the path.
func (d *Document) LineTo(x, y float64) { d.path("%n %n l ", x*d.k, (d.h-y)*d.k) }

// CurveBezierCubicTo adds a curve to the path, with two control points and an end.
func (d *Document) CurveBezierCubicTo(cx1, cy1, cx2, cy2, x, y float64) {
	d.path("%n %n %n %n %n %n c ", cx1*d.k, (d.h-cy1)*d.k, cx2*d.k, (d.h-cy2)*d.k, x*d.k, (d.h-y)*d.k)
}

// ClosePath adds a line to the start of the path.
func (d *Document) ClosePath() { d.path("h ") }

// DrawPath draws the path with a style of Rect.
func (d *Document) DrawPath(style string) { d.path("%s\n", paint(style)) }

func (d *Document) path(format string, args ...any) {
	if d.onPage("a path") {
		d.putf(format, args...)
	}
}

// begin saves the graphics state, and end takes it back.
func (d *Document) begin() {
	d.nested++
	d.putf("q ")
}

func (d *Document) end(what string) {
	if !d.onPage(what) {
		return
	}
	if d.nested == 0 {
		d.SetErrorf("pdfkern: the end of %s has no start", what)
		return
	}
	d.nested--
	d.putf("Q\n")
	d.putState() // the colours that were set in between stay
}

// ClipRect lets only a rectangle show what is drawn until ClipEnd. With outline, its line is drawn.
func (d *Document) ClipRect(x, y, w, h float64, outline bool) {
	d.clip(outline, func() { d.putRect(x, y, w, h) })
}

// ClipEllipse is ClipRect with an ellipse around (x, y).
func (d *Document) ClipEllipse(x, y, rx, ry float64, outline bool) {
	d.clip(outline, func() { d.putEllipse(x, y, rx, ry, 0) })
}

// ClipCircle is ClipRect with a circle around (x, y).
func (d *Document) ClipCircle(x, y, r float64, outline bool) { d.ClipEllipse(x, y, r, r, outline) }

// ClipPolygon is ClipRect with the shape between the points.
func (d *Document) ClipPolygon(points []PointType, outline bool) {
	if len(points) < 3 {
		d.SetErrorf("pdfkern: a polygon needs three points")
		return
	}
	d.clip(outline, func() { d.putPolygon(points) })
}

func (d *Document) clip(outline bool, shape func()) {
	if !d.onPage("a clipping") {
		return
	}
	d.begin()
	shape()
	if outline {
		d.putf("W S\n")
	} else {
		d.putf("W n\n")
	}
}

// ClipEnd ends the last clipping.
func (d *Document) ClipEnd() { d.end("a clipping") }

// TransformBegin starts a part in which the drawing can be turned, moved and scaled. TransformEnd ends it.
func (d *Document) TransformBegin() {
	if d.onPage("a transformation") {
		d.begin()
	}
}

// TransformEnd ends the last TransformBegin.
func (d *Document) TransformEnd() { d.end("a transformation") }

func (d *Document) transform(a, b, c, e, x, y, dx, dy float64) {
	if !d.onPage("a transformation") {
		return
	}
	if d.nested == 0 {
		d.SetErrorf("pdfkern: call TransformBegin before a transformation")
		return
	}
	x, y = x*d.k, (d.h-y)*d.k // the point that stays in its place
	d.putf("%n %n %n %n %n %n cm\n", a, b, c, e, x-a*x-c*y+dx*d.k, y-b*x-e*y-dy*d.k)
}

// TransformRotate turns what is drawn next around (x, y), by an angle in degrees against the clock.
func (d *Document) TransformRotate(angle, x, y float64) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	d.transform(cos, sin, -sin, cos, x, y, 0, 0)
}

// TransformScale scales what is drawn next, in percent, away from (x, y).
func (d *Document) TransformScale(width, height, x, y float64) {
	d.transform(width/100, 0, 0, height/100, x, y, 0, 0)
}

// TransformTranslate moves what is drawn next.
func (d *Document) TransformTranslate(dx, dy float64) { d.transform(1, 0, 0, 1, 0, 0, dx, dy) }
