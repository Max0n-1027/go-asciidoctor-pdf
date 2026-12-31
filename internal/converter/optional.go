package converter

// optional は未設定の状態を持つ数値です。
type optional struct {
	value float64
	set   bool
}

func some(v float64) optional { return optional{v, true} }
