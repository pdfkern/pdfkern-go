package pdfkern

import (
	"math"
	"strings"
)

// putColor sets the colour of lines with the operator "RG", or that of shapes and texts with "rg".
func (d *Document) putColor(c ink, op string) {
	if c.spot != nil {
		space, tint := "cs", "scn"
		if op == "RG" {
			space, tint = "CS", "SCN"
		}
		d.putf("/%s %s %n %s ", d.resource(c.spot), space, float64(c.tint)/100, tint)
		return
	}
	d.putf("%n %n %n %s ", float64(c.rgb[0])/255, float64(c.rgb[1])/255, float64(c.rgb[2])/255, op)
}

// putState writes the colours, the lines and the transparency on a page.
func (d *Document) putState() {
	d.putColor(d.draw, "RG")
	d.putColor(d.fill, "rg")
	d.putf("%n w %d J %d j ", d.lineWidth*d.k, d.lineCap, d.join)
	d.putDash()
	if d.usesAlpha && d.alpha != (alphaState{}) {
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

func colorOf(r, g, b int) ink {
	return ink{rgb: rgb{min(max(r, 0), 255), min(max(g, 0), 255), min(max(b, 0), 255)}}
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
func (d *Document) GetDrawColor() (r, g, b int) { return d.draw.rgb[0], d.draw.rgb[1], d.draw.rgb[2] }

// GetFillColor is the colour of filled shapes.
func (d *Document) GetFillColor() (r, g, b int) { return d.fill.rgb[0], d.fill.rgb[1], d.fill.rgb[2] }

// GetTextColor is the colour of texts.
func (d *Document) GetTextColor() (r, g, b int) { return d.text.rgb[0], d.text.rgb[1], d.text.rgb[2] }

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
	sum := 0.0
	for _, v := range lengths {
		if sum += v; !(v >= 0) {
			d.SetErrorf("pdfkern: a dash of %v is not possible", v)
			return
		}
	}
	if len(lengths) > 0 && sum == 0 {
		d.SetErrorf("pdfkern: the dashes and gaps have no length")
		return
	}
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
func (d *Document) GetAlpha() (alpha float64, blend string) {
	if d.alpha == (alphaState{}) {
		return 1, "Normal"
	}
	return d.alpha.value, d.alpha.blend
}

// paint is the operator that draws a path with a style.
func (d *Document) paint(style string) string {
	switch strings.ToUpper(style) {
	case "", "D":
		return "S"
	case "F":
		return "f"
	case "F*":
		return "f*"
	case "FD", "DF":
		return "B"
	case "FD*", "DF*":
		return "B*"
	}
	switch style {
	case "S", "s", "B", "B*", "b", "b*", "n": // the operators of PDF
		return style
	}
	d.SetErrorf("pdfkern: the style %q is not known", style)
	return "n"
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
// "FD" for both, as for all shapes. With "F*" and "FD*", the parts of a path that overlap are holes.
func (d *Document) Rect(x, y, w, h float64, style string) {
	if d.onPage("a rectangle") {
		d.putRect(x, y, w, h)
		d.DrawPath(style)
	}
}

func (d *Document) putRect(x, y, w, h float64) {
	d.putf("%n %n %n %n re ", x*d.k, (d.h-y)*d.k, w*d.k, -h*d.k)
}

// RoundedRect is Rect with round corners of the radius r. corners has the corners that are round: "1" is the top left,
// "2" the top right, "3" the bottom right and "4" the bottom left one, so "1234" is all.
func (d *Document) RoundedRect(x, y, w, h, r float64, corners string, style string) {
	at := func(corner string) float64 {
		if strings.Contains(corners, corner) {
			return r
		}
		return 0
	}
	d.RoundedRectExt(x, y, w, h, at("1"), at("2"), at("3"), at("4"), style)
}

// RoundedRectExt is RoundedRect with a radius for each corner: top left, top right, bottom right and bottom left.
func (d *Document) RoundedRectExt(x, y, w, h, rTL, rTR, rBR, rBL float64, style string) {
	if d.onPage("a rectangle") {
		d.putRounded(x, y, w, h, rTL, rTR, rBR, rBL)
		d.DrawPath(style)
	}
}

func (d *Document) putRounded(x, y, w, h, rTL, rTR, rBR, rBL float64) {
	for _, r := range []*float64{&rTL, &rTR, &rBR, &rBL} {
		*r = max(0, min(*r, w/2, h/2))
	}
	const c = 1 - bend
	d.MoveTo(x+rTL, y)
	d.LineTo(x+w-rTR, y)
	if rTR > 0 {
		d.CurveBezierCubicTo(x+w-c*rTR, y, x+w, y+c*rTR, x+w, y+rTR)
	}
	d.LineTo(x+w, y+h-rBR)
	if rBR > 0 {
		d.CurveBezierCubicTo(x+w, y+h-c*rBR, x+w-c*rBR, y+h, x+w-rBR, y+h)
	}
	d.LineTo(x+rBL, y+h)
	if rBL > 0 {
		d.CurveBezierCubicTo(x+c*rBL, y+h, x, y+h-c*rBL, x, y+h-rBL)
	}
	d.LineTo(x, y+rTL)
	if rTL > 0 {
		d.CurveBezierCubicTo(x, y+c*rTL, x+c*rTL, y, x+rTL, y)
	}
	d.ClosePath()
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

// Arc draws a part of an ellipse around (x, y), from the angle start to end. rotate turns the ellipse. The angles are in
// degrees against the clock, from the right side.
func (d *Document) Arc(x, y, rx, ry, rotate, start, end float64, style string) {
	if d.onPage("an arc") {
		d.putArc(x, y, rx, ry, rotate, start, end, d.MoveTo)
		d.DrawPath(style)
	}
}

// ArcTo adds an Arc to the path, with a line to its start.
func (d *Document) ArcTo(x, y, rx, ry, rotate, start, end float64) {
	d.putArc(x, y, rx, ry, rotate, start, end, d.LineTo)
}

func (d *Document) putArc(x, y, rx, ry, rotate, start, end float64, begin func(x, y float64)) {
	sin, cos := math.Sincos(rotate * math.Pi / 180)
	at := func(u, v float64) (float64, float64) {
		return x + u*rx*cos - v*ry*sin, y - u*rx*sin - v*ry*cos
	}
	if !(math.Abs(end-start) <= 36000) {
		d.SetErrorf("pdfkern: an arc from %v to %v degrees is not possible", start, end)
		return
	}
	n := max(2, int(math.Ceil(math.Abs(end-start)/60)))
	step := (end - start) * math.Pi / 180 / float64(n)
	reach := 4.0 / 3 * math.Tan(step/4) // how far the control points are
	s0, c0 := math.Sincos(start * math.Pi / 180)
	begin(at(c0, s0))
	for i := 1; i <= n; i++ {
		s1, c1 := math.Sincos(start*math.Pi/180 + float64(i)*step)
		x1, y1 := at(c0-reach*s0, s0+reach*c0)
		x2, y2 := at(c1+reach*s1, s1-reach*c1)
		x3, y3 := at(c1, s1)
		d.CurveBezierCubicTo(x1, y1, x2, y2, x3, y3)
		s0, c0 = s1, c1
	}
}

// Curve draws a curve from (x0, y0) to (x1, y1) with one control point.
func (d *Document) Curve(x0, y0, cx, cy, x1, y1 float64, style string) {
	if d.onPage("a curve") {
		d.MoveTo(x0, y0)
		d.CurveTo(cx, cy, x1, y1)
		d.DrawPath(style)
	}
}

// CurveTo adds a Curve to the path.
func (d *Document) CurveTo(cx, cy, x, y float64) {
	d.path("%n %n %n %n v ", cx*d.k, (d.h-cy)*d.k, x*d.k, (d.h-y)*d.k)
}

// CurveBezierCubic draws a curve from (x0, y0) to (x1, y1) with two control points.
func (d *Document) CurveBezierCubic(x0, y0, cx0, cy0, cx1, cy1, x1, y1 float64, style string) {
	if d.onPage("a curve") {
		d.MoveTo(x0, y0)
		d.CurveBezierCubicTo(cx0, cy0, cx1, cy1, x1, y1)
		d.DrawPath(style)
	}
}

// Beziergon draws a shape of curves: a start, and for each curve two control points and an end.
func (d *Document) Beziergon(points []PointType, style string) {
	if len(points) < 4 || !d.onPage("a shape") {
		return
	}
	d.MoveTo(points[0].X, points[0].Y)
	for p := points[1:]; len(p) >= 3; p = p[3:] {
		d.CurveBezierCubicTo(p[0].X, p[0].Y, p[1].X, p[1].Y, p[2].X, p[2].Y)
	}
	d.DrawPath(style)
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
func (d *Document) DrawPath(style string) { d.path("%s\n", d.paint(style)) }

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

// ClipRoundedRect is ClipRect with round corners of the radius r.
func (d *Document) ClipRoundedRect(x, y, w, h, r float64, outline bool) {
	d.ClipRoundedRectExt(x, y, w, h, r, r, r, r, outline)
}

// ClipRoundedRectExt is ClipRoundedRect with a radius for each corner, as in RoundedRectExt.
func (d *Document) ClipRoundedRectExt(x, y, w, h, rTL, rTR, rBR, rBL float64, outline bool) {
	d.clip(outline, func() { d.putRounded(x, y, w, h, rTL, rTR, rBR, rBL) })
}

// ClipText is ClipRect with the letters of a text, which has its baseline at (x, y).
func (d *Document) ClipText(x, y float64, txt string, outline bool) {
	if !d.onPage("a clipping") || !d.hasFont() {
		return
	}
	d.begin()
	mode := d.textMode
	if d.textMode = 7; outline {
		d.textMode = 5
	}
	d.show(x, y, txt, 0)
	d.textMode = mode
}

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
	x, y = x*d.k, (d.h-y)*d.k // the point that stays in its place
	d.Transform(TransformMatrix{a, b, c, e, x - a*x - c*y + dx*d.k, y - b*x - e*y - dy*d.k})
}

// TransformMatrix is a transformation as PDF has it: in points, from the bottom-left corner of the page.
type TransformMatrix struct{ A, B, C, D, E, F float64 }

// Transform changes what is drawn next.
func (d *Document) Transform(tm TransformMatrix) {
	if !d.onPage("a transformation") {
		return
	}
	if d.nested == 0 {
		d.SetErrorf("pdfkern: call TransformBegin before a transformation")
		return
	}
	d.putf("%n %n %n %n %n %n cm\n", tm.A, tm.B, tm.C, tm.D, tm.E, tm.F)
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

// TransformScaleX is TransformScale for the width only.
func (d *Document) TransformScaleX(width, x, y float64) { d.TransformScale(width, 100, x, y) }

// TransformScaleY is TransformScale for the height only.
func (d *Document) TransformScaleY(height, x, y float64) { d.TransformScale(100, height, x, y) }

// TransformScaleXY is TransformScale with the same scale for the width and the height.
func (d *Document) TransformScaleXY(scale, x, y float64) { d.TransformScale(scale, scale, x, y) }

// TransformTranslateX moves what is drawn next to the right.
func (d *Document) TransformTranslateX(dx float64) { d.TransformTranslate(dx, 0) }

// TransformTranslateY moves what is drawn next down.
func (d *Document) TransformTranslateY(dy float64) { d.TransformTranslate(0, dy) }

// TransformSkew leans what is drawn next, by angles between -90 and 90 degrees. The point (x, y) stays.
func (d *Document) TransformSkew(angleX, angleY, x, y float64) {
	if !(angleX > -90 && angleX < 90 && angleY > -90 && angleY < 90) {
		d.SetErrorf("pdfkern: a skew of %v and %v is not between -90 and 90 degrees", angleX, angleY)
		return
	}
	d.transform(1, math.Tan(angleY*math.Pi/180), math.Tan(angleX*math.Pi/180), 1, x, y, 0, 0)
}

// TransformSkewX leans what is drawn next to the right.
func (d *Document) TransformSkewX(angle, x, y float64) { d.TransformSkew(angle, 0, x, y) }

// TransformSkewY lifts the right side of what is drawn next.
func (d *Document) TransformSkewY(angle, x, y float64) { d.TransformSkew(0, angle, x, y) }

// TransformMirrorHorizontal turns left and right around, at the vertical line through x.
func (d *Document) TransformMirrorHorizontal(x float64) { d.TransformScale(-100, 100, x, d.y) }

// TransformMirrorVertical turns top and bottom around, at the horizontal line through y.
func (d *Document) TransformMirrorVertical(y float64) { d.TransformScale(100, -100, d.x, y) }

// TransformMirrorPoint mirrors what is drawn next at the point (x, y).
func (d *Document) TransformMirrorPoint(x, y float64) { d.TransformScale(-100, -100, x, y) }

// TransformMirrorLine mirrors what is drawn next at the line through (x, y) with an angle in degrees.
func (d *Document) TransformMirrorLine(angle, x, y float64) {
	d.TransformScale(-100, 100, x, y)
	d.TransformRotate(-2*(angle-90), x, y)
}
