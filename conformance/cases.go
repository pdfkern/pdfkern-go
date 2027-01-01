package main

import (
	"fmt"
	"math/rand"
	"strings"
)

type (
	m = map[string]any
	l = []any
)

func do(steps ...any) m              { return m{"do": steps} }
func v(name string) m                { return m{"var": name} }
func set(name string, call ...any) m { return m{"set": name, "call": call} }
func get(call ...any) m              { return m{"check": true, "call": call} }
func on(name string, call ...any) m  { return m{"on": name, "call": call} }
func fields(name string, f m) m      { return m{"on": name, "fields": f} }

var (
	dejavu = l{l{"AddUTF8Font", "dejavu", "", "DejaVuSans.ttf"}, l{"SetFont", "dejavu", "", 12}}
	// scripts has a font for each script, and a fallback for all.
	scripts = l{
		l{"AddUTF8Font", "dejavu", "", "DejaVuSans.ttf"}, l{"AddUTF8Font", "hebrew", "", "NotoSansHebrew-Light.ttf"},
		l{"AddUTF8Font", "arabic", "", "NotoSansArabic-Light.ttf"}, l{"AddUTF8Font", "thai", "", "NotoSansThai-Light.ttf"},
		l{"SetFallbackFonts", "hebrew", "arabic", "thai"}, l{"SetFont", "dejavu", "", 12},
	}
)

