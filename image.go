package pdfkern

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // for image.Decode
	"image/jpeg"
	_ "image/png" // for image.Decode
	"io"
	"os"
	"slices"
)

// maxPixels is the largest picture that is unpacked in memory. Plain PNG and JPEG files of any size are not.
const maxPixels = 100_000_000

// maxWidth is the largest width of a picture, because some rows of it are in memory.
const maxWidth = 1 << 20

// picture is an image of the document, ready to be written.
type picture struct {
	width, height int
	dict          dict
	data          []byte
	mask          *picture // the transparency
}

// ImageInfo is an image that was registered.
type ImageInfo struct {
	pic *picture
	k   float64
}

// Width is the width of the image at 72 dpi, in the unit of the document.
func (i *ImageInfo) Width() float64 { return float64(i.pic.width) / i.k }

// Height is the height of the image at 72 dpi, in the unit of the document.
func (i *ImageInfo) Height() float64 { return float64(i.pic.height) / i.k }

// Extent is the width and the height.
func (i *ImageInfo) Extent() (width, height float64) { return i.Width(), i.Height() }

// ImageOptions are the options of an image.
type ImageOptions struct {
	// ImageType is not needed: the content tells the type. It is here for code that was written for gofpdf.
	ImageType string
	// AllowNegativePosition draws an image at a negative x. Without it, a negative x means the current position.
	AllowNegativePosition bool
}

// RegisterImage reads an image file. tp is not needed: the content tells the type. A file is read once, and files with the same content are stored once.
func (d *Document) RegisterImage(file, tp string) *ImageInfo {
	if d.err != nil {
		return nil
	}
	if info := d.images[file]; info != nil {
		return info
	}
	data, err := os.ReadFile(file)
	if err != nil {
		d.SetError(fmt.Errorf("pdfkern: image: %w", err))
		return nil
	}
	return d.registerImage(file, data)
}

// RegisterImageOptionsReader reads an image under a name, which ImageOptions then takes in place of a file.
func (d *Document) RegisterImageOptionsReader(name string, _ ImageOptions, r io.Reader) *ImageInfo {
	if d.err != nil {
		return nil
	}
	if info := d.images[name]; info != nil {
		return info
	}
	data, err := io.ReadAll(r)
	if err != nil {
		d.SetError(fmt.Errorf("pdfkern: image %s: %w", name, err))
		return nil
	}
	return d.registerImage(name, data)
}

// RegisterImageOptions is RegisterImage with options.
func (d *Document) RegisterImageOptions(file string, options ImageOptions) *ImageInfo {
	return d.RegisterImage(file, options.ImageType)
}

// RegisterImageReader is RegisterImageOptionsReader without options.
func (d *Document) RegisterImageReader(name, tp string, r io.Reader) *ImageInfo {
	return d.RegisterImageOptionsReader(name, ImageOptions{ImageType: tp}, r)
}

func (d *Document) registerImage(name string, data []byte) *ImageInfo {
	sum := sha256.Sum256(data)
	pic := d.pictures[sum]
	if pic == nil {
		var err error
		if pic, err = readPicture(data); err != nil {
			d.SetError(fmt.Errorf("pdfkern: image %s: %w", name, err))
			return nil
		}
		d.pictures[sum] = pic
	}
	info := &ImageInfo{pic, d.k}
	d.images[name] = info
	return info
}

// GetImageInfo is a registered image, or nil.
func (d *Document) GetImageInfo(name string) *ImageInfo { return d.images[name] }

// ImageOptions draws a PNG, JPEG or GIF file, or a registered image, with its top-left corner at (x, y).
//
// Without a width and a height the image has 72 dpi; when only one is 0, it follows from the other. A negative one
// gives the dpi: -300 is 300 dpi, and -1 is 1 dpi, which is huge. A negative x takes the current position. With flow, the image is at the current y, breaks the page when it does not fit, and moves the
// position below it. link is a number of AddLink or 0, and linkStr a web address or empty.
func (d *Document) ImageOptions(file string, x, y, w, h float64, flow bool, options ImageOptions, link int, linkStr string) {
	info := d.RegisterImage(file, "")
	if d.err != nil || !d.onPage("an image") {
		return
	}
	if w < 0 {
		w = info.Width() * 72 / -w
	}
	if h < 0 {
		h = info.Height() * 72 / -h
	}
	switch {
	case w == 0 && h == 0:
		w, h = info.Extent()
	case w == 0:
		w = h * info.Width() / info.Height()
	case h == 0:
		h = w * info.Height() / info.Width()
	}
	if flow {
		d.breakPage(h)
		y = d.y
		d.y += h
	}
	if x < 0 && !options.AllowNegativePosition {
		x = d.x
	}
	id := d.resource(info.pic)
	d.putf("q %n 0 0 %n %n %n cm /%s Do Q\n", w*d.k, h*d.k, x*d.k, (d.h-y-h)*d.k, id)
	if link > 0 || linkStr != "" {
		d.addLink(x, y, w, h, link, linkStr)
	}
}

