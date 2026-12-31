package svg

import (
	"math"
	"strings"
	"testing"
)

func parse(t *testing.T, data string) *Source {
	t.Helper()
	src, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// 描画した結果は internal/converter の TestCompat が本家と比べる。ここでは大きさの決まり方を確かめる。
func TestSize(t *testing.T) {
	const viewBox = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100"/>`
	bounds := [2]float64{400, 600}
	for name, test := range map[string]struct {
		svg           string
		opts          Options
		width, height float64
	}{
		"viewBox だけなら領域の幅に広げる": {viewBox, Options{Bounds: bounds}, 400, 200},
		"幅の指定":  {viewBox, Options{Bounds: bounds, Width: 100}, 100, 50},
		"高さの指定": {viewBox, Options{Bounds: bounds, Height: 20}, 40, 20},
		"width と height": {`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="60"/>`,
			Options{Bounds: bounds}, 80, 60},
		"割合": {`<svg xmlns="http://www.w3.org/2000/svg" width="50%" height="60"/>`,
			Options{Bounds: bounds}, 200, 60},
	} {
		doc := parse(t, test.svg).New(test.opts)
		if math.Abs(doc.Width()-test.width) > 1e-9 || math.Abs(doc.Height()-test.height) > 1e-9 {
			t.Errorf("%s: got %gx%g, want %gx%g", name, doc.Width(), doc.Height(), test.width, test.height)
		}
	}
}

func TestResize(t *testing.T) {
	doc := parse(t, `<svg xmlns="http://www.w3.org/2000/svg" width="80" height="60"/>`).New(Options{Bounds: [2]float64{400, 600}})
	doc.ResizeWidth(40)
	if doc.Height() != 30 {
		t.Errorf("height = %g, want 30", doc.Height())
	}
	doc.ResizeHeight(120)
	if doc.Width() != 160 {
		t.Errorf("width = %g, want 160", doc.Width())
	}
}

func TestParseError(t *testing.T) {
	for _, data := range []string{"", "not a drawing", "<svg><rect></svg>"} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("Parse(%q) must fail", data)
		}
	}
	_, err := Parse([]byte("<svg><rect></svg>"))
	if err != nil && !strings.Contains(err.Error(), "rect") {
		t.Errorf("the error does not name the element: %v", err)
	}
}
