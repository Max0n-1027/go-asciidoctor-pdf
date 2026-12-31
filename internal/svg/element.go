package svg

import (
	"errors"
	"slices"
	"strings"
)

const (
	kindRoot kind = iota
	kindContainer
	kindAnchor
	kindClipPath
	kindSwitch
	kindViewport
	kindText
	kindTextComponent
	kindTextPath
	kindLine
	kindPolyline
	kindPolygon
	kindCircle
	kindEllipse
	kindRect
	kindPath
	kindUse
	kindImage
	kindGradient
	kindPattern
	kindMarker
	kindMask
	kindStop
	kindIgnored
	kindUnsupported
	kindUnknown
)

var tagKinds = map[string]kind{
	"g": kindContainer, "symbol": kindContainer, "defs": kindContainer, "a": kindAnchor, "clipPath": kindClipPath, "switch": kindSwitch,
	"svg": kindViewport, "text": kindText, "line": kindLine, "polyline": kindPolyline, "polygon": kindPolygon, "circle": kindCircle,
	"ellipse": kindEllipse, "rect": kindRect, "path": kindPath, "use": kindUse, "image": kindImage,
	"linearGradient": kindGradient, "radialGradient": kindGradient, "pattern": kindPattern, "marker": kindMarker, "mask": kindMask,
	"style": kindIgnored, "title": kindIgnored, "desc": kindIgnored, "metadata": kindIgnored, "altGlyphDef": kindIgnored,
	"color-profile": kindIgnored, "cursor": kindIgnored, "font-face": kindIgnored, "filter": kindIgnored, "view": kindIgnored,
	"foreignObject": kindUnsupported, "font": kindUnsupported,
}

// reportedByParent は、子要素を処理しない図形の中にあっても警告する未対応の要素です。
var reportedByParent = words("animate animateColor animateMotion animateTransform set script")

var (
	unitsValues = words("userSpaceOnUse objectBoundingBox")
	attrTypes   = func() map[string]any {
		m := map[string]any{
			"dx": "length_list", "dy": "length_list", "rotate": "number_list", "offset": "number_or_percentage", "viewBox": "view_box",
			"preserveAspectRatio": "preserve_aspect_ratio", "orient": "orient", "markerUnits": words("strokeWidth userSpaceOnUse"),
			"spreadMethod": words("pad reflect repeat"), "lengthAdjust": words("spacing spacingAndGlyphs"),
		}
		for _, name := range words("x y width height x1 y1 x2 y2 cx cy r rx ry fx fy fr refX refY markerWidth markerHeight textLength startOffset") {
			m[name] = "length"
		}
		for _, name := range words("gradientUnits patternUnits patternContentUnits clipPathUnits maskUnits maskContentUnits") {
			m[name] = unitsValues
		}
		return m
	}()
	globalAttrs      = words("id class style")
	conditionalAttrs = words("requiredFeatures requiredExtensions systemLanguage")
	conditionalTags  = words("a altGlyph circle clipPath defs ellipse foreignObject g image line mask path pattern polygon polyline rect svg switch text textPath tref tspan use")
	noEffectAttrs    = words("version baseProfile lang role tabindex focusable autofocus nonce target contentScriptType contentStyleType zoomAndPan " +
		"externalResourcesRequired crossorigin decoding rel download hreflang type referrerpolicy ping")
	noEffectAttrPrefixes = words("xmlns data- aria- on")
	unsupportedAttrs     = map[string][]string{
		"path": {"pathLength"}, "rect": {"pathLength"}, "circle": {"pathLength"}, "ellipse": {"pathLength"}, "line": {"pathLength"},
		"polyline": {"pathLength"}, "polygon": {"pathLength"}, "symbol": {"refX", "refY"}, "textPath": {"method", "spacing", "side", "path"},
	}
	unsupportedAttrDefaults = map[string]string{"method": "align", "spacing": "exact", "side": "left"}
	supportedFeatures       = words("SVG SVG-static CoreAttribute Structure BasicStructure ConditionalProcessing Image Style Shape Text BasicText PaintAttribute " +
		"BasicPaintAttribute OpacityAttribute BasicGraphicsAttribute Marker Gradient Pattern Clip BasicClip Mask Hyperlinking XlinkAttribute")
)

