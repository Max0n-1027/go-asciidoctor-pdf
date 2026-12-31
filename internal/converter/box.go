package converter

// padBox は内側の余白を取って fn を実行します。
func (c *Converter) padBox(padding [4]float64, node *Block, fn func()) {
	if padding == ([4]float64{}) {
		fn()
		return
	}
	gutter := map[*Block]float64{}
	if node != nil {
		last := node
		if node.ContentModel == "compound" {
			last = nil
			if n := len(node.Blocks); n > 0 && node.Blocks[n-1].Context == "paragraph" {
				last = node.Blocks[n-1]
			}
		}
		if last != nil {
			gutter[last] = padding[2]
		}
	}
	c.bottomGutters = append(c.bottomGutters, gutter)
	c.moveDown(padding[0])
	c.left += padding[3]
	c.width -= padding[3] + padding[1]
	fn()
	if !c.atPageTop() {
		if c.cursor() > padding[2] {
			c.moveDown(padding[2])
		} else {
			c.advancePage()
		}
	}
	c.bottomGutters = c.bottomGutters[:len(c.bottomGutters)-1]
	c.left -= padding[3]
	c.width += padding[3] + padding[1]
}

func (c *Converter) bottomGutter(node *Block) float64 {
	if n := len(c.bottomGutters); n > 0 {
		return c.bottomGutters[n-1][node]
	}
	return 0
}

// boxOpts は囲みブロックの背景と枠線の設定です。
type boxOpts struct {
	// caption は囲みの上にキャプションを付けるブロックです。
	caption *Block
	// noBorder はテーマの枠線の設定を無視します。
	noBorder   bool
	background clr
}

// inkBox はブロックのキャプションを配置し、背景と枠線を描きます。複数ページにまたがる場合はページごとに分けて描きます。
func (c *Converter) inkBox(category string, ext *extent, o boxOpts) {
	t := c.theme
	caption := func() {
		if o.caption != nil && o.caption.HasTitle() {
			c.inkCaption(o.caption.CaptionedTitle(), captionOpts{category: category})
		}
	}
	bw := 0.0
	isArray := false
	if !o.noBorder {
		if list, ok := t.Get(category + "_border_width").([]any); ok && len(list) > 0 {
			bw, isArray = toF(list[0]), true
		} else {
			bw = t.Float(category+"_border_width", 0)
		}
	}
	bg := o.background
	if !bg.set {
		bg = c.resolveThemeColor(category+"_background_color", clr{}, clr{})
	}
	if ext == nil || bw <= 0 && !bg.set {
		caption()
		return
	}
	borderColor := c.resolveThemeColor(category+"_border_color", c.themeClr("base_border_color"), c.pageBgColor)
	radius := 0.0
	if !isArray {
		radius = t.Float(category+"_border_radius", 0) + bw
	}
	// ページをまたぐ箇所の枠線は、ページの背景色か囲みの背景色の破線で打ち消す
	gapColor, shift := c.pageBgColor, 0.0
	switch {
	case bw <= 0:
		bw = 0.5
		shift = bw * 0.5
	case borderColor.String() == c.pageBgColor.String():
		shift = bw * 0.5
	case bg.set && bg.String() != borderColor.String():
		gapColor = bg
	}
	caption()
	ext.fromPage = c.page
	c.eachPage(ext, func(top, height float64, first, last bool) {
		c.themeFillAndStroke(category, top, height, bg)
		if !first {
			c.strokeRule(gapColor, bw*1.2, "dashed", c.left+radius, top-shift, c.left+c.width-radius, top-shift)
		}
		if !last {
			y := top - height + shift
			c.strokeRule(gapColor, bw*1.2, "dashed", c.left+radius, y, c.left+c.width-radius, y)
		}
	})
}

// themeFillAndStroke は現在の幅で top から height の範囲を塗り、テーマの設定に従って枠線を引きます。
func (c *Converter) themeFillAndStroke(category string, top, height float64, bg clr) {
	t := c.theme
	border := c.resolveThemeColor(category+"_border_color", c.themeClr("base_border_color"), clr{})
	c.fillAndStroke(c.left, top, c.width, height, bg, border, t.Get(category+"_border_width"), t.Str(category+"_border_style"), t.Float(category+"_border_radius", 0))
}
