package svg

import (
	"slices"
	"strings"
)

type propID int

const (
	pAlignmentBaseline propID = iota
	pBaselineShift
	pClipPath
	pClipRule
	pColor
	pDisplay
	pDominantBaseline
	pFill
	pFillOpacity
	pFillRule
	pFontFamily
	pFontSize
	pFontStretch
	pFontStyle
	pFontVariant
	pFontWeight
	pFontKerning
	pKerning
	pLetterSpacing
	pWordSpacing
	pMarkerEnd
	pMarkerMid
	pMarkerStart
	pMask
	pOpacity
	pOverflow
	pStopColor
	pStopOpacity
	pStroke
	pStrokeDasharray
	pStrokeDashoffset
	pStrokeLinecap
	pStrokeLinejoin
	pStrokeMiterlimit
	pStrokeOpacity
	pStrokeWidth
	pTextAnchor
	pTextDecoration
	pVisibility
	pWritingMode
	numProps
)

// valueType は、キーワード以外の値の書式です。
type valueType int

const (
	tColor valueType = iota
	tColorICC
	tPaint
	tFuncIRI
	tDasharray
	tNumber
	tLength
	tPercentage
	tPositiveNumber
	tPositiveLength
	tPositivePercentage
	tTextDecoration
	tAny
)

type propConfig struct {
	name     string
	def      any
	inherit  bool
	keywords []string
	types    []valueType
}

// funcIRI は url(#id) 形式の参照です。
type funcIRI string

func words(s string) []string { return strings.Fields(s) }

var propConfigs = [numProps]propConfig{
	pAlignmentBaseline: {"alignment-baseline", "auto", false, words("auto baseline before-edge text-before-edge middle central after-edge text-after-edge ideographic alphabetic hanging mathematical"), nil},
	pBaselineShift:     {"baseline-shift", "baseline", false, words("baseline sub super"), []valueType{tLength, tPercentage}},
	pClipPath:          {"clip-path", "none", false, words("none"), []valueType{tFuncIRI}},
	pClipRule:          {"clip-rule", "nonzero", true, words("nonzero evenodd"), nil},
	pColor:             {"color", black, true, nil, []valueType{tColor}},
	pDisplay: {"display", "inline", false, words("inline none block inline-block list-item run-in compact marker flow-root flex inline-flex grid inline-grid " +
		"table inline-table table-row-group table-header-group table-footer-group table-row table-column-group table-column table-cell table-caption"), nil},
	pDominantBaseline: {"dominant-baseline", "auto", true, words("auto middle central hanging alphabetic mathematical ideographic text-before-edge text-after-edge"), nil},
	pFill:             {"fill", &paint{color: black, hasColor: true}, true, nil, []valueType{tPaint}},
	pFillOpacity:      {"fill-opacity", 1.0, true, nil, []valueType{tNumber}},
	pFillRule:         {"fill-rule", "nonzero", true, words("nonzero evenodd"), nil},
	pFontFamily:       {"font-family", "sans-serif", true, nil, []valueType{tAny}},
	pFontSize: {"font-size", nil, false, words("xx-small x-small small medium large x-large xx-large larger smaller"),
		[]valueType{tPositiveLength, tPositivePercentage}},
	// システムのフォントを使わないので、font-stretch は値を検査するだけ
	pFontStretch: {"font-stretch", "normal", true, words("ultra-condensed extra-condensed condensed semi-condensed normal " +
		"semi-expanded expanded extra-expanded ultra-expanded wider narrower"), nil},
	pFontStyle:        {"font-style", "normal", true, words("normal italic oblique"), nil},
	pFontVariant:      {"font-variant", "normal", true, words("normal small-caps"), nil},
	pFontWeight:       {"font-weight", "normal", true, words("normal bold bolder lighter 100 200 300 400 500 600 700 800 900"), nil},
	pFontKerning:      {"font-kerning", "auto", true, words("auto normal none"), nil},
	pKerning:          {"kerning", "auto", true, words("auto"), []valueType{tLength}},
	pLetterSpacing:    {"letter-spacing", "normal", true, words("normal"), []valueType{tLength}},
	pWordSpacing:      {"word-spacing", "normal", true, words("normal"), []valueType{tLength}},
	pMarkerEnd:        {"marker-end", "none", true, words("none"), []valueType{tFuncIRI}},
	pMarkerMid:        {"marker-mid", "none", true, words("none"), []valueType{tFuncIRI}},
	pMarkerStart:      {"marker-start", "none", true, words("none"), []valueType{tFuncIRI}},
	pMask:             {"mask", "none", false, words("none"), []valueType{tFuncIRI}},
	pOpacity:          {"opacity", 1.0, false, nil, []valueType{tNumber}},
	pOverflow:         {"overflow", "visible", false, words("visible hidden scroll auto"), nil},
	pStopColor:        {"stop-color", black, false, words("currentcolor"), []valueType{tColorICC}},
	pStopOpacity:      {"stop-opacity", 1.0, false, nil, []valueType{tNumber}},
	pStroke:           {"stroke", &paint{}, true, nil, []valueType{tPaint}},
	pStrokeDasharray:  {"stroke-dasharray", "none", true, words("none"), []valueType{tDasharray}},
	pStrokeDashoffset: {"stroke-dashoffset", 0.0, true, nil, []valueType{tLength, tPercentage}},
	pStrokeLinecap:    {"stroke-linecap", "butt", true, words("butt round square"), nil},
	pStrokeLinejoin:   {"stroke-linejoin", "miter", true, words("miter round bevel"), nil},
	pStrokeMiterlimit: {"stroke-miterlimit", 4.0, true, nil, []valueType{tPositiveNumber}},
	pStrokeOpacity:    {"stroke-opacity", 1.0, true, nil, []valueType{tNumber}},
	pStrokeWidth:      {"stroke-width", 1.0, true, nil, []valueType{tPositiveLength, tPositivePercentage}},
	pTextAnchor:       {"text-anchor", "start", true, words("start middle end"), nil},
	pTextDecoration:   {"text-decoration", "none", true, nil, []valueType{tTextDecoration}},
	pVisibility:       {"visibility", "visible", true, words("visible hidden collapse"), nil},
	pWritingMode:      {"writing-mode", "horizontal-tb", true, words("horizontal-tb vertical-rl vertical-lr lr-tb lr rl-tb rl tb-rl tb"), nil},
}