// errSkip は警告せずに要素を飛ばすことを示します。それ以外のエラーは警告になります。
var errSkip = errors.New("skip")

// element は処理中の SVG 要素です。
type element struct {
	d      *Document
	src    *node
	kind   kind
	parent *callList
	base   *callList
	cur    *callList
	st     state
	attrs  map[string]string
	own    props // 要素に直接指定されたプロパティ

	bbox     *box
	commands []pathCommand
	angles   []float64
	draw     func() // 図形の命令を追加する
	// 種類ごとの追加情報
	overrides map[string]string // <use> で指定された大きさ (viewport)
	view      *sizing
	pos       [2]float64
	use       *useTarget
	gradient  *gradient
	template  *element // href で参照する、同じ種類のグラデーションやパターン
	text      *textComponent
	outer     *state // text 要素の外側の状態
	expanding bool
	quiet     bool // 警告を出さない
}

func newElement(d *Document, src *node, parent *callList, st state, k kind) *element {
	e := &element{d: d, src: src, kind: k, parent: parent, st: st, attrs: map[string]string{}, base: &callList{}}
	e.cur = e.base
	if src != nil && !st.insideUse && !(k == kindTextComponent && src.name == "text") {
		if id := strings.TrimSpace(src.attrOr("id", "")); id != "" {
			d.byID[id] = e
		}
	}
	return e
}

func (e *element) name() string {
	if e.src == nil {
		return "???"
	}
	return e.src.name
}

func (e *element) cp() *props { return &e.st.props }

func (e *element) container() bool {
	switch e.kind {
	case kindRoot, kindContainer, kindAnchor, kindClipPath, kindSwitch, kindViewport, kindUse, kindPattern, kindMarker, kindMask:
		return true
	}
	return false
}

func (e *element) process() {
	switch e.kind {
	case kindIgnored:
		return
	case kindUnsupported:
		e.d.issue("Unsupported tag '" + e.name() + "'; ignoring")
		return
	}
	if e.kind == kindText {
		outer := e.st
		e.outer = &outer
	}
	if e.st.depth++; e.st.depth > maxDepth {
		e.d.issue("elements are nested too deeply")
		return
	}
	for _, c := range e.src.svgElements() {
		if slices.Contains(reportedByParent, c.name) {
			e.d.issue("Unsupported tag '" + c.name + "'; ignoring")
		}
	}
	e.extract()
	if !passesConditions(e.src) {
		e.hide()
	}
	if e.kind != kindStop {
		e.parseAndApply()
	}
}

func (e *element) parseAndApply() {
	if err := e.run(); err != nil && err != errSkip {
		e.d.issue(err.Error())
	}
}

func (e *element) run() error {
	switch e.attrs["xml:space"] {
	case "preserve":
		e.st.preserveSpace = true
	case "default":
		e.st.preserveSpace = false
	}
	if err := e.parse(); err != nil {
		return err
	}
	if err := e.applyStandard(); err != nil {
		return err
	}
	if err := e.apply(); err != nil {
		return err
	}
	if e.kind == kindText || e.kind == kindTextComponent || e.kind == kindTextPath {
		if e.kind == kindText && !e.hidden() {
			e.parent.add(&call{op: "text", data: e.text})
		}
		return nil
	}
	if e.st.anchor != "" && e.bbox != nil {
		e.add(&call{op: "link", args: []float64{e.bbox.left, e.bbox.top, e.bbox.right, e.bbox.bottom}, data: e.st.anchor})
	}
	if e.container() {
		if err := e.processChildren(); err != nil {
			return err
		}
	}
	if !e.hidden() {
		e.parent.items = append(e.parent.items, e.base.items...)
	}
	return nil
}

func (e *element) hidden() bool { return e.cp().str(pDisplay) == "none" }

func (e *element) hide() {
	e.own.v[pDisplay] = "none"
	e.cp().v[pDisplay] = "none"
}

// add は命令を追加し、enter は追加した命令の内側に移ります。
func (e *element) add(c *call) { e.cur.add(c) }

