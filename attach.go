package pdfkern

import "fmt"

// Attachment is a file inside the document.
type Attachment struct {
	Content     []byte
	Filename    string
	Description string // a viewer may show it
}

// SetAttachments puts files in the document that do not belong to a place on a page. They must not
// change before Output, and neither must those of AddAttachmentAnnotation.
func (d *Document) SetAttachments(files []Attachment) { d.attachments = files }

// AddAttachmentAnnotation makes a rectangle of the page open a file. Nothing is drawn there. A file of several places is
// stored once.
func (d *Document) AddAttachmentAnnotation(file *Attachment, x, y, w, h float64) {
	if file != nil && d.onPage("an attachment") {
		d.page.links = append(d.page.links, pageLink{box: d.box(x, y, w, h), file: file})
	}
}

func (a *Attachment) write(w *writer) ref {
	if r, ok := w.done[a]; ok {
		return r
	}
	content := w.addStream(dict{"Type": name("EmbeddedFile"), "Params": dict{"Size": len(a.Content)}}, a.Content)
	r := w.add(dict{"Type": name("Filespec"), "F": textString(a.Filename), "UF": textString(a.Filename),
		"Desc": textString(a.Description), "EF": dict{"F": content, "UF": content}})
	w.done[a] = r
	return r
}

// SetJavascript sets a program that a viewer runs when it opens the document. Most viewers do not.
func (d *Document) SetJavascript(script string) { d.script = script }

// SetXmpMetadata sets the description of the document in the XML form XMP.
func (d *Document) SetXmpMetadata(xmp []byte) { d.xmp = xmp }

// SetDisplayMode sets how a viewer opens the document. zoom is "fullpage", "fullwidth", "real" (100 %) or "default".
// layout is "single", "continuous", "two" or "default" (also when empty), or a name of PDF such as "TwoPageRight".
func (d *Document) SetDisplayMode(zoom, layout string) {
	switch zoom {
	case "fullpage", "fullwidth", "real", "default":
	default:
		d.SetErrorf("pdfkern: the zoom %q is not known", zoom)
		return
	}
	switch layout {
	case "", "default":
		layout = ""
	case "single":
		layout = "SinglePage"
	case "continuous":
		layout = "OneColumn"
	case "two":
		layout = "TwoColumnLeft"
	case "SinglePage", "OneColumn", "TwoColumnLeft", "TwoColumnRight", "TwoPageLeft", "TwoPageRight":
	default:
		d.SetErrorf("pdfkern: the layout %q is not known", layout)
		return
	}
	d.zoom, d.layout = zoom, layout
}

// writeExtras adds what is not on a page to the catalog.
func (d *Document) writeExtras(w *writer, catalog dict, first ref) error {
	names := dict{}
	if len(d.attachments) > 0 {
		list := array{}
		for i := range d.attachments { // the names must be in order
			list = append(list, str(fmt.Sprintf("Attachment%06d", i+1)), d.attachments[i].write(w))
		}
		names["EmbeddedFiles"] = dict{"Names": list}
	}
	if d.script != "" {
		names["JavaScript"] = dict{"Names": array{str("Script"), dict{"S": name("JavaScript"), "JS": textString(d.script)}}}
	}
	if len(names) > 0 {
		catalog["Names"] = names
	}
	if len(d.xmp) > 0 {
		catalog["Metadata"] = w.addPacked(dict{"Type": name("Metadata"), "Subtype": name("XML")}, d.xmp)
	}
	switch d.zoom {
	case "fullpage":
		catalog["OpenAction"] = array{first, name("Fit")}
	case "fullwidth":
		catalog["OpenAction"] = array{first, name("FitH"), nil}
	case "real":
		catalog["OpenAction"] = array{first, name("XYZ"), nil, nil, 1}
	}
	if d.layout != "" {
		catalog["PageLayout"] = name(d.layout)
	}
	if len(d.layers) > 0 {
		layers, err := d.writeLayers(w)
		if err != nil {
			return err
		}
		catalog["OCProperties"] = layers
		if d.layerPane {
			catalog["PageMode"] = name("UseOC")
		}
	}
	return nil
}