var propIDs = func() map[string]propID {
	m := map[string]propID{}
	for i := range propConfigs {
		m[propConfigs[i].name] = propID(i)
	}
	return m
}()

// 値があっても描画に影響しないプロパティと、影響するが未対応のプロパティ (括弧内は影響のない値)
var (
	noEffectProps = words("cursor pointer-events user-select shape-rendering text-rendering color-rendering color-interpolation-filters color-profile " +
		"enable-background line-height position solid-color solid-opacity block-progression shape-padding flood-color flood-opacity lighting-color box-sizing " +
		"will-change touch-action caret-color text-align text-indent text-decoration-color text-overflow max-width max-height min-width min-height color-scheme isolation z-index")
	noEffectPropPrefixes = words("- margin padding transition")
	unsupportedProps     = map[string][]string{
		"animation": {"none"}, "animation-name": {"none"}, "background": {"none", "transparent"}, "background-color": {"transparent"},
		"clip": {"auto"}, "color-interpolation": {"auto", "srgb"}, "direction": {"ltr"}, "filter": {"none"},
		"font-feature-settings": {"normal"}, "font-optical-sizing": {"auto"}, "font-synthesis": nil, "font-size-adjust": {"none"},
		"font-variant-alternates": {"normal"}, "font-variant-caps": {"normal"}, "font-variant-east-asian": {"normal"},
		"font-variant-ligatures": {"normal"}, "font-variant-numeric": {"normal"}, "font-variant-position": {"normal"}, "font-variation-settings": {"normal"},
		"glyph-orientation-horizontal": {"0", "0deg"}, "glyph-orientation-vertical": {"auto"}, "height": {"auto"},
		"image-rendering": {"auto", "optimizequality"}, "inline-size": {"auto", "0", "0px"}, "mask-type": {"luminance"}, "mix-blend-mode": {"normal"},
		"paint-order": {"normal", "fill", "fill stroke", "fill stroke markers"}, "shape-inside": {"none"}, "outline": {"none", "0"},
		"overflow-x": {"hidden"}, "overflow-y": {"hidden"}, "shape-margin": {"0", "0px"}, "text-decoration-line": {"none"}, "text-decoration-style": {"solid"},
		"text-orientation": {"mixed"}, "text-shadow": {"none"}, "text-transform": {"none"}, "transform": {"none"}, "transform-box": nil, "transform-origin": nil,
		"unicode-bidi": {"normal"}, "vector-effect": {"none"}, "vertical-align": {"baseline"}, "white-space": {"normal", "nowrap"}, "width": {"auto"},
		"x": nil, "y": nil, "r": nil, "rx": {"auto"}, "ry": {"auto"}, "cx": nil, "cy": nil, "d": nil,
	}
	otherPresentationAttrs = words("clip color-interpolation color-interpolation-filters color-profile color-rendering cursor direction " +
		"enable-background filter flood-color flood-opacity font-size-adjust glyph-orientation-horizontal " +
		"glyph-orientation-vertical image-rendering lighting-color mask-type paint-order pointer-events shape-rendering " +
		"text-overflow text-rendering transform-origin unicode-bidi vector-effect white-space font marker")
)