func cases() (list []testCase) {
	add := func(name string, steps ...any) {
		list = append(list, testCase{Name: name, New: l{"P", "mm", "A4"}, Steps: steps})
	}
	// with is a case that starts with the steps of a list.
	with := func(name string, start l, steps ...any) { add(name, append(append(l{}, start...), steps...)...) }
	page := l{"AddPage"}

	add("empty")
	add("metadata", l{"SetTitle", "Üben (1) 𝔸", true}, l{"SetAuthor", "A\\B", true}, l{"SetSubject", "s\r\n", false}, l{"SetKeywords", "k", true},
		l{"SetCreator", "c", true}, l{"SetProducer", "p", true}, l{"SetCreationDate", 1700000000}, l{"SetModificationDate", 1800000000}, page)
	for i, args := range []l{{"L", "pt", "A3"}, {"", "", ""}, {"landscape", "cm", "letter"}, {"P", "in", "Legal"}, {"portrait", "mm", "TABLOID"}} {
		list = append(list, testCase{Name: fmt.Sprint("new", i), New: args, Steps: l{page, get("GetPageSize"), get("GetMargins"), get("GetConversionRatio"),
			l{"AddPageSize", 30, 20}, l{"AddPageFormat", "L", l{3, 7}}, get("PageSize", 1), get("PageSize", 3), get("PageCount"), get("GetPageSizeStr", "A5"), get("PointConvert", 10), get("UnitToPointConvert", 10),
			l{"Line", 1, 1, 2, 2}}})
	}
	list = append(list, testCase{Name: "bad-new", New: l{"X", "y", "z"}, Steps: l{page}})

	// Text.
	with("text", dejavu, page, l{"Text", 10, 20, `Grüße (Привет) \ 𝔸𝔹 fin`}, l{"Text", 10, 30, "AVAVAV To Te fi ffl"}, l{"Text", 10, 40, ""},
		get("GetStringWidth", "AVA To"), l{"SetKerning", false}, get("GetStringWidth", "AVA To"), l{"Text", 10, 50, "AVAVAV"}, l{"SetKerning", true},
		l{"SetWordSpacing", 2}, l{"Text", 10, 60, "a b c"}, get("GetStringWidth", "a b c"), l{"SetWordSpacing", 0},
		l{"SetTextRenderingMode", 2}, l{"Text", 10, 70, "outline"}, l{"SetTextRenderingMode", 0}, l{"SetUnderlineThickness", 3},
		l{"SetFontStyle", "US"}, l{"Text", 10, 80, "under and strike"}, get("GetFontStyle"), get("GetFontFamily"), get("GetFontSize"),
		l{"SetFontUnitSize", 10}, get("GetFontSize"), l{"SetFontSize", 7.5}, l{"Text", 10, 90, "small \u00a0 é e\u0301 ž"}, l{"Text", 10, 100, "tab\there\nline"})
	with("standard-fonts", nil, page, l{"SetFont", "Helvetica", "B", 12}, l{"Cell", 0, 10, "Café – 5 € “quoted” ž \uFFFD 中"}, l{"Ln", 10}, l{"SetFont", "times", "bi", 9},
		l{"Cell", 0, 10, "Tïmes ﬁ"}, l{"Ln", -1}, l{"SetFont", "Courier", "I", 0}, l{"Cell", 0, 10, "Courier Привет"}, l{"Ln", -1},
		l{"SetFont", "Arial", "U", 12}, l{"Cell", 0, 10, "Arial"}, get("GetFontFamily"), l{"Ln", -1}, l{"SetFont", "Symbol", "", 12}, l{"Cell", 0, 10, "abc αβγ"}, l{"Ln", -1},
		l{"SetFont", "ZapfDingbats", "", 12}, l{"Cell", 0, 10, "abc ✓"}, get("GetStringWidth", "abc"))
	var cells l
	for i, align := range []string{"", "L", "C", "R", "J", "LT", "CM", "RB", "CA", "JB"} {
		cells = append(cells, l{"CellFormat", 60 + i, 9.5, fmt.Sprintf("align %s of Text", align), []string{"1", "", "LT", "RB", "0"}[i%5], i % 3, align, i%2 == 0, 0, ""})
	}
	with("cells", dejavu, append(l{page, l{"SetFillColor", 200, 220, 240}, l{"SetDrawColor", 9, 8, 7}, l{"SetTextColor", 1, 2, 3}, l{"SetLineWidth", 0.5}, get("GetXY")},
		append(cells, get("GetXY"), l{"Cellf", 0, 5, "%d of %s", 3, "x"}, get("GetX"), get("GetFillColor"), get("GetDrawColor"), get("GetTextColor"), get("GetLineWidth"),
			l{"SetFillColor", 50, 50, 50}, l{"CellFormat", 0, 5, "gray", "", 1, "", true, 0, ""}, l{"SetXY", -50, -60}, get("GetXY"), l{"SetX", 20}, l{"SetY", 100}, get("GetXY"))...)...)
	const lorem = "Lorem ipsum dolor sit amet, consetetur sadipscing elitr, sed diam nonumy eirmod tempor invidunt ut labore. AVATAR To, We. "
	for _, align := range []string{"", "L", "C", "R", "J"} {
		with("multicell-"+align, dejavu, page, l{"MultiCell", 70, 5, lorem + "\n\n" + lorem + "\n", "1", align, false}, get("GetXY"), l{"SetX", 90},
			l{"MultiCell", 0, 6, strings.Repeat(lorem, 30), "LR", align, true}, get("GetXY"), get("PageNo"), l{"MultiCell", 3, 6, "narrow words", "", align, false})
	}
	with("split", dejavu, page, get("SplitText", "one two three", 20), get("SplitText", "one two\n\nthree\n\n", 100), get("SplitText", "abcdefghijkl", 10), get("SplitText", "a", 0.1),
		get("SplitText", "", 50), get("SplitText", "ab 中中中，中 カタカナ、です 한국어 글자", 20), get("SplitText", "a-b-c soft\u00adhyphen and\u200bzero no\u00a0break here", 22), get("SplitText", "\r\nx\r\ny\rz", 20),
		l{"SetTFPDFCompat", true}, get("SplitText", "ab 中中中，中 カタカナ、です", 20), get("GetStringWidth", "a中b"), l{"MultiCell", 40, 5, "ab 中中中 AVAV " + lorem, "1", "J", false}, l{"Write", 5, lorem + "中"})
	with("write", dejavu, page, l{"SetX", 150}, l{"Write", 5, "averylongword that goes on " + lorem}, get("GetXY"), l{"WriteLinkString", 5, "a site with spaces " + lorem, "https://example.com/a(b)?x=ü"},
		set("k", "AddLink"), l{"WriteLinkID", 5, "inside", v("k")}, l{"SetLink", v("k"), 50, -1}, l{"Writef", 5, "%s-%d", "f", 7}, l{"SubWrite", 8, "2", 6, -4, 0, ""}, l{"SubWrite", 8, "3", 6, 4, 0, "https://x.y"}, get("GetXY"),
		l{"WriteAligned", 100, 5, "first line\nab", "C"}, get("GetX"), l{"WriteAligned", 0, 5, lorem, "R"}, get("GetX"), l{"WriteAligned", 50, 5, lorem, "L"}, l{"Write", 5, "\nnew\n\n"}, get("GetXY"))
	with("fallback", dejavu, page, l{"SetFont", "Helvetica", "", 12}, l{"SetFallbackFonts", "dejavu"}, l{"Cell", 0, 10, "Hi Привет you ♥"}, l{"SetFamilyFallbackFonts", "Arial", "Courier"}, l{"Ln", -1},
		l{"Cell", 0, 10, "Hi Привет you"}, l{"SetFamilyFallbackFonts", "Arial"}, l{"SetFont", "Times", "BU", 12}, l{"Ln", -1}, l{"Cell", 0, 10, "Hi Привет you"}, get("GetStringWidth", "aПb"))
	with("alias", dejavu, l{"AliasNbPages", ""}, page, l{"Cell", 0, 10, "Page 1 of {nb}."}, get("GetStringWidth", "{nb}"), l{"SetFont", "Times", "", 12}, page, l{"CellFormat", 0, 10, "of {nb}", "", 1, "R", false, 0, ""},
		l{"SetFallbackFonts", "dejavu"}, l{"MultiCell", 40, 5, "П {nb} and {nb}{nb}", "", "C", false}, page)

	// Scripts.
	for name, texts := range map[string][]string{
		"hebrew": {"אבג דה", "Team אבג 12 x", "אבג (דה) 3.5 Team", "אב, 50% team one", "\u200Fteam אב", "אבג 10:30-", "a\u200Eb\u2066c\u2069d", "שָׁלוֹם עֲלֵיכֶם", "בְּרֵאשִׁית בָּרָא אֱלֹהִים", "שׁ שׂ שּׁ וֹ וּ יּ לֹ דָ רָ ךְ", "מְזוּזָה [אב] <x>", "א\u0591ב\u05BDג\u05BF"},
		"arabic": {"محمد", "دار", "سلام", "گی", "ب", "\u0628\u200Dx", "\u0628\u0640", "\u0628\u200C\u0628", "اَلسَّلَامُ عَلَيْكُمْ", "لا إله إلا الله", "محمد 123 (abc) ١٢٣", "مُحَمَّدٌ", "پچژ ٹڈ"},
		"thai":   {"สวัสดี", "น้ำ ที่ นี้ กำ", "ปั้น ฟ้า ญุ ฐู", "ผู้ใหญ่บ้าน ภาษาไทย", "ก็ เป็น Thai ไทย"},
		"mixed":  {"Lea (A) שלום محمد สวัสดี", "مح אב 12 ab", "1. אב 2. مح", "אב\u0301 a\u0301 \u0301x", "x\u05C1 \u064E"},
	} {
		steps := l{page}
		for _, font := range []string{"dejavu", name} {
			if name == "mixed" && font == name {
				font = "thai"
			}
			steps = append(steps, l{"SetFont", font, "", 14})
			for _, t := range texts {
				steps = append(steps, l{"CellFormat", 90, 8, t, "1", 0, "", false, 0, ""}, l{"MultiCell", 30, 8, t + " " + t, "1", "", false}, get("GetStringWidth", t), get("SplitText", t+" "+t, 25))
			}
		}
		with("script-"+name, scripts, steps...)
	}
	// Marks that the font has no anchor for: the standard fonts and DejaVu Sans as the only font.
	with("marks", dejavu, page, l{"Text", 10, 20, "שָׁלוֹם בְּרֵאשִׁית וּ יּ לֹ דָ רָ ךְ"}, l{"Text", 10, 30, "مُحَمَّدٌ"}, l{"Text", 10, 40, "e\u0301 q\u0323\u0301"}, l{"SetFont", "Times", "", 12}, l{"SetFallbackFonts", "dejavu"}, l{"Text", 10, 50, "aשָׁb"})
	alphabets := []string{"abc AVTo. ", "абв Где ", "אבגשוילדר ", "\u05B0\u05B4\u05B7\u05B8\u05B9\u05BC\u05C1\u05C2", "محمدسلاب ", "\u064E\u064F\u0651", "ไทยกำนี้ปุ ", "0123456789,.:%-", "()[]«»<>", "中文，。カ ", "\u200D\u200C\u200E\u200F\u00a0\u00ad\u200b\n", "𝔸😀ﬁé"}
	for seed := range int64(40 * rounds) {
		r := rand.New(rand.NewSource(seed + firstSeed))
		steps := l{page}
		if r.Intn(4) == 0 {
			steps = append(steps, l{"SetTFPDFCompat", true})
		}
		for range 12 {
			var b strings.Builder
			for range 1 + r.Intn(12) {
				a := []rune(alphabets[r.Intn(len(alphabets))])
				for range 1 + r.Intn(6) {
					b.WriteRune(a[r.Intn(len(a))])
				}
			}
			t, w := b.String(), float64(5+r.Intn(600))/10+float64(r.Intn(3))*30
			align := []string{"", "L", "C", "R", "J"}[r.Intn(5)]
			steps = append(steps, l{"SetFont", []string{"dejavu", "hebrew", "arabic", "thai", "Times"}[r.Intn(5)], []string{"", "", "U"}[r.Intn(3)], 6 + r.Intn(14)}, get("GetStringWidth", t), get("SplitText", t, w))
			switch r.Intn(4) {
			case 0:
				steps = append(steps, l{"Write", 6, t})
			case 1:
				steps = append(steps, l{"CellFormat", w, 7, t, "1", r.Intn(3), align, false, 0, ""})
			default:
				steps = append(steps, l{"MultiCell", w, 6, t, "1", align, false})
			}
			steps = append(steps, get("GetXY"))
		}
		with(fmt.Sprintf("random-text%02d", seed), scripts, steps...)
	}

	// Pages.
	with("header-footer", dejavu, l{"AliasNbPages", ""}, l{"SetHeaderFuncMode", do(l{"SetFont", "dejavu", "", 30}, l{"SetTextColor", 255, 0, 0}, l{"SetAlpha", 0.5, ""}, l{"Cell", 0, 20, "head"}, l{"Ln", 20}), false},
		l{"SetFooterFunc", do(l{"SetXY", 10, -10}, l{"Cell", 0, 5, "foot of {nb}"})}, page, get("GetXY"), l{"SetFillColor", 1, 2, 3}, l{"SetLineWidth", 2}, l{"MultiCell", 0, 9, strings.Repeat(lorem, 30), "1", "", true}, get("PageNo"), get("GetFontSize"))
	with("header-home", dejavu, l{"SetHeaderFunc", do(l{"Cell", 0, 20, "head"}, l{"Ln", 20}, l{"SetKerning", false})}, l{"SetFooterFuncLpi", do(l{"Text", 10, 290, "foot"})}, page, get("GetXY"), l{"SetHeaderFuncMode", do(l{"Cell", 0, 20, "home"}), true}, page, get("GetXY"), l{"Text", 50, 50, "AV"})
	with("margins", dejavu, l{"SetMargins", 30, 40, 20}, l{"SetAutoPageBreak", true, 100}, page, get("GetXY"), get("GetMargins"), get("GetAutoPageBreak"), get("PageBreakTrigger"), l{"SetLeftMargin", 50}, l{"SetTopMargin", 5}, l{"SetRightMargin", 60}, l{"SetCellMargin", 4}, get("GetCellMargin"),
		l{"MultiCell", 0, 10, strings.Repeat(lorem, 5), "1", "L", false}, get("GetXY"), l{"SetHomeXY"}, get("GetXY"), l{"SetAutoPageBreak", false, 0}, l{"SetY", 290}, l{"Cell", 0, 30, "over"}, get("PageNo"))
	with("accept-page-break", dejavu, page, l{"SetAcceptPageBreakFunc", m{"do": l{l{"SetXY", 110, 20}}, "returns": false}}, l{"SetY", 270}, l{"CellFormat", 50, 10, "a", "1", 2, "", false, 0, ""}, l{"CellFormat", 50, 10, "b", "1", 2, "", false, 0, ""}, get("GetXY"), get("PageNo"))
	with("set-page", dejavu, l{"SetFooterFunc", do(l{"Text", 10, 90, "foot"})}, page, l{"AddPageSize", 100, 100}, l{"Text", 10, 20, "two"}, l{"SetPage", 1}, get("GetPageSize"), l{"Text", 50, 20, "one again"}, l{"SetY", 280}, l{"Cell", 0, 60, "no break"}, page, get("PageNo"), l{"SetPage", 1})
	with("page-boxes", dejavu, page, l{"SetPageBox", "trim", 10, 20, 100, 200}, l{"SetPageBoxRec", "CropBox", m{"SizeType": l{50, 60}, "PointType": l{5, 6}}}, page, l{"SetPageBox", "bleed", 1, 2, 3, 4}, l{"SetPageBox", "art", 1, 2, 3, 4})
	with("links", dejavu, page, set("a", "AddLink"), set("b", "AddLink"), l{"CellFormat", 50, 10, "next", "", 1, "", false, v("a"), ""}, l{"CellFormat", 50, 10, "web", "", 1, "C", false, 0, "https://a.b"}, l{"Link", 1, 2, 3, 4, v("b")}, l{"LinkString", 5, 6, 7, 8, "mailto:x"},
		l{"Bookmark", "One", 0, -1}, l{"Bookmark", "Zwölf", 1, -1}, l{"Bookmark", "Deep", 2, 5}, page, l{"SetLink", v("a"), 50, -1}, l{"SetLink", v("b"), -1, 1}, l{"Bookmark", "Two", 0, 0}, l{"Bookmark", "Three", 1, 0})
	with("bad-link", dejavu, page, set("a", "AddLink"), l{"Link", 0, 0, 1, 1, v("a")})
	with("viewer", dejavu, page, l{"SetAttachments", l{m{"Content": "one", "Filename": "Grüße.txt"}, m{"Content": "two", "Filename": "b", "Description": "d"}}}, l{"AddAttachmentAnnotation", m{"Content": "three", "Filename": "note.txt", "Description": "A note"}, 10, 10, 20, 20},
		l{"SetDisplayMode", "fullwidth", "two"}, l{"SetJavascript", "app.alert('ü')"}, l{"SetXmpMetadata", "<x:xmpmeta xmlns:x='adobe:ns:meta/'/>"})
	for _, zoom := range []string{"fullpage", "real", "default"} {
		add("zoom-"+zoom, l{"SetDisplayMode", zoom, map[string]string{"fullpage": "single", "real": "TwoPageRight", "default": "continuous"}[zoom]}, page)
	}
	with("uncompressed", dejavu, l{"SetCompression", false}, page, l{"Cell", 0, 10, "plain"}, l{"Image", m{"path": "rgba.png"}, 10, 30, 0, 0, false, "", 0, ""})
	with("rc4", dejavu, l{"SetCompression", false}, page, l{"Cell", 0, 10, "secret"}, l{"SetTitle", "täst", true}, l{"SetProtection", m{"UserPassword": "täst", "OwnerPassword": "o", "Permissions": 20, "Cipher": 1}})

	// Drawing.
	var shapes l
	for i, style := range []string{"", "D", "F", "FD", "DF", "f*", "FD*", "B"} {
		x := float64(10 + 20*i)
		shapes = append(shapes, l{"Rect", x, 10, 15, 10, style}, l{"Circle", x + 7, 30, 6, style}, l{"Ellipse", x + 7, 45, 7, 4, 30, style}, l{"Arc", x + 7, 60, 7, 4, 10, 20, 250 + 30*i, style},
			l{"RoundedRect", x, 70, 15, 10, 3, []string{"1234", "1", "24", ""}[i%4], style}, l{"RoundedRectExt", x, 85, 15, 10, 1, 2, 3, 4, style}, l{"Polygon", l{l{x, 100}, l{x + 15, 102}, l{x + 7, 110}}, style},
			l{"Beziergon", l{l{x, 115}, l{x + 5, 110}, l{x + 10, 120}, l{x + 15, 115}, l{x + 10, 130}, l{x + 5, 125}, l{x, 115}}, style}, l{"Curve", x, 130, x + 5, 140, x + 15, 130, style}, l{"CurveBezierCubic", x, 145, x + 5, 150, x + 10, 140, x + 15, 145, style},
			l{"MoveTo", x, 160}, l{"LineTo", x + 10, 160}, l{"CurveTo", x + 15, 165, x + 10, 170}, l{"CurveBezierCubicTo", x + 5, 175, x + 2, 170, x, 168}, l{"ArcTo", x + 5, 170, 5, 3, 0, 0, 90}, l{"ClosePath"}, l{"DrawPath", style})
	}
	add("shapes", append(l{page, l{"SetFillColor", 10, 200, 30}, l{"SetDrawColor", 255, 0, 0}}, shapes...)...)
	add("lines", page, l{"SetLineWidth", 3}, l{"SetLineCapStyle", "round"}, l{"SetLineJoinStyle", "bevel"}, l{"SetDashPattern", l{3, 1.5}, 0.7}, l{"Line", 10, 10, 100, 20.123456}, l{"SetLineCapStyle", "square"}, l{"SetLineJoinStyle", "round"}, page, l{"Line", 1, 2, 3, 4},
		l{"SetDashPattern", l{}, 0}, l{"SetLineCapStyle", "butt"}, l{"SetLineJoinStyle", "miter"}, l{"Line", 1, 2, 3, 4})
	with("clipping", dejavu, page, l{"ClipRect", 1, 2, 30, 40, true}, l{"Rect", 0, 0, 90, 90, "F"}, l{"ClipEnd"}, l{"ClipCircle", 50, 50, 9, false}, l{"ClipEllipse", 50, 50, 9, 5, true}, l{"ClipEnd"}, l{"ClipEnd"}, l{"ClipRoundedRect", 1, 2, 30, 40, 5, false}, l{"ClipEnd"}, l{"ClipRoundedRectExt", 1, 2, 30, 40, 5, 4, 3, 2, true}, l{"ClipEnd"},
		l{"ClipPolygon", l{l{1, 1}, l{9, 1}, l{5, 7}}, true}, l{"ClipEnd"}, l{"ClipText", 10, 100, "Clip AV", true}, l{"LinearGradient", 0, 80, 100, 30, 255, 0, 0, 0, 0, 255, 0, 0, 1, 1}, l{"ClipEnd"}, l{"Text", 1, 9, "after"})
	var turned l
	for _, t := range []l{{"TransformRotate", 33, 50, 50}, {"TransformScale", 50, 150, 10, 10}, {"TransformScaleX", 50, 1, 2}, {"TransformScaleY", 50, 1, 2}, {"TransformScaleXY", 70, 1, 2}, {"TransformSkew", 10, 20, 5, 5}, {"TransformSkewX", 45, 5, 5}, {"TransformSkewY", -45, 5, 5},
		{"TransformMirrorHorizontal", 50}, {"TransformMirrorVertical", 60}, {"TransformMirrorPoint", 20, 30}, {"TransformMirrorLine", 30, 20, 30}, {"TransformTranslate", 5, 6}, {"TransformTranslateX", 7}, {"TransformTranslateY", 8}, {"Transform", l{1, 0.5, 0.25, 1, 10, 20}}} {
		turned = append(turned, l{"TransformBegin"}, t, l{"Rect", 20, 20, 10, 5, "F"}, l{"SetFillColor", 9, 9, len(turned)}, l{"TransformEnd"})
	}
	add("transformations", append(append(l{page}, turned...), get("GetFillColor"))...)
	add("colours", page, l{"SetAlpha", 0.3, "Multiply"}, get("GetAlpha"), l{"Rect", 1, 1, 9, 9, "F"}, l{"SetAlpha", 1, ""}, l{"LinearGradient", 10, 10, 50, 50, 255, 0, 0, 0, 0, 255, 0, 0, 1, 0}, l{"LinearGradient", 10, 70, 50, 50, 255, 0, 0, 0, 0, 255, 0, 0, 1, 0},
		l{"RadialGradient", 70, 10, 50, 50, 255, 255, 255, 0, 128, 0, 0.5, 0.5, 0.25, 0.5, 0.5}, l{"AddSpotColor", "Deep black", 10, 20, 30, 100}, l{"SetFillSpotColor", "Deep black", 50}, l{"SetDrawSpotColor", "Deep black", 100}, get("GetFillSpotColor"), get("GetDrawSpotColor"), get("GetTextSpotColor"), l{"Rect", 9, 99, 9, 9, "FD"},
		l{"SetFont", "Times", "", 9}, l{"SetTextSpotColor", "Deep black", 30}, l{"Text", 9, 150, "ink"}, page, l{"Rect", 9, 99, 9, 9, "FD"}, l{"SetFillColor", 300, -5, 128}, get("GetFillColor"), l{"Rect", 9, 99, 9, 9, "F"})
	with("layers", dejavu, set("a", "AddLayer", "Shown ü", true), set("b", "AddLayer", "Hidden", false), l{"OpenLayerPane"}, page, l{"BeginLayer", v("a")}, l{"Text", 9, 9, "a"}, l{"BeginLayer", v("b")}, l{"Text", 9, 19, "b"}, l{"EndLayer"}, l{"Text", 9, 29, "c"}, l{"BeginLayer", v("a")}, page, l{"Text", 9, 9, "d"})
	with("templates", dejavu, l{"AliasNbPages", ""}, l{"SetFillColor", 0, 0, 255}, set("in", "CreateTemplateCustom", l{0, 0}, l{20, 20}, do(l{"SetFillColor", 255, 0, 0}, l{"Rect", 0, 0, 20, 10, "F"}, l{"SetAlpha", 0.5, ""}, l{"Circle", 9, 9, 3, "D"})),
		set("t", "CreateTemplate", do(l{"UseTemplate", v("in"), 10, 10, 0, 0}, l{"Text", 10, 50, "Stamp of {nb}"}, l{"SetMargins", 100, 100, 100})), page, m{"on": "in", "check": true, "call": l{"Size"}}, l{"UseTemplate", v("t"), 0, 0, 0, 0}, l{"UseTemplate", v("in"), 9, 9, 30, 0}, l{"UseTemplateScaled", v("in"), l{100, 10}, l{40, 50}}, l{"Rect", 100, 100, 10, 10, "F"}, get("GetMargins"), page, l{"SetAlpha", 0.25, ""}, l{"UseTemplate", v("t"), 0, 0, 0, 50})

	// Images.
	for _, name := range []string{"rgb.png", "rgba.png", "rgba16.png", "gray.png", "gray16.png", "rgb16.png", "palette-holes.png", "palette.png", "gray-alpha.png", "opaque-filters.png", "hole-filters.png", "gray1.png", "gray2-trns.png", "rgb-trns.png", "interlaced.png", "rgb.jpg", "gray.jpg", "holes.gif", "solid.gif",
		"cut.png", "short.png", "wide.png", "bad-filter.png", "cut.jpg", "good.pdf", "nothing.png"} {
		c := testCase{Name: "image-" + strings.ReplaceAll(name, ".", "-"), New: l{"P", "mm", "A4"}, Steps: l{page, set("i", "RegisterImage", m{"path": name}, "")}}
		if _, bad := map[string]int{"cut.png": 1, "short.png": 1, "wide.png": 1, "bad-filter.png": 1, "cut.jpg": 1, "good.pdf": 1, "nothing.png": 1}[name]; !bad {
			c.Steps = append(c.Steps, m{"on": "i", "check": true, "call": l{"Extent"}}, l{"Image", m{"path": name}, 10, 10, 0, 0, false, "", 0, ""})
		}
		list = append(list, c)
	}
	add("images", page, l{"RegisterImageReader", "x", "png", m{"file": "rgba.png"}}, l{"Image", "x", 10, 10, 30, 0, false, "", 0, "https://a.b"}, l{"Image", m{"path": "rgba.png"}, -1, 10, 0, 30, true, "", 0, ""}, get("GetY"), l{"ImageOptions", "x", -5, 10, 20, 30, false, m{"AllowNegativePosition": true}, 0, ""}, l{"Image", "x", 10, 0, 0, 270, true, "", 0, ""}, get("GetY"), get("PageNo"))

	add("image-dpi", page, l{"Image", m{"path": "rgba.png"}, 10, 10, -144, 0, false, "", 0, ""}, l{"Image", m{"path": "rgba.png"}, 10, 50, 0, -50, false, "", 0, ""}, l{"Image", m{"path": "rgba.png"}, 10, 90, -96, -30, true, "", 0, ""}, get("GetY"), l{"Image", m{"path": "rgba.png"}, 10, 120, -96, 7, false, "", 0, ""})

	// Existing files.
	for _, name := range []string{"good", "object-stream", "two-contents", "repeated", "ascii85", "small-numbers", "strings-and-more", "turned0", "turned90", "turned180", "turned270", "turned-90", "turned450", "edited"} {
		add("import-"+name, set("s", "Open", m{"file": name + ".pdf"}), m{"on": "s", "check": true, "call": l{"PageCount"}}, set("p", "ImportPage", v("s"), 1), m{"on": "p", "check": true, "call": l{"Size"}}, page, l{"UseTemplate", v("p"), 10, 20, 0, 0}, l{"SetFillColor", 1, 2, 3}, l{"SetLineWidth", 4}, l{"UseTemplate", v("p"), 10, 120, 30, 0}, page, l{"UseTemplate", v("p"), 0, 0, 50, 90})
	}
	with("import-own", dejavu, set("s", "Open", m{"file": "own.pdf"}), set("a", "ImportPage", v("s"), 1), set("b", "ImportPage", v("s"), 2), set("c", "ImportPageFromFile", m{"path": "own.pdf"}, 1), page, l{"Text", 5, 5, "own"}, l{"UseTemplate", v("b"), 0, 0, 0, 0}, l{"UseTemplate", v("a"), 0, 0, 70, 0}, l{"UseTemplate", v("c"), 90, 0, 70, 0})
	add("import-missing-page", set("s", "Open", m{"file": "own.pdf"}), set("a", "ImportPage", v("s"), 3))
	for _, name := range []string{"empty", "no-pdf", "cut", "circle", "no-pages", "self", "deep", "huge-table", "place", "length", "encrypted"} {
		add("import-bad-"+name, set("s", "Open", m{"file": "bad-" + name + ".pdf"}))
	}

	// Mistakes.
	for name, steps := range map[string]l{
		"text-without-page": {l{"Text", 1, 1, "a"}}, "text-without-font": {page, l{"Text", 1, 1, "a"}}, "rect-without-page": {l{"Rect", 1, 1, 1, 1, ""}}, "unknown-font": {l{"SetFont", "nothing", "", 10}},
		"missing-font-file": {l{"AddUTF8Font", "a", "", "nothing.ttf"}}, "no-font": {l{"AddUTF8FontFromBytes", "a", "", "OTTO"}}, "open-clipping": {page, l{"ClipRect", 0, 0, 1, 1, false}}, "end-without-start": {page, l{"ClipEnd"}}, "alpha": {l{"SetAlpha", 2, ""}}, "blend": {l{"SetAlpha", 1, "x"}},
		"page-size": {l{"AddPageSize", 0, 5}}, "bookmark-level": {page, l{"Bookmark", "a", 1, 0}}, "cipher": {l{"SetProtection", m{"Cipher": 9}}}, "open-transformation": {page, l{"TransformBegin"}, page}, "template-page": {page, set("t", "CreateTemplate", do(page))}, "template-open": {page, set("t", "CreateTemplate", do(l{"TransformBegin"}))},
		"layer": {page, l{"BeginLayer", 0}}, "ink": {l{"SetFillSpotColor", "x", 1}}, "skew": {page, l{"TransformBegin"}, l{"TransformSkewX", 90, 0, 0}}, "page-number": {page, l{"SetPage", 2}}, "page-box": {page, l{"SetPageBox", "x", 0, 0, 1, 1}}, "radius": {page, l{"RadialGradient", 0, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -1}},
		"dash": {page, l{"SetDashPattern", l{-1}, 0}}, "dashes": {page, l{"SetDashPattern", l{0, 0}, 0}}, "style": {page, l{"Rect", 0, 0, 1, 1, "X"}}, "zoom": {l{"SetDisplayMode", "x", ""}}, "layout": {l{"SetDisplayMode", "real", "x"}}, "cap": {l{"SetLineCapStyle", "x"}}, "align": {l{"SetFont", "Times", "", 9}, page, l{"CellFormat", 9, 9, "x", "", 0, "Q", false, 0, ""}},
	} {
		with("mistake-"+name, nil, steps...)
	}
	list = append(list, fontCase("NoGPOS.ttf"))
	return append(list, tables(dejavu, lorem)...)
}

