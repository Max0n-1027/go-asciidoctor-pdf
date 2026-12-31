package converter

// frag は書式付きテキストの断片です (Prawn の formatted text fragment に相当)。
type frag struct {
	text string
	// family は断片に指定されたフォントファミリー (空なら文書の現在のフォント)
	family       string
	bold, italic bool
	sup, sub     bool
	decoration
	// size は絶対指定、sizeRel は em / rem / % による相対指定のフォントサイズ
	size         float64
	sizeRel      string
	color        clr
	link, anchor string
	box
	// width は断片の幅の指定、align はその中での文字の配置
	width, align string
	// singleToken は折り返しを禁止し、wj は直前の単語との間での改行を禁止する
	singleToken, wj bool
	preserveSpace   bool
	transform       string
	image           *inlineImage
	// name は移動先として登録する名前、destType はその種類
	name, destType string
	// hyphenated は途中のソフトハイフンを表示しない断片であることを示す
	hyphenated bool
	// linenum は行番号、highlight は強調する行の印であることを示す
	linenum, highlight bool
	// lineBg は背景を行の高さいっぱいに塗り、extend はさらに右端まで広げる
	lineBg, extend bool
	lineGap        float64
	// pos には描画した位置を書き込む
	pos *fragPos
}

// decoration は下線または取り消し線の書式です。色や太さがなければ、文字の色とテーマの既定の太さを使います。
type decoration struct {
	underline, strike bool
	lineColor         clr
	lineWidth         optional
}

func (d decoration) active() bool { return d.underline || d.strike }

// textDecoration はテーマのカテゴリーに設定された文字飾りを返します。get はカテゴリーのキーの値を返す関数です。
func textDecoration(get func(suffix string) any) (d decoration) {
	switch get("_text_decoration") {
	case "underline":
		d.underline = true
	case "line-through":
		d.strike = true
	default:
		return
	}
	d.lineColor = toClr(get("_text_decoration_color"))
	if width, ok := get("_text_decoration_width").(float64); ok {
		d.lineWidth = some(width)
	}
	return
}

// box は断片の背景と枠線の書式です。
type box struct {
	bg, borderColor clr
	borderWidth     optional
	borderRadius    float64
	// borderOffset は、文字から枠線までの距離です。
	borderOffset optional
}

// bordered は断片を枠線で囲むかどうかを返します。太さが 0 でも、最も細い線で囲みます。
func (b *box) bordered() bool { return b.borderColor.set && b.borderWidth.set }

// boxed は断片に背景か枠線があるかどうかを返します。
func (b *box) boxed() bool { return b.bg.set || b.bordered() }

// inlineImage は文中の画像です。
type inlineImage struct {
	path, format, width, fit string
	*sizedImage
	// asc と desc は画像に合わせて広げた行の寸法 (enlarged のときだけ有効)
	asc, desc float64
	// placed は寸法が決まったこと、fullHeight は枠の高さいっぱいに縮小したことを示す
	placed, enlarged, fullHeight bool
}
