package svg

// state は親要素から引き継ぐ描画状態です。
type state struct {
	preserveSpace        bool
	opacity              float64
	lastFill, lastStroke float64
	strokeWidth          float64
	props                props
	viewport             *sizing
	insideUse            bool
	useChain             []*node
	imageURLs            []string
	depth                int
	insideClip           bool
	anchor               string
}

func newState() state {
	return state{strokeWidth: 1, opacity: 1, lastFill: 1, lastStroke: 1, props: defaultProps()}
}

type kind int

func tagKind(name string) kind {
	if k, ok := tagKinds[name]; ok {
		return k
	}
	return kindUnknown
}

// box は要素の外接矩形 (左、上、右、下。PDF の座標系) です。
type box struct{ left, top, right, bottom float64 }

func (b box) width() float64 { return b.right - b.left }

func (b box) height() float64 { return b.top - b.bottom }