// fontCase draws every Hebrew letter with every mark, and text with kerning.
func fontCase(font string) testCase {
	steps := l{l{"AddUTF8Font", "x", "", font}, l{"SetFont", "x", "", 12}, l{"AddPage"}}
	for _, mark := range []string{"\u05BC", "\u05C1", "\u05C2", "\u05BC\u05C1", "\u05B7", "\u05B8", "\u05B9", "\u05BC\u05B0", "\u05B4", "\u05BB", "\u05BF", "\u05BD"} {
		var b strings.Builder
		for letter := 'א'; letter <= 'ת'; letter++ {
			b.WriteRune(letter)
			b.WriteString(mark)
		}
		steps = append(steps, l{"Cell", 0, 8, b.String()}, l{"Ln", 8}, get("GetStringWidth", b.String()))
	}
	for _, t := range []string{"AVATAR To Te We. P, LT fi", "بَ تُ سّ محمد لا", "สวัสดี น้ำ ที่", "e\u0301 q\u0323"} {
		steps = append(steps, l{"Cell", 0, 8, t}, l{"Ln", 8}, get("GetStringWidth", t))
	}
	return testCase{Name: "font-" + strings.TrimSuffix(font, ".ttf"), New: l{"P", "mm", "A4"}, Steps: steps}
}

