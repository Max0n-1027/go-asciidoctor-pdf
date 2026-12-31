package rubyast

// Scanner はソースコードを先頭から読み進めます (Ruby の StringScanner に相当)。
type Scanner struct {
	Src []rune
	Pos int
	// Match は直前の一致です (一致しなかった場合は nil)。
	Match *Match
	// previous は直前の一致の前の位置です。
	previous int
}

// NewScanner は text を先頭から読む Scanner を返します。
func NewScanner(text string) *Scanner { return &Scanner{Src: []rune(text)} }

func (s *Scanner) AtEnd() bool       { return s.Pos >= len(s.Src) }
func (s *Scanner) AtLineStart() bool { return s.Pos == 0 || s.Src[s.Pos-1] == '\n' }

// Rest は残りの文字列です。
func (s *Scanner) Rest() string { return string(s.Src[s.Pos:]) }

// Skip は現在位置で一致すれば読み進めます。戻り値は一致した文字数です。
func (s *Scanner) Skip(re *Regex) (size int, ok bool) {
	size, ok = s.Check(re)
	s.previous = s.Pos
	s.Pos += size
	return size, ok
}

// Check は現在位置で一致するかどうかを調べます。
func (s *Scanner) Check(re *Regex) (size int, ok bool) {
	if s.Match = re.MatchAt(s.Src[s.Pos:]); s.Match == nil {
		return 0, false
	}
	return s.Match.Len(), true
}

// ScanUntil は、次の一致の終わりまで読み進めて、その間の文字列を返します。
func (s *Scanner) ScanUntil(re *Regex) (text string, ok bool) {
	if s.Match = re.Match(s.Rest()); s.Match == nil {
		return "", false
	}
	end := s.Pos + s.Match.Start() + s.Match.Len()
	text = string(s.Src[s.Pos:end])
	s.previous, s.Pos = s.Pos, end
	return text, true
}

// Next は 1 文字読み進めます。
func (s *Scanner) Next() string {
	if s.AtEnd() {
		return ""
	}
	s.previous = s.Pos
	s.Pos++
	return string(s.Src[s.Pos-1])
}

// Unscan は直前の読み取りを取り消します。
func (s *Scanner) Unscan() { s.Pos = s.previous }
