package pdf

import (
	"bytes"
	"compress/flate"
	"compress/lzw"
	"compress/zlib"
	"encoding/ascii85"
	"encoding/hex"
	"fmt"
	"io"
)

// Decode はストリームのフィルターを適用してデータを復元します。
func (r *Reader) Decode(s *Stream) ([]byte, error) {
	data := s.Data
	filters := r.names(s.Dict["Filter"])
	var parms []Dict
	switch p := r.resolve(s.Dict["DecodeParms"]).(type) {
	case Dict:
		parms = []Dict{p}
	case Array:
		for _, e := range p {
			parms = append(parms, r.dict(e))
		}
	}
	for i, f := range filters {
		var p Dict
		if i < len(parms) {
			p = parms[i]
		}
		var err error
		switch f {
		case "FlateDecode", "Fl":
			if data, err = inflate(data); err == nil {
				data, err = r.unpredict(data, p)
			}
		case "LZWDecode", "LZW":
			rd := lzw.NewReader(bytes.NewReader(data), lzw.MSB, 8)
			data, err = io.ReadAll(rd)
			rd.Close()
			if err != nil && len(data) > 0 {
				err = nil
			}
			if err == nil {
				data, err = r.unpredict(data, p)
			}
		case "ASCIIHexDecode", "AHx":
			data, err = asciiHexDecode(data)
		case "ASCII85Decode", "A85":
			data, err = ascii85Decode(data)
		case "RunLengthDecode", "RL":
			data = runLengthDecode(data)
		case "Crypt":
		default:
			return nil, fmt.Errorf("unsupported stream filter %s", f)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}
	return data, nil
}

func inflate(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		// zlib ヘッダーのない生の deflate データ
		out, err2 := io.ReadAll(flate.NewReader(bytes.NewReader(data)))
		if len(out) > 0 {
			return out, nil
		}
		if err2 != nil {
			return nil, err
		}
		return out, nil
	}
	out, err := io.ReadAll(zr)
	if err != nil && len(out) > 0 {
		// 末尾が壊れていても読めた分は使う
		return out, nil
	}
	return out, err
}

func (r *Reader) unpredict(data []byte, p Dict) ([]byte, error) {
	if p == nil {
		return data, nil
	}
	pred := r.intOf(p["Predictor"], 1)
	if pred < 2 {
		return data, nil
	}
	colors := r.intOf(p["Colors"], 1)
	bpc := r.intOf(p["BitsPerComponent"], 8)
	cols := r.intOf(p["Columns"], 1)
	bpp := colors * bpc / 8
	if bpp < 1 {
		bpp = 1
	}
	rowLen := (colors*bpc*cols + 7) / 8
	if rowLen <= 0 {
		return data, nil
	}
	if pred == 2 {
		if bpc != 8 {
			return data, nil
		}
		out := append([]byte(nil), data...)
		for row := 0; row < len(out); row += rowLen {
			end := row + rowLen
			if end > len(out) {
				end = len(out)
			}
			for i := row + bpp; i < end; i++ {
				out[i] += out[i-bpp]
			}
		}
		return out, nil
	}
	out := make([]byte, 0, len(data))
	prev := make([]byte, rowLen)
	for pos := 0; pos < len(data); pos += rowLen + 1 {
		ft := data[pos]
		row := make([]byte, rowLen)
		copy(row, data[min(pos+1, len(data)):min(pos+1+rowLen, len(data))])
		for i := 0; i < rowLen; i++ {
			var left, upLeft byte
			if i >= bpp {
				left, upLeft = row[i-bpp], prev[i-bpp]
			}
			up := prev[i]
			switch ft {
			case 1:
				row[i] += left
			case 2:
				row[i] += up
			case 3:
				row[i] += byte((int(left) + int(up)) / 2)
			case 4:
				row[i] += paeth(left, up, upLeft)
			}
		}
		out = append(out, row...)
		prev = row
	}
	return out, nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func asciiHexDecode(data []byte) ([]byte, error) {
	var digits []byte
	for _, c := range data {
		if c == '>' {
			break
		}
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			digits = append(digits, c)
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	out := make([]byte, len(digits)/2)
	_, err := hex.Decode(out, digits)
	return out, err
}

func ascii85Decode(data []byte) ([]byte, error) {
	data = bytes.TrimSpace(data)
	data = bytes.TrimPrefix(data, []byte("<~"))
	if i := bytes.Index(data, []byte("~>")); i >= 0 {
		data = data[:i]
	}
	out := make([]byte, len(data)*4/5+8)
	n, _, err := ascii85.Decode(out, data, true)
	return out[:n], err
}

func runLengthDecode(data []byte) []byte {
	var out []byte
	for i := 0; i < len(data); {
		n := int(data[i])
		i++
		switch {
		case n < 128:
			end := min(i+n+1, len(data))
			out = append(out, data[i:end]...)
			i = end
		case n > 128:
			if i < len(data) {
				out = append(out, bytes.Repeat([]byte{data[i]}, 257-n)...)
			}
			i++
		default:
			return out
		}
	}
	return out
}
