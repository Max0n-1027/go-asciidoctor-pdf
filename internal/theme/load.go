package theme

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/data"
)

// loader はテーマのファイルを読み込み、継承と変数を解決します。
type loader struct {
	warn func(string)
	// vars は読み込み済みの値です。整数 (int) と小数 (float64) を区別します。
	vars map[string]any
	// loaded は読み込み済みのファイルです。
	loaded map[string]bool
}

// Load はテーマを読み込みます。name が空なら既定のテーマを読み込みます。
func Load(name, dir string, warn func(string)) (*Theme, error) {
	if warn == nil {
		warn = func(string) {}
	}
	l := &loader{warn: warn, vars: map[string]any{"base_font_size": 12}, loaded: map[string]bool{}}
	path, themeDir := resolveFile(name, dir)
	if path == filepath.Join(BundledDir, "base-theme.yml") {
		l.vars = map[string]any{}
		if err := l.base(); err != nil {
			return nil, err
		}
		return l.theme(themeDir), nil
	}
	if err := l.file(path, themeDir); err != nil {
		return nil, err
	}
	t := l.theme(themeDir)
	if filepath.Dir(path) != BundledDir {
		t.setDefaults()
	}
	return t, nil
}

// theme は読み込んだ値からテーマを作ります。
func (l *loader) theme(dir string) *Theme {
	t := &Theme{table: make(map[string]any, len(l.vars)), Dir: dir, Warn: l.warn}
	for key, value := range l.vars {
		t.table[key] = export(value)
	}
	return t
}

// export は値を、テーマを使う側に見せる型にします。数値はすべて float64 です。
func export(v any) any {
	switch x := v.(type) {
	case int:
		return float64(x)
	case cmyk:
		return []float64(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = export(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, value := range x {
			out[key] = export(value)
		}
		return out
	case *mapping:
		return export(x.values)
	}
	return v
}

// setDefaults は、利用者のテーマにない基本の値を補います。
func (t *Theme) setDefaults() {
	t.SetDefault("base_text_align", "left")
	t.SetDefault("base_line_height", 1.0)
	t.SetDefault("base_font_color", "000000")
	codespan := t.StrOr("codespan_font_family", "Courier")
	t.SetDefault("code_font_family", codespan)
	t.SetDefault("conum_font_family", codespan)
	if family := t.Str("heading_font_family"); family != "" {
		t.SetDefault("abstract_title_font_family", family)
		t.SetDefault("sidebar_title_font_family", family)
	}
}

// resolveFile はテーマ名から、ファイルのパスとテーマのディレクトリを決めます。
func resolveFile(name, dir string) (path, themeDir string) {
	if dir != "" && dir != BundledDir {
		dir = absPath(dir)
	}
	if strings.HasSuffix(name, ".yml") {
		if dir == "" || dir == BundledDir {
			path = absPath(name)
			return path, filepath.Dir(path)
		}
		if filepath.IsAbs(name) {
			return name, dir
		}
		return filepath.Join(dir, name), dir
	}
	if name == "" {
		name = "default"
	}
	if dir == "" {
		dir = BundledDir
	}
	return filepath.Join(dir, name+"-theme.yml"), dir
}

func absPath(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// base は base テーマの値を、何も加工せずに取り込みます。
func (l *loader) base() error {
	raw, _ := data.Theme("base")
	parsed, err := parseYAML(raw)
	if err != nil {
		return err
	}
	maps.Copy(l.vars, parsed.(*mapping).values)
	return nil
}

// file はテーマのファイルを、継承元から順に読み込みます。
func (l *loader) file(path, themeDir string) error {
	raw, err := readFile(path)
	if err != nil {
		return err
	}
	parsed, err := parseYAML(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	l.loaded[path] = true
	m, ok := parsed.(*mapping)
	if !ok {
		return nil
	}
	if err := l.extend(m.values["extends"], filepath.Dir(path), themeDir); err != nil {
		return err
	}
	err = m.each(func(key string, value any) error {
		if key == "extends" {
			return nil
		}
		return l.entry(underscore(key), value)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func readFile(path string) ([]byte, error) {
	if filepath.Dir(path) != BundledDir {
		raw, err := os.ReadFile(path)
		return quoteHexColors(raw), err
	}
	name := strings.TrimSuffix(filepath.Base(path), "-theme.yml")
	raw, ok := data.Theme(name)
	if !ok {
		return nil, fmt.Errorf("no such built-in theme: %s", name)
	}
	return raw, nil
}

// extend は extends に書かれたテーマを読み込みます。同じテーマは、!important がなければ 1 度しか読み込みません。
func (l *loader) extend(value any, fileDir, themeDir string) error {
	names, ok := value.([]any)
	if !ok && value != nil {
		names = []any{value}
	}
	for _, item := range names {
		name, ok := item.(string)
		if !ok {
			return fmt.Errorf("the name of a theme to extend must be a string: %s", inspect(item))
		}
		name, force := strings.CutSuffix(name, " !important")
		if name == "base" {
			if !l.loaded[name] || force {
				l.loaded[name] = true
				if err := l.base(); err != nil {
					return err
				}
			}
			continue
		}
		dir := themeDir
		if _, bundled := data.Theme(name); bundled {
			dir = BundledDir
		} else if strings.HasPrefix(name, "./") {
			dir = fileDir
		}
		path, dir := resolveFile(name, dir)
		if l.loaded[path] && !force {
			continue
		}
		if err := l.file(path, dir); err != nil {
			return err
		}
	}
	return nil
}

var hexColorEntryRx = regexp.MustCompile(`^( *\S+): +(["']?)(#)?([0-9a-fA-F]{3,6})(["']?) *(?:#.*)?$`)

// quoteHexColors は「key: #RRGGBB」や「key: 000000」のような色の指定に引用符を付けます。
// 引用符がなければ、# はコメントに、数字だけの値は数値になってしまうためです。
func quoteHexColors(raw []byte) []byte {
	source := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(raw))
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		m := hexColorEntryRx.FindStringSubmatch(line)
		if m == nil || m[2] != m[5] {
			continue
		}
		value := m[4]
		if m[3] != "" || strings.HasSuffix(m[1], "color") {
			value = "'" + value + "'"
		}
		lines[i] = m[1] + ": " + value
	}
	return []byte(strings.Join(lines, "\n"))
}
