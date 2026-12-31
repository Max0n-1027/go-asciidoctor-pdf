package pdf

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // GIF デコーダ
	_ "image/png" // PNG デコーダ
)

// Image は文書に配置する画像です。
type Image struct {
	W, H    int
	resName string
}

// Name は内容ストリームから参照するリソース名を返します。
func (i *Image) Name() string { return i.resName }

// imageData は PDF に埋め込む画像のデータです。同じデータの画像を何度配置しても、埋め込むのは 1 度だけです。
type imageData struct {
	w, h  int
	dict  string
	data  []byte
	smask []byte
	key   [sha256.Size]byte
	id    int // 書き出したオブジェクトの番号
}

var errImageFormat = errors.New("image file is an unrecognised format")

// AddImage は画像データ (PNG / JPEG / GIF) を文書に登録します。
func (d *Document) AddImage(data []byte) (*Image, error) {
	key := sha256.Sum256(data)
	var src *imageData
	for _, img := range d.images {
		if img.key == key {
			src = img
		}
	}
	if src == nil {
		var err error
		if src, err = decodeImage(data); err != nil {
			return nil, err
		}
		src.key = key
		d.images = append(d.images, src)
	}
	d.placed = append(d.placed, src)
	return &Image{W: src.w, H: src.h, resName: imageName(len(d.placed) - 1)}, nil
}

func imageName(i int) string { return fmt.Sprintf("I%d", i+1) }

func decodeImage(data []byte) (*imageData, error) {
	switch {
	case isJPEG(data):
		return jpegImage(data)
	case !IsImage(data):
		return nil, errImageFormat
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return rasterImage(src), nil
}

func isJPEG(data []byte) bool { return len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8 }

// IsImage は対応している画像形式 (PNG / JPEG / GIF) のデータかどうかを、先頭のバイト列から判定します。
func IsImage(data []byte) bool {
	for _, magic := range []string{"\xFF\xD8\xFF", pngMagic, "GIF87a", "GIF89a"} {
		if bytes.HasPrefix(data, []byte(magic)) {
			return true
		}
	}
	return false
}

const pngMagic = "\x89PNG\r\n\x1a\n"

// ImageSize は画像を登録せずにピクセル寸法だけを返します。
func ImageSize(data []byte) (int, int, error) {
	switch {
	case isJPEG(data):
		img, err := jpegImage(data)
		if err != nil {
			return 0, 0, err
		}
		return img.w, img.h, nil
	case !IsImage(data):
		return 0, 0, errImageFormat
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

func jpegImage(data []byte) (*imageData, error) {
	p := 2
	adobe := false
	for p+4 <= len(data) {
		if data[p] != 0xFF {
			return nil, errors.New("invalid JPEG marker")
		}
		marker := data[p+1]
		if marker == 0xFF {
			p++
			continue
		}
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			p += 2
			continue
		}
		length := int(data[p+2])<<8 | int(data[p+3])
		if marker == 0xEE && p+4+5 <= len(data) && string(data[p+4:p+9]) == "Adobe" {
			adobe = true
		}
		if (marker >= 0xC0 && marker <= 0xCF) && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			if p+10 > len(data) {
				break
			}
			bits := int(data[p+4])
			h := int(data[p+5])<<8 | int(data[p+6])
			w := int(data[p+7])<<8 | int(data[p+8])
			comps := int(data[p+9])
			cs := "/DeviceRGB"
			decode := ""
			switch comps {
			case 1:
				cs = "/DeviceGray"
			case 4:
				cs = "/DeviceCMYK"
				if adobe {
					decode = " /Decode [1 0 1 0 1 0 1 0]"
				}
			}
			return &imageData{w: w, h: h, data: data,
				dict: fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent %d /Filter [/DCTDecode]%s", w, h, cs, bits, decode)}, nil
		}
		p += 2 + length
	}
	return nil, errors.New("could not determine JPEG dimensions")
}

func rasterImage(src image.Image) *imageData {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := false
	switch src.(type) {
	case *image.Gray, *image.Gray16:
		gray = true
	}
	comps := 3
	if gray {
		comps = 1
	}
	pix := make([]byte, 0, w*h*comps)
	alpha := make([]byte, 0, w*h)
	hasAlpha := false
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
			if gray {
				pix = append(pix, c.R)
			} else {
				pix = append(pix, c.R, c.G, c.B)
			}
			alpha = append(alpha, c.A)
			if c.A != 255 {
				hasAlpha = true
			}
		}
	}
	cs := "/DeviceRGB"
	if gray {
		cs = "/DeviceGray"
	}
	img := &imageData{w: w, h: h, data: deflate(pix),
		dict: fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter [/FlateDecode]", w, h, cs)}
	if hasAlpha {
		img.smask = deflate(alpha)
	}
	return img
}

func (w *writer) writeImage(img *imageData) int {
	dict := img.dict
	if img.smask != nil {
		id := w.addRawStream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter [/FlateDecode]", img.w, img.h), img.smask)
		dict += fmt.Sprintf(" /SMask %d 0 R", id)
	}
	return w.addRawStream(dict, img.data)
}