func isPresentationAttr(name string) bool {
	_, ok := propIDs[name]
	return ok || slices.Contains(otherPresentationAttrs, name)
}

// propIssue は対応していないプロパティの種類 ("Unknown" / "Unsupported") を返します。問題がなければ空文字列です。
func propIssue(name, value string) string {
	if slices.Contains(noEffectProps, name) {
		return ""
	}
	for _, p := range noEffectPropPrefixes {
		if strings.HasPrefix(name, p) {
			return ""
		}
	}
	harmless, known := unsupportedProps[name]
	if !known {
		return "Unknown"
	}
	value = strings.Join(strings.Fields(strings.ToLower(value)), " ")
	if value == "inherit" || slices.Contains(harmless, value) {
		return ""
	}
	return "Unsupported"
}

// props はプロパティの値の集合です (nil は指定なし、"inherit" は継承)。
type props struct {
	v         [numProps]any
	important [numProps]bool
	fontSize  float64 // 計算後のフォントサイズ
}

func defaultProps() props {
	p := props{fontSize: em}
	for i := range propConfigs {
		p.v[i] = propConfigs[i].def
	}
	return p
}

func (p *props) str(id propID) string { s, _ := p.v[id].(string); return s }

func (p *props) num(id propID) float64 { f, _ := p.v[id].(float64); return f }

type setResult int

const (
	setOK setResult = iota
	setInvalid
	setUnknown
)

func (p *props) set(name, value string, important bool) setResult {
	name = strings.ToLower(name)
	switch name {
	case "font":
		return p.setFont(value, important)
	case "marker":
		for _, id := range []propID{pMarkerStart, pMarkerMid, pMarkerEnd} {
			if r := p.set(propConfigs[id].name, value, important); r != setOK {
				return r
			}
		}
		return setOK
	}
	id, ok := propIDs[name]
	if !ok {
		return setUnknown
	}
	v := parseProp(id, strings.TrimSpace(value))
	if v == nil {
		return setInvalid
	}
	if important || !p.important[id] {
		p.important[id] = p.important[id] || important
		p.v[id] = v
	}
	return setOK
}

func (p *props) setFont(value string, important bool) setResult {
	setAll := func(style, variant, weight, size, family string) {
		p.set("font-style", style, important)
		p.set("font-variant", variant, important)
		p.set("font-weight", weight, important)
		p.set("font-size", size, important)
		p.set("font-family", family, important)
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit":
		setAll("inherit", "inherit", "inherit", "inherit", "inherit")
		return setOK
	case "caption", "icon", "menu", "message-box", "small-caption", "status-bar":
		setAll("normal", "normal", "normal", "medium", "sans-serif")
		return setOK
	}
	values := splitFontShorthand(value)
	if len(values) < 2 {
		return setInvalid
	}
	family := values[len(values)-1]
	size, _, _ := strings.Cut(values[len(values)-2], "/")
	style, variant, weight := "normal", "normal", "normal"
	for _, kw := range values[:len(values)-2] {
		kw = strings.ToLower(kw)
		switch {
		case slices.Contains(propConfigs[pFontWeight].keywords, kw):
			weight = kw
		case slices.Contains(propConfigs[pFontVariant].keywords, kw):
			variant = kw
		case slices.Contains(propConfigs[pFontStyle].keywords, kw):
			style = kw
		default:
			return setInvalid
		}
	}
	if p.set("font-size", size, important) != setOK {
		return setInvalid
	}
	setAll(style, variant, weight, size, family)
	return setOK
}

func parseProp(id propID, value string) any {
	config := &propConfigs[id]
	keyword := strings.ToLower(value)
	if keyword == "inherit" || keyword == "currentcolor" && id == pColor {
		return "inherit"
	}
	if slices.Contains(config.keywords, keyword) {
		return keyword
	}
	for _, t := range config.types {
		if v := parseTyped(t, value, keyword); v != nil {
			return v
		}
	}
	return nil
}