// Image is ImageOptions with the order of the arguments of older code. The type tp is not needed.
func (d *Document) Image(file string, x, y, w, h float64, flow bool, tp string, link int, linkStr string) {
	d.ImageOptions(file, x, y, w, h, flow, ImageOptions{ImageType: tp}, link, linkStr)
}

func (p *picture) write(w *writer) ref {
	d := dict{"Type": name("XObject"), "Subtype": name("Image"), "Width": p.width, "Height": p.height}
	for k, v := range p.dict {
		d[k] = v
	}
	if p.mask != nil {
		d["SMask"] = p.mask.write(w)
	}
	return w.addPacked(d, p.data)
}

func readPicture(data []byte) (*picture, error) {
	conf, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if conf.Width <= 0 || conf.Height <= 0 {
		return nil, errors.New("the image is empty")
	}
	if conf.Width > maxWidth {
		return nil, fmt.Errorf("the image is %d pixels wide, which is too large", conf.Width)
	}
	switch format {
	case "jpeg":
		return readJPEG(data, conf)
	case "png":
		if pic, err := readPNG(data, conf); pic != nil || err != nil {
			return pic, err
		}
	}
	if conf.Width > maxPixels/conf.Height {
		return nil, fmt.Errorf("the image has %d x %d pixels, which is too large", conf.Width, conf.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return splitImage(img)
}

func readJPEG(data []byte, conf image.Config) (*picture, error) {
	// The PDF viewer unpacks the JPEG. Reading only its head would miss a file that ends too early.
	if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	if !bytes.Contains(data[max(0, len(data)-4096):], []byte{0xFF, 0xD9}) {
		return nil, io.ErrUnexpectedEOF
	}
	d := dict{"Filter": name("DCTDecode"), "BitsPerComponent": 8, "ColorSpace": name("DeviceRGB")}
	switch conf.ColorModel {
	case color.GrayModel:
		d["ColorSpace"] = name("DeviceGray")
	case color.CMYKModel:
		d["ColorSpace"] = name("DeviceCMYK")
		if bytes.Contains(data[:min(len(data), 1<<16)], []byte("Adobe\x00")) { // Adobe stores the opposite of each ink
			d["Decode"] = array{1, 0, 1, 0, 1, 0, 1, 0}
		}
	}
	return &picture{width: conf.Width, height: conf.Height, dict: d, data: data}, nil
}

// readPNG takes the packed pixels of a PNG as they are, or splits them row by row when there is an alpha channel, so
// that a large picture is never in memory as a whole. It returns nil for the kinds that image/png has to read.
func readPNG(data []byte, conf image.Config) (*picture, error) {
	const head = 8 + 8 // the signature, the length and the type of the first chunk
	if len(data) < head+13 {
		return nil, io.ErrUnexpectedEOF
	}
	depth, kind, interlaced := int(data[head+8]), data[head+9], data[head+12] != 0
	var packed [][]byte
	var palette []byte
	transparent, complete := false, false
	for rest := data[8:]; len(rest) >= 12 && !complete; {
		n := int(binary.BigEndian.Uint32(rest))
		if n > len(rest)-12 {
			return nil, io.ErrUnexpectedEOF
		}
		switch string(rest[4:8]) {
		case "IDAT":
			packed = append(packed, rest[8:8+n])
		case "PLTE":
			palette = rest[8 : 8+n]
		case "tRNS":
			transparent = true
		case "IEND":
			complete = true
		}
		rest = rest[12+n:]
	}
	if !complete || len(packed) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if interlaced || transparent {
		return nil, nil
	}
	pic := &picture{width: conf.Width, height: conf.Height}
	pixels := func(space any, colors int) dict {
		return dict{"Filter": name("FlateDecode"), "ColorSpace": space, "BitsPerComponent": depth, "DecodeParms": dict{
			"Predictor": 15, "Colors": colors, "BitsPerComponent": depth, "Columns": conf.Width}}
	}
	switch {
	case kind == 0:
		pic.dict = pixels(name("DeviceGray"), 1)
	case kind == 2:
		pic.dict = pixels(name("DeviceRGB"), 3)
	case kind == 3 && len(palette) >= 3:
		pic.dict = pixels(array{name("Indexed"), name("DeviceRGB"), len(palette)/3 - 1, str(palette)}, 1)
	case kind == 4 && depth == 8:
		return pic, splitPNG(pic, packed, 1)
	case kind == 6 && depth == 8:
		return pic, splitPNG(pic, packed, 3)
	default:
		return nil, nil
	}
	pic.data = slices.Concat(packed...)
	return pic, checkRows(packed, (conf.Width*depth*pic.dict["DecodeParms"].(dict)["Colors"].(int)+7)/8+1, conf.Height)
}

// checkRows reports packed pixels that are damaged. The viewer would show an empty place.
func checkRows(packed [][]byte, size, rows int) error {
	z, err := unzip(packed)
	if err != nil {
		return err
	}
	if n, err := io.Copy(io.Discard, io.LimitReader(z, int64(size)*int64(rows))); err != nil {
		return err
	} else if n < int64(size)*int64(rows) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func unzip(packed [][]byte) (io.Reader, error) {
	readers := make([]io.Reader, len(packed))
	for i, p := range packed {
		readers[i] = bytes.NewReader(p)
	}
	return zlib.NewReader(io.MultiReader(readers...))
}

// splitPNG packs the colours (1 or 3 for each pixel) and the alpha channel of a PNG in two streams. The filters of PNG work on
// each channel alone, so the rows stay filtered, which usually packs better.
func splitPNG(pic *picture, packed [][]byte, colors int) error {
	in, err := unzip(packed)
	if err != nil {
		return err
	}
	w, step := pic.width, colors+1
	row := make([]byte, 1+step*w)
	plain, above := make([]byte, w), make([]byte, w) // alpha without a filter, as long as all is opaque
	opaque := true
	return pic.pack(colors, true, func(color, alpha []byte) (bool, error) {
		if _, err := io.ReadFull(in, row); err != nil {
			return false, err
		}
		filter, pixels := row[0], row[1:]
		if filter > 4 {
			return false, fmt.Errorf("the row filter %d does not exist", filter)
		}
		color[0], alpha[0] = filter, filter
		color, alpha = color[1:], alpha[1:]
		if colors == 3 {
			for x := range w {
				px := pixels[4*x : 4*x+4 : 4*x+4]
				c := color[3*x : 3*x+3 : 3*x+3]
				c[0], c[1], c[2] = px[0], px[1], px[2]
				alpha[x] = px[3]
			}
		} else {
			for x := range w {
				color[x], alpha[x] = pixels[2*x], pixels[2*x+1]
			}
		}
		if opaque {
			copy(plain, alpha)
			if err := unfilterRow(filter, plain, above, 1); err != nil {
				return false, err
			}
			opaque = allOpaque(plain)
			plain, above = above, plain
		}
		return opaque, nil
	})
}

func allOpaque(alpha []byte) bool {
	for _, a := range alpha {
		if a != 255 {
			return false
		}
	}
	return true
}

// splitImage is splitPNG for an image that is in memory.
func splitImage(img image.Image) (*picture, error) {
	b := img.Bounds()
	pic := &picture{width: b.Dx(), height: b.Dy()}
	y := b.Min.Y
	err := pic.pack(3, false, func(colors, alpha []byte) (bool, error) {
		for x := range pic.width {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, y)).(color.NRGBA)
			colors[3*x], colors[3*x+1], colors[3*x+2], alpha[x] = c.R, c.G, c.B, c.A
		}
		y++
		return allOpaque(alpha), nil
	})
	return pic, err
}

// pack fills the picture. next gives the colours and the alpha values of one row after the other, and whether the row is
// opaque. Filtered rows begin with the number of their PNG filter.
func (p *picture) pack(colors int, filtered bool, next func(color, alpha []byte) (opaque bool, err error)) error {
	pixels := func(space name, colors int) dict {
		d := dict{"Filter": name("FlateDecode"), "ColorSpace": space, "BitsPerComponent": 8}
		if filtered {
			d["DecodeParms"] = dict{"Predictor": 15, "Colors": colors, "BitsPerComponent": 8, "Columns": p.width}
		}
		return d
	}
	space, extra := name("DeviceRGB"), 0
	if colors == 1 {
		space = "DeviceGray"
	}
	if filtered {
		extra = 1
	}
	p.dict = pixels(space, colors)
	p.mask = &picture{width: p.width, height: p.height, dict: pixels("DeviceGray", 1)}
	color, alpha := newPacker(), newPacker()
	rowColor, rowAlpha := make([]byte, extra+colors*p.width), make([]byte, extra+p.width)
	opaque := true
	var err error
	for range p.height {
		var ok bool
		if ok, err = next(rowColor, rowAlpha); err != nil {
			break
		}
		opaque = opaque && ok
		color.Write(rowColor) // an error comes back from finish
		alpha.Write(rowAlpha)
	}
	p.data, p.mask.data = color.finish(), alpha.finish()
	if opaque {
		p.mask = nil
	}
	return err
}

// packer compresses what is written to it in a goroutine of its own, so that both channels are packed at the same time.
type packer struct {
	*bufio.Writer
	pipe *io.PipeWriter
	out  bytes.Buffer
	done chan struct{}
}

func newPacker() *packer {
	const block = 256 << 10
	r, w := io.Pipe()
	p := &packer{Writer: bufio.NewWriterSize(w, block), pipe: w, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		z, err := zlib.NewWriterLevel(&p.out, 7) // the flat areas of a chart are much larger with level 6
		if err == nil {
			_, err = io.CopyBuffer(z, r, make([]byte, block))
			z.Close()
		}
		r.CloseWithError(err)
	}()
	return p
}

func (p *packer) finish() []byte {
	p.Flush()
	p.pipe.Close()
	<-p.done
	return p.out.Bytes()
}
