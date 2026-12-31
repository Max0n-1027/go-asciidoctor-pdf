package svg

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

const unparseableImage = "image tag references image data which could not be parsed"

// nested は SVG の中に埋め込まれた SVG です。
type nested struct {
	d     *Document
	calls []*call
}

func (e *element) parseImage() error {
	if err := e.require("width", "height"); err != nil {
		return err
	}
	if e.hidden() {
		return errSkip
	}
	ref, ok := e.href()
	if !ok {
		return errors.New("image tag must have an href or xlink:href")
	}
	fragment := ""
	if i := strings.LastIndexByte(ref, '#'); i >= 0 && !strings.HasPrefix(ref, "data:") {
		ref, fragment = ref[:i], ref[i+1:]
	}
	if slices.Contains(e.st.imageURLs, ref) {
		return errors.New("image tag references '" + ref + "', which contains it")
	}
	x, y := e.xLen(e.attrOr("x", "0")), e.yPos(e.attrOr("y", "0"))
	w, h := e.xLen(e.attrs["width"]), e.yLen(e.attrs["height"])
	if err := e.requirePositive(w, h); err != nil {
		return err
	}
	data, err := e.d.load(ref)
	if err != nil {
		return errors.New("Error retrieving URL " + ref + ": " + err.Error())
	}
	ratio, hasRatio := e.attrs["preserveAspectRatio"]
	var sub *Document
	var imageW, imageH float64
	switch {
	case pdf.IsImage(data):
		pw, ph, err := pdf.ImageSize(data)
		if err != nil {
			return errors.New(unparseableImage)
		}
		imageW, imageH = float64(pw), float64(ph)
	case bytes.Contains(data, []byte("<svg")):
		root, err := parseXML(data)
		if err != nil {
			return errors.New("image tag references SVG data which could not be parsed")
		}
		overrides := map[string]string{}
		if hasRatio {
			overrides["preserveAspectRatio"] = ratio
		}
		maps.Copy(overrides, viewOverrides(root, fragment))
		sub = e.d.nested(root, w, h, overrides)
		imageW, imageH = sub.size.outWidth, sub.size.outHeight
	default:
		return errors.New("Unsupported image type supplied to image tag")
	}
	a := newAspect(ratio, w, h, imageW, imageH)
	left, top := x+a.x, y-a.y
	e.bbox = &box{left, top, left + a.w, top - a.h}
	e.draw = func() {
		if a.slice {
			e.op("save")
			e.op("rect", x, y, w, h)
			e.add(&call{op: "clip"})
		}
		if sub != nil {
			e.enter(&call{op: "transform", args: []float64{1, 0, 0, 1, left, top}})
			content := nested{d: sub}
			if !sub.size.invalid() {
				st := newState()
				st.depth = e.st.depth
				st.imageURLs = append(slices.Clone(e.st.imageURLs), ref)
				content.calls = sub.rootCalls(st)
			}
			e.add(&call{op: "document", data: content})
		} else {
			e.add(&call{op: "image", args: []float64{left, top, a.w, a.h}, data: data})
		}
		if a.slice {
			e.op("restore")
		}
	}
	return nil
}

// nested は SVG に埋め込まれた SVG の文書を作ります。埋め込まれた SVG からはファイルを読み込めません。
func (d *Document) nested(root *node, w, h float64, overrides map[string]string) *Document {
	opts := d.opts
	opts.ReadFile, opts.Bounds = nil, [2]float64{w, h}
	sub := newDocument(root, opts, func(name string) (string, bool) {
		if v, ok := overrides[name]; ok {
			return v, true
		}
		return root.attr(name)
	})
	sub.top = d.top
	for family, styles := range d.faces {
		if sub.faces == nil {
			sub.faces = map[string]map[string]*pdf.Font{}
		}
		sub.faces[family] = maps.Clone(styles)
	}
	sub.size.reqWidth, sub.size.reqHeight = &w, &h
	sub.size.calculate()
	sub.styles = sub.loadStyles(root)
	return sub
}

// viewOverrides は URL のフラグメントで指定された表示範囲 (svgView または view 要素) を返します。
func viewOverrides(root *node, fragment string) map[string]string {
	out := map[string]string{}
	spec, ok := strings.CutPrefix(fragment, "svgView(")
	if ok && strings.HasSuffix(spec, ")") {
		for _, part := range strings.Split(spec[:len(spec)-1], ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "(")
			if name == "viewBox" || name == "preserveAspectRatio" {
				out[name] = strings.TrimSuffix(value, ")")
			}
		}
	} else if fragment != "" {
		if view := root.find(fragment); view != nil && view.name == "view" {
			for _, name := range []string{"viewBox", "preserveAspectRatio"} {
				if v, ok := view.attr(name); ok {
					out[name] = v
				}
			}
		}
	}
	return out
}