// parseTyped は t の書式に従って値を解析します (keyword は小文字にした値)。書式に合わなければ nil を返します。
func parseTyped(t valueType, value, keyword string) any {
	switch t {
	case tColor, tColorICC:
		values := parseCSSValues(value)
		if t == tColorICC && len(values) == 2 && values[1].fn == "icc-color" {
			values = values[:1]
		}
		if len(values) == 1 {
			if c, ok := parseColor(values[0]); ok {
				return c
			}
		}
	case tPaint:
		if p := parsePaint(value); p != nil {
			return p
		}
	case tFuncIRI:
		if values := parseCSSValues(value); len(values) == 1 && values[0].fn == "url" && len(values[0].args) == 1 {
			return funcIRI(strings.TrimSpace(values[0].args[0]))
		}
	case tDasharray:
		if dashes := parseDasharray(value); len(dashes) > 0 {
			return dashes
		}
	case tNumber, tPositiveNumber:
		if v, ok := parseNumber(value); ok && (t == tNumber || v >= 1) {
			return v
		}
	case tLength, tPositiveLength:
		if l, ok := parseLength(value); ok && (t == tLength || l.v >= 0) {
			return l
		}
	case tPercentage, tPositivePercentage:
		if p, ok := parsePercentage(value); ok && (t == tPercentage || p >= 0) {
			return p
		}
	case tTextDecoration:
		if decoration := parseTextDecoration(keyword); decoration != "" {
			return decoration
		}
	case tAny:
		return value
	}
	return nil
}

// parseDasharray は破線の長さの並びを、length か percentage の並びにします。
func parseDasharray(value string) (dashes []any) {
	for _, item := range splitList(value) {
		if l, ok := parseLength(item); ok && l.v >= 0 {
			dashes = append(dashes, l)
		} else if p, ok := parsePercentage(item); ok && p >= 0 {
			dashes = append(dashes, p)
		} else {
			return nil
		}
	}
	return dashes
}

// parseTextDecoration は文字の装飾の種類を、重複のない一定の順序に揃えます。未知の種類があれば空文字列を返します。
func parseTextDecoration(value string) string {
	var lines []string
	for _, line := range strings.Fields(value) {
		switch line {
		case "blink":
		case "none", "underline", "overline", "line-through":
			lines = append(lines, line)
		default:
			return ""
		}
	}
	if len(lines) == 0 || slices.Contains(lines, "none") {
		return "none"
	}
	slices.Sort(lines)
	return strings.Join(slices.Compact(lines), " ")
}

// compute は親から引き継いだ値 (p) に、要素で指定された値 other を適用します。
func (p *props) compute(other *props) {
	parentWeight := p.str(pFontWeight)
	for i := range propConfigs {
		if v := other.v[i]; v != nil && v != "inherit" {
			p.v[i] = v
		} else if v == nil && !propConfigs[i].inherit {
			p.v[i] = propConfigs[i].def
		}
	}
	p.v[pFontWeight] = computeFontWeight(p.str(pFontWeight), parentWeight)
	p.fontSize = computeFontSize(p.v[pFontSize], p.fontSize)
}

// computeFontWeight は、親の太さ parent をもとに bolder と lighter を数値にします。
func computeFontWeight(weight, parent string) string {
	switch parent {
	case "normal", "":
		parent = "400"
	case "bold":
		parent = "700"
	}
	switch {
	case weight == "bolder" && parent < "400":
		return "400"
	case weight == "bolder" && parent < "600":
		return "700"
	case weight == "bolder":
		return "900"
	case weight == "lighter" && parent >= "800":
		return "700"
	case weight == "lighter" && parent >= "600":
		return "400"
	case weight == "lighter":
		return "100"
	}
	return weight
}

// computeFontSize は、親の大きさ parent をもとに font-size の値を計算します。
func computeFontSize(size any, parent float64) float64 {
	switch size := size.(type) {
	case length:
		return size.pixels(parent)
	case percentage:
		return parent * (float64(size) / 100)
	case string:
		switch size {
		case "larger":
			return parent + 4
		case "smaller":
			return parent - 4
		}
		if i := slices.Index(words("xx-small x-small small medium large x-large xx-large"), size); i >= 0 {
			return em / 4 * float64(i+1)
		}
	}
	return parent
}
