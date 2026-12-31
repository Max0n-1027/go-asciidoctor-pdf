package svg

import (
	"errors"
	"slices"
	"strings"
)

// supportedAttrs は要素ごとに対応している属性です (表示属性を除く)。
var supportedAttrs = func() map[string][]string {
	m := map[string][]string{}
	for _, line := range strings.Split(`svg x y width height viewBox preserveAspectRatio transform
symbol x y width height viewBox preserveAspectRatio
g transform
defs transform
a href transform
switch transform
clipPath clipPathUnits transform
mask x y width height maskUnits maskContentUnits
marker markerWidth markerHeight markerUnits orient refX refY viewBox preserveAspectRatio
pattern x y width height patternUnits patternContentUnits patternTransform viewBox preserveAspectRatio href
linearGradient x1 y1 x2 y2 gradientUnits gradientTransform spreadMethod href
radialGradient cx cy r fx fy fr gradientUnits gradientTransform spreadMethod href
stop offset
text x y dx dy rotate textLength lengthAdjust transform
tspan x y dx dy rotate textLength lengthAdjust
tref x y dx dy rotate textLength lengthAdjust href
textPath startOffset textLength lengthAdjust href
line x1 y1 x2 y2 transform
polyline points transform
polygon points transform
circle cx cy r transform
ellipse cx cy rx ry transform
rect x y width height rx ry transform
path d transform
use x y width height href transform
image x y width height preserveAspectRatio href transform`, "\n") {
		fields := strings.Fields(line)
		m[fields[0]] = fields[1:]
	}
	return m
}()

func (e *element) attrIssue(name, value string) string {
	supported, ok := supportedAttrs[e.name()]
	if !ok || slices.Contains(supported, name) || slices.Contains(globalAttrs, name) || slices.Contains(noEffectAttrs, name) || strings.Contains(name, ":") ||
		slices.Contains(conditionalAttrs, name) && slices.Contains(conditionalTags, e.name()) {
		return ""
	}
	for _, p := range noEffectAttrPrefixes {
		if strings.HasPrefix(name, p) {
			return ""
		}
	}
	if slices.Contains(unsupportedAttrs[e.name()], name) {
		if def, ok := unsupportedAttrDefaults[name]; ok && def == strings.TrimSpace(value) {
			return ""
		}
		return "Unsupported"
	}
	return "Unknown"
}

func (e *element) attrType(name string) any {
	if !slices.Contains(supportedAttrs[e.name()], name) {
		return nil
	}
	if (name == "x" || name == "y") && slices.Contains([]string{"text", "tspan", "tref"}, e.name()) {
		return "length_list"
	}
	return attrTypes[name]
}

func (e *element) attrOr(name, def string) string {
	if v, ok := e.attrs[name]; ok {
		return v
	}
	return def
}

func (e *element) href() (string, bool) {
	if v, ok := e.attrs["xlink:href"]; ok {
		return v, true
	}
	v, ok := e.attrs["href"]
	return v, ok
}

func (e *element) require(names ...string) error {
	var missing []string
	for _, name := range names {
		if _, ok := e.attrs[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return errors.New("Must have attributes " + strings.Join(missing, ", ") + " on tag " + e.name() + "; skipping tag")
	}
	return nil
}

func (e *element) requirePositive(values ...float64) error {
	for _, v := range values {
		if v < 0 {
			return errors.New("Invalid attributes on tag " + e.name() + "; skipping tag")
		}
	}
	if slices.Contains(values, 0) {
		return errSkip
	}
	return nil
}

// 長さの換算 (y は PDF の座標系に合わせて上下を反転する)
func (e *element) px(value any, axis float64) float64 { return toPixels(value, axis, e.cp().fontSize) }

func (e *element) xLen(value any) float64 { return e.px(value, e.st.viewport.viewWidth) }

func (e *element) yLen(value any) float64 { return e.px(value, e.st.viewport.viewHeight) }

func (e *element) dLen(value any) float64 { return e.px(value, e.st.viewport.diagonal) }

func (e *element) yPos(value any) float64 { return e.d.size.outHeight - e.yLen(value) }