func (e *element) op(op string, args ...float64) { e.add(&call{op: op, args: args}) }

func (e *element) enter(c *call) {
	e.cur.add(c)
	e.cur = &c.children
}

func (e *element) processChildren() error {
	if e.src == nil {
		return nil
	}
	children := e.src.svgElements()
	switch e.kind {
	case kindUse:
		e.op("save")
		child := newElement(e.d, e.use.src, e.cur, e.st, e.use.kind)
		if e.use.kind == kindViewport {
			child.overrides = map[string]string{}
			for _, name := range []string{"width", "height"} {
				if v, ok := e.attrs[name]; ok {
					child.overrides[name] = v
				}
			}
		}
		child.process()
		e.op("restore")
		return nil
	case kindSwitch:
		for _, c := range children {
			if k, ok := tagKinds[c.name]; ok && passesConditions(c) {
				e.op("save")
				newElement(e.d, c, e.cur, e.st, k).process()
				e.op("restore")
				break
			}
		}
		return nil
	}
	for _, c := range children {
		if k, ok := tagKinds[c.name]; ok {
			e.op("save")
			newElement(e.d, c, e.cur, e.st, k).process()
			e.op("restore")
		} else if !slices.Contains(reportedByParent, c.name) {
			e.d.issue("Unknown tag '" + c.name + "'; ignoring")
		}
	}
	return nil
}

func passesConditions(n *node) bool {
	if n == nil || !slices.Contains(conditionalTags, n.name) {
		return true
	}
	if v, ok := n.attr("requiredFeatures"); ok {
		features := strings.Fields(v)
		if len(features) == 0 {
			return false
		}
		for _, f := range features {
			name, ok := strings.CutPrefix(f, "http://www.w3.org/TR/SVG11/feature#")
			if !ok || !slices.Contains(supportedFeatures, name) {
				return false
			}
		}
	}
	if _, ok := n.attr("requiredExtensions"); ok {
		return false
	}
	if v, ok := n.attr("systemLanguage"); ok {
		for _, lang := range strings.Split(v, ",") {
			if lang = strings.ToLower(strings.TrimSpace(lang)); lang == "en" || strings.HasPrefix(lang, "en-") {
				return true
			}
		}
		return false
	}
	return true
}

// extract は属性とプロパティを読み取り、対応していない指定を警告します。
func (e *element) extract() {
	if slices.Contains(words("svg symbol image marker pattern foreignObject"), e.src.name) {
		e.own.set("overflow", "hidden", false)
	}
	for _, a := range e.src.attrs {
		if isPresentationAttr(a.name) {
			e.setProp(a.name, a.value, false)
			continue
		}
		e.attrs[a.name] = a.value
		if issue := e.attrIssue(a.name, a.value); issue != "" {
			e.sourceIssue(issue + " attribute '" + a.name + "' on <" + e.name() + ">")
		} else if typ := e.attrType(a.name); typ != nil && !validAttr(typ, a.value) {
			e.sourceIssue("Invalid value '" + strings.TrimSpace(a.value) + "' for attribute '" + a.name + "' on <" + e.name() + ">")
		}
	}
	decls := append(slices.Clone(e.d.styles[e.src]), parseDeclarations(e.src.attrOr("style", ""))...)
	for _, decl := range decls {
		e.setProp(decl.name, decl.value, decl.important)
	}
	e.cp().compute(&e.own)
}

// sourceIssue は属性の書き方についての警告です。text 要素では内側の部品が同じ警告を出すため省きます。
func (e *element) sourceIssue(msg string) {
	if e.kind != kindText && !e.quiet {
		e.d.issue(msg)
	}
}

func (e *element) setProp(name, value string, important bool) {
	switch e.own.set(name, value, important) {
	case setUnknown:
		if issue := propIssue(name, value); issue != "" {
			e.sourceIssue(issue + " property '" + name + "' on <" + e.name() + ">")
		}
	case setInvalid:
		e.sourceIssue("Invalid value '" + strings.TrimSpace(value) + "' for property '" + name + "' on <" + e.name() + ">")
	}
}
