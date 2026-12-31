// Package theme は Asciidoctor PDF のテーマ (YAML) を読み込みます。
// 本家の Asciidoctor::PDF::ThemeLoader と同じ規則 (extends、変数展開、数式、単位変換) に従います。
package theme

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// BundledDir は組み込みテーマのディレクトリを表す擬似パスです。
const BundledDir = "\x00bundled"

// Theme は平坦化されたキー (例: base_font_size) で値を保持するテーマデータです。
type Theme struct {
	table map[string]any
	// Dir はテーマファイルのあるディレクトリ (組み込みテーマなら BundledDir)
	Dir string
	// Warn は警告メッセージの出力先です。
	Warn func(msg string)
}

// FontCatalog はフォントファミリー名 → スタイル → パスの対応表です。
type FontCatalog map[string]map[string]string

// Has はキーに null 以外の値が設定されているかどうかを返します。
func (t *Theme) Has(key string) bool { return t.table[key] != nil }

// Get は生の値を返します。
func (t *Theme) Get(key string) any { return t.table[key] }

// Set は値を設定します。
func (t *Theme) Set(key string, val any) { t.table[key] = val }

// SetDefault は値が未設定 (nil) の場合だけ設定します。
func (t *Theme) SetDefault(key string, val any) {
	if t.table[key] == nil {
		t.table[key] = val
	}
}

// Keys は定義済みのキーを返します。
func (t *Theme) Keys() []string {
	return slices.Collect(maps.Keys(t.table))
}

// Clone はテーマの複製を返します。
func (t *Theme) Clone() *Theme {
	c := *t
	c.table = maps.Clone(t.table)
	return &c
}

// Str は文字列値を返します。数値は文字列化されます。
func (t *Theme) Str(key string) string {
	switch v := t.table[key].(type) {
	case string:
		return v
	case float64:
		return FormatNumber(v)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// StrOr は文字列値を返し、未設定なら def を返します。
func (t *Theme) StrOr(key, def string) string {
	if t.table[key] == nil {
		return def
	}
	return t.Str(key)
}

// Num は数値を返します。数値でなければ ok は false です。
func (t *Theme) Num(key string) (float64, bool) {
	switch v := t.table[key].(type) {
	case float64:
		return v, true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// Float は数値を返し、数値でなければ def を返します。
func (t *Theme) Float(key string, def float64) float64 {
	if v, ok := t.Num(key); ok {
		return v
	}
	return def
}

// List は配列値を返します。スカラーなら 1 要素の配列にします。
func (t *Theme) List(key string) []any {
	switch v := t.table[key].(type) {
	case nil:
		return nil
	case []any:
		return v
	default:
		return []any{v}
	}
}

// FontCatalog はフォントカタログを返します。
func (t *Theme) FontCatalog() FontCatalog {
	c, _ := t.table["font_catalog"].(FontCatalog)
	return c
}

// FontFallbacks はフォールバックフォントのファミリー名を返します。
func (t *Theme) FontFallbacks() []string {
	v, _ := t.table["font_fallbacks"].([]string)
	return v
}
