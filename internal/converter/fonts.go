// Package converter は AsciiDoc 文書を PDF に変換します。
// Asciidoctor PDF の Converter (converter.rb) と同じレイアウト規則に従うことを目指しています。
package converter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/data"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

type fontKey struct{ family, style string }

// fontSet はテーマのフォントカタログに従ってフォントを読み込みます。
type fontSet struct {
	register func(*pdf.Font)
	// files はカタログのフォントの実体です (同じファイルは 1 度だけ解析する)
	files  map[string]map[string]string
	parsed map[string]*pdf.Font
	loaded map[fontKey]*pdf.Font
	dirs   []string
}

// builtinFamilies は標準 14 フォントのうち、スタイルを切り替えられるファミリーです。
var builtinFamilies = map[string]map[string]string{
	"Courier":     {"normal": "Courier", "bold": "Courier-Bold", "italic": "Courier-Oblique", "bold_italic": "Courier-BoldOblique"},
	"Helvetica":   {"normal": "Helvetica", "bold": "Helvetica-Bold", "italic": "Helvetica-Oblique", "bold_italic": "Helvetica-BoldOblique"},
	"Times-Roman": {"normal": "Times-Roman", "bold": "Times-Bold", "italic": "Times-Italic", "bold_italic": "Times-BoldItalic"},
}

// newFontSet はカタログのフォントをフォントディレクトリから探します。見つからないフォントがあれば変換を中止します。
func newFontSet(catalog theme.FontCatalog, fontsDir string, register func(*pdf.Font)) *fontSet {
	fs := &fontSet{register: register, files: map[string]map[string]string{}, parsed: map[string]*pdf.Font{}, loaded: map[fontKey]*pdf.Font{}}
	separators := strings.NewReplacer(";", "\x00", ",", "\x00")
	names := strings.Split(separators.Replace(fontsDir), "\x00")
	for _, dir := range names {
		if dir == "" {
			dir = data.FontsDirToken
		}
		fs.dirs = append(fs.dirs, dir)
	}
	for family, styles := range catalog {
		fs.files[family] = map[string]string{}
		for style, path := range styles {
			found, ok := fs.locate(path)
			if !ok {
				msg := path + " not found"
				if !filepath.IsAbs(path) {
					msg += " in " + strings.Join(names, " or ")
				}
				panic(fatalError{"No such file or directory - " + msg})
			}
			fs.files[family][style] = found
		}
	}
	return fs
}

// locate はフォントファイルの場所を返します。
func (fs *fontSet) locate(path string) (string, bool) {
	exists := func(p string) bool {
		if name, bundled := bundledFont(p); bundled {
			_, ok := data.Font(name)
			return ok
		}
		f, err := os.Open(p)
		if err != nil {
			return false
		}
		f.Close()
		return true
	}
	if _, bundled := bundledFont(path); bundled || filepath.IsAbs(path) {
		return path, exists(path)
	}
	for _, dir := range fs.dirs {
		if p := filepath.Join(dir, path); exists(p) {
			return p, true
		}
	}
	return "", false
}

// bundledFont は同梱フォントのディレクトリを指すパスからファイル名を取り出します。
func bundledFont(path string) (string, bool) {
	name, ok := strings.CutPrefix(path, data.FontsDirToken)
	return strings.TrimLeft(filepath.ToSlash(name), "/"), ok
}

// get はファミリーとスタイル (normal / bold / italic / bold_italic) からフォントを返します。
func (fs *fontSet) get(family, style string) *pdf.Font {
	key := fontKey{family, style}
	if f, ok := fs.loaded[key]; ok {
		return f
	}
	f := fs.load(family, style)
	fs.loaded[key] = f
	return f
}

func (fs *fontSet) load(family, style string) *pdf.Font {
	if styles, ok := fs.files[family]; ok {
		path, ok := styles[style]
		if !ok {
			panic(unknownFont(family, style))
		}
		return fs.parse(path, func() ([]byte, error) {
			if name, bundled := bundledFont(path); bundled {
				raw, _ := data.Font(name)
				return raw, nil
			}
			return os.ReadFile(path)
		})
	}
	if _, isIcon := data.IconFonts[family]; isIcon {
		// アイコンフォントはスタイルに関係なく同じフォントを使う
		return fs.parse("icon:"+family, func() ([]byte, error) {
			raw, _ := data.IconFont(family)
			return raw, nil
		})
	}
	name := family
	if styles, ok := builtinFamilies[family]; ok {
		name = styles[style]
	}
	if !pdf.IsBuiltinFont(name) {
		panic(unknownFont(family, style))
	}
	if f, ok := fs.parsed[name]; ok {
		return f
	}
	raw, _ := data.Font("afm/" + name + ".afm")
	f := pdf.ParseAFM(raw)
	fs.register(f)
	fs.parsed[name] = f
	return f
}

func (fs *fontSet) parse(id string, read func() ([]byte, error)) *pdf.Font {
	if f, ok := fs.parsed[id]; ok {
		return f
	}
	raw, err := read()
	if err != nil {
		panic(fatalError{err.Error()})
	}
	f, err := pdf.ParseFont(raw)
	if err != nil {
		panic(fatalError{fmt.Sprintf("could not parse font %s: %v", id, err)})
	}
	fs.register(f)
	fs.parsed[id] = f
	return f
}

func unknownFont(family, style string) fatalError {
	return fatalError{fmt.Sprintf("%s (%s) is not a known font.", family, style)}
}

// styleName は太字・斜体の組み合わせからスタイル名を返します。
func styleName(bold, italic bool) string {
	switch {
	case bold && italic:
		return "bold_italic"
	case bold:
		return "bold"
	case italic:
		return "italic"
	}
	return "normal"
}

// フォントメトリクス (Prawn::Font と同じ定義。1/1000 em 単位の整数に切り捨ててから拡大する)
func ascender(f *pdf.Font, size float64) float64 {
	return float64(f.Scaled1000(f.Ascent)) / 1000 * size
}

func descender(f *pdf.Font, size float64) float64 {
	return -float64(f.Scaled1000(f.Descent)) / 1000 * size
}

func lineGap(f *pdf.Font, size float64) float64 {
	return float64(f.Scaled1000(f.LineGap)) / 1000 * size
}

func fontHeight(f *pdf.Font, size float64) float64 {
	return float64(f.Scaled1000(f.Ascent)-f.Scaled1000(f.Descent)+f.Scaled1000(f.LineGap)) / 1000 * size
}
