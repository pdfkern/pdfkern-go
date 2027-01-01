package pdfkern

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"fmt"
	"io"
)

// maxUnpacked is the largest size of one unpacked stream of a source file.
const maxUnpacked = 256 << 20

// pack compresses data for a FlateDecode stream.
func pack(data []byte) []byte {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write(data) // a buffer does not fail
	z.Close()
	return b.Bytes()
}

// unpack undoes the filters of a stream.
func (s *reading) unpack(st stream) ([]byte, error) {
	filters, err := s.list(st.dict["Filter"])
	if err != nil {
		return nil, err
	}
	params, err := s.list(st.dict["DecodeParms"])
	if err != nil {
		return nil, err
	}
	if len(filters) > 10 {
		return nil, errors.New("a stream has too many filters")
	}
	data := st.data
	for i, f := range filters {
		var parms dict
		if i < len(params) {
			if parms, err = s.dict(params[i]); err != nil {
				return nil, err
			}
		}
		if f, err = s.resolve(f); err != nil {
			return nil, err
		}
		switch f {
		case name("FlateDecode"), name("Fl"):
			if data, err = inflate(data); err == nil {
				data, err = s.unpredict(data, parms)
			}
		case name("ASCIIHexDecode"), name("AHx"):
			data, _, _ = bytes.Cut(data, []byte(">"))
			data, err = unhex(data)
		case name("ASCII85Decode"), name("A85"):
			data, _, _ = bytes.Cut(bytes.TrimPrefix(bytes.TrimSpace(data), []byte("<~")), []byte("~>"))
			data, err = io.ReadAll(ascii85.NewDecoder(bytes.NewReader(data)))
		default:
			err = fmt.Errorf("the filter %v is not supported", f)
		}
		if err != nil {
			return nil, err
		}
		if s.unpacked += len(data); i+1 < len(filters) { // the next filter may cut it off
			s.wasted += len(data)
		}
		if s.unpacked > maxUnpacked || s.wasted > maxUnpacked {
			return nil, errors.New("the streams are too large")
		}
	}
	return data, nil
}

func inflate(data []byte) ([]byte, error) {
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(z, maxUnpacked+1))
	if len(out) > maxUnpacked {
		return nil, errors.New("a stream is too large")
	}
	if len(out) > 0 && (errors.Is(err, zlib.ErrChecksum) || errors.Is(err, io.ErrUnexpectedEOF)) {
		err = nil // other readers accept a missing or wrong checksum too
	}
	return out, err
}

// unpredict undoes the row filters that a Flate stream may have.
func (s *reading) unpredict(data []byte, parms dict) ([]byte, error) {
	get := func(key name, standard int) int {
		if v, err := s.resolve(parms[key]); err == nil {
			if n, ok := v.(int); ok {
				return n
			}
		}
		return standard
	}
	predictor := get("Predictor", 1)
	if predictor == 1 {
		return data, nil
	}
	colors, bits, columns := get("Colors", 1), get("BitsPerComponent", 8), get("Columns", 1)
	if predictor < 10 || colors < 1 || colors > 32 || bits < 1 || bits > 16 || columns < 1 || columns > 1<<24 {
		return nil, fmt.Errorf("the predictor %d is not supported", predictor)
	}
	size, step := (colors*bits*columns+7)/8, max(1, colors*bits/8)
	out := make([]byte, 0, len(data))
	above := make([]byte, size)
	for len(data) > 1 {
		row := data[1:min(len(data), size+1)]
		if err := unfilterRow(data[0], row, above, step); err != nil {
			return nil, err
		}
		out = append(out, row...)
		data = data[1+len(row):]
		above = row
	}
	return out, nil
}

// unfilterRow undoes the PNG filter of a row. above is the row before it, step the bytes of a pixel.
func unfilterRow(filter byte, row, above []byte, step int) error {
	above = above[:len(row)]
	switch filter {
	case 0:
	case 1:
		for i := step; i < len(row); i++ {
			row[i] += row[i-step]
		}
	case 2:
		for i := range row {
			row[i] += above[i]
		}
	case 3:
		for i := range row {
			left := 0
			if i >= step {
				left = int(row[i-step])
			}
			row[i] += byte((left + int(above[i])) / 2)
		}
	case 4:
		for i := range row {
			var left, corner int
			if i >= step {
				left, corner = int(row[i-step]), int(above[i-step])
			}
			row[i] += paeth(left, int(above[i]), corner)
		}
	default:
		return fmt.Errorf("the row filter %d does not exist", filter)
	}
	return nil
}

func paeth(left, up, corner int) byte {
	p := left + up - corner
	dl, du, dc := max(p-left, left-p), max(p-up, up-p), max(p-corner, corner-p)
	switch {
	case dl <= du && dl <= dc:
		return byte(left)
	case du <= dc:
		return byte(up)
	}
	return byte(corner)
}