func tables(dejavu l, lorem string) (list []testCase) {
	start := append(append(l{}, dejavu...), l{"AddPage"})
	add := func(name string, steps ...any) {
		list = append(list, testCase{Name: "table-" + name, New: l{"P", "mm", "A4"}, Steps: append(append(l{}, start...), steps...)})
	}
	draw := on("t", "Draw")
	add("plain", set("t", "NewTable", 30, 0), on("t", "AddHeader", "Head", "Other"), on("t", "AddRow", 1, 2.5), on("t", "AddRow", true, nil), on("t", "AddRow", "short"), on("t", "AddRow", l{"e", "f"}), on("t", "AddRow", m{"Text": "over two", "ColSpan": 2}), draw, get("GetXY"), draw, get("GetXY"))
	add("looks", l{"SetFillColor", 1, 2, 3}, set("t", "NewTable", 0, 0, 25), fields("t", m{"HeaderStyle": m{"Fill": l{40, 60, 90}, "Color": l{255, 255, 255}, "Size": 14, "Align": "C"}, "Columns": l{m{}, m{"Align": "jm"}, m{"Align": "RB", "Family": "Times", "Style": "B"}}, "Stripe": l{238, 242, 248}, "Style": m{"Border": "tb"}, "BorderColor": l{200, 0, 0}, "BorderWidth": 0.7, "Padding": 2, "LineHeight": 1.5, "Width": 150}),
		on("t", "AddHeader", "Item", "Description", "Price"), on("t", "AddRow", "Paper", lorem, 4.5), on("t", "AddRow", "Ink", m{"Runs": l{m{"Text": "Black, "}, m{"Text": "new", "Size": 20, "Color": l{255, 0, 0}, "Link": "https://a.b"}, m{"Text": " and Times", "Family": "Times", "Style": "IU"}}}, 12), on("t", "AddStyledRow", m{"Style": "R", "Fill": l{9, 200, 9}, "Border": "1"}, m{"Text": "Sum", "ColSpan": 2, "Style": m{"Border": "0"}}, 16.5), draw, get("GetXY"), get("GetFillColor"), get("GetFontSize"))
	add("spans", set("t", "NewTable", 0, 0, 0), on("t", "AddRow", m{"Text": "a\nb\nc\nd", "RowSpan": 2}, "b", "c"), on("t", "AddRow", m{"Text": "d", "ColSpan": 2, "RowSpan": 3}), on("t", "AddRow", "e"), on("t", "AddRow", "f"), on("t", "AddRow", "g", "h", lorem), draw)
	add("scripts", l{"AddUTF8Font", "hebrew", "", "NotoSansHebrew-Light.ttf"}, l{"AddUTF8Font", "arabic", "", "NotoSansArabic-Light.ttf"}, l{"SetFallbackFonts", "hebrew", "arabic"}, set("t", "NewTable", 40, 0), on("t", "AddRow", "שלום עולם hello", l{m{"Text": "שלום "}, m{"Text": "hello ", "Size": 20}, m{"Text": "world"}, m{"Text": " עולם"}}), on("t", "AddRow", "محمد (abc) محمد محمد", l{m{"Text": "مح"}, m{"Text": "مد (", "Color": l{255, 0, 0}}, m{"Text": "a)"}}), draw)
	add("template", set("t", "NewTable", 0), on("t", "AddRow", "x"), set("p", "CreateTemplate", do(draw)), l{"UseTemplate", v("p"), 0, 50, 0, 0})
	add("high", set("t", "NewTable", 40, 0), on("t", "AddHeader", "H"), on("t", "AddRow", "a", strings.Repeat(lorem, 60)), on("t", "AddRow", "b", m{"Text": strings.Repeat("x\n", 30), "Style": m{"Align": "B"}}), draw, get("PageNo"), get("GetXY"))
	for name, steps := range map[string]l{
		"many-cells": {set("t", "NewTable", 10), on("t", "AddRow", 1, 2)}, "wide": {set("t", "NewTable", 10, 10), on("t", "AddRow", m{"ColSpan": 3})}, "negative": {set("t", "NewTable", -10), on("t", "AddRow", 1)}, "no-room": {set("t", "NewTable", 5000, 0), on("t", "AddRow", 1)}, "padding": {set("t", "NewTable", 10), fields("t", m{"Padding": -1})},
		"size": {set("t", "NewTable", 10), on("t", "AddRow", m{"Runs": l{m{"Text": "x", "Size": -1}}})}, "columns": {set("t", "NewTable"), on("t", "AddRow", m{"ColSpan": 1 << 50})}, "high-header": {set("t", "NewTable", 10), on("t", "AddHeader", strings.Repeat("\n", 200)), on("t", "AddRow", 1)},
		"over-above": {set("t", "NewTable", 10, 10), on("t", "AddRow", 1, m{"RowSpan": 2}), on("t", "AddRow", m{"ColSpan": 2})},
	} {
		add("bad-"+name, append(steps, draw)...)
	}
	for seed := range int64(30 * rounds) {
		r := rand.New(rand.NewSource(seed + firstSeed))
		columns := 1 + r.Intn(5)
		widths := l{"NewTable"}
		for range columns {
			widths = append(widths, []int{0, 0, 15}[r.Intn(3)])
		}
		if columns == 1 || r.Intn(4) == 0 {
			widths = append(l{"NewTable"}, make(l, columns)...)
			for i := range columns {
				widths[i+1] = 0
			}
		}
		steps := l{l{"SetY", 10 + r.Intn(200)}, m{"set": "t", "call": widths}}
		if r.Intn(2) == 0 {
			steps = append(steps, on("t", "AddHeader", "HEAD"))
		}
		if r.Intn(2) == 0 {
			steps = append(steps, fields("t", m{"Stripe": l{200, 210, 220}, "Style": m{"Border": []string{"", "LR", "TB", "0"}[r.Intn(4)]}}))
		}
		taken := make([]int, columns)
		words := 0
		for range 1 + r.Intn(30) {
			row := l{"AddRow"}
			for col := 0; col < columns; {
				if taken[col] > 0 {
					col++
					continue
				}
				cols, rows := 1, 1
				for col+cols < columns && taken[col+cols] <= 0 && r.Intn(4) == 0 {
					cols++
				}
				if r.Intn(6) == 0 {
					rows = 1 + r.Intn(5)
				}
				n := r.Intn(6)
				if r.Intn(40) == 0 {
					n = 200
				}
				runs := l{}
				for range n {
					runs = append(runs, m{"Text": fmt.Sprintf("w%d ", words), "Size": 6 + r.Intn(8), "Family": []string{"", "Times"}[r.Intn(2)]})
					words++
				}
				for k := range cols {
					taken[col+k] = rows
				}
				col += cols
				row = append(row, m{"Runs": runs, "ColSpan": cols, "RowSpan": rows, "Style": m{"Align": []string{"", "C", "R", "J", "M", "RB"}[r.Intn(6)]}})
			}
			for k := range taken {
				taken[k]--
			}
			steps = append(steps, m{"on": "t", "call": row})
		}
		add(fmt.Sprintf("random%02d", seed), append(steps, draw, get("GetXY"), get("PageNo"))...)
	}
	return list
}
