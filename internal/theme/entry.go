package theme

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	deprecatedCategoryKeys = map[string]string{"blockquote": "quote", "key": "kbd", "literal": "codespan", "outline_list": "list"}

	deprecatedKeys = func() map[string]string {
		m := map[string]string{"table_caption_side": "table_caption_end"}
		for _, prefix := range strings.Fields("base heading heading_h1 heading_h2 heading_h3 heading_h4 heading_h5 heading_h6 title_page abstract abstract_title admonition_label sidebar_title toc_title") {
			m[prefix+"_align"] = prefix + "_text_align"
		}
		return m
	}()

	paddingBottomHackKeys = map[string]bool{"example_padding": true, "quote_padding": true, "sidebar_padding": true, "verse_padding": true}

	roleAlignKeyRx = regexp.MustCompile(`(?:_text)?_align$`)
)

func underscore(key string) string { return strings.ReplaceAll(key, "-", "_") }
func hyphenate(key string) string  { return strings.ReplaceAll(key, "_", "-") }

// entry はテーマの項目を 1 つ処理します。連想配列は、キーを「_」でつないで平坦にします。
func (l *loader) entry(key string, value any) error {
	m, isMap := value.(*mapping)
	switch {
	case key == "font":
		if !isMap {
			return nil
		}
		return m.each(func(sub string, value any) error {
			if sub != "catalog" && sub != "fallbacks" {
				return nil
			}
			return l.entry(key+"_"+sub, value)
		})
	case key == "font_catalog":
		return l.fontCatalog(m)
	case key == "font_fallbacks":
		return l.fontFallbacks(value)
	case strings.HasPrefix(key, "admonition_icon_"):
		return l.admonitionIcon(key, value)
	case isMap:
		return l.category(key, m)
	}
	return l.scalar(key, value)
}

// category は、入れ子になった項目を処理します。
func (l *loader) category(key string, m *mapping) error {
	if category, ok := deprecatedCategoryKeys[key]; ok {
		l.warn(fmt.Sprintf("the %s theme category is deprecated; use the %s category instead", hyphenate(key), hyphenate(category)))
		key = category
	}
	return m.each(func(sub string, value any) error {
		// ロール名の「-」は残す
		if key != "role" {
			sub = underscore(sub)
		}
		return l.entry(key+"_"+sub, value)
	})
}

// scalar は、連想配列以外の値を持つ項目を処理します。
func (l *loader) scalar(key string, value any) (err error) {
	if name, ok := renamedKey(key); ok {
		l.vars[name], err = l.expandAll(value)
		return err
	}
	switch {
	case paddingBottomHackKeys[key]:
		value, err = l.evaluate(value)
		l.vars[key] = normalizePadding(value)
	case strings.HasSuffix(key, "_color"):
		l.vars[key], err = l.color(key, value)
	case strings.HasSuffix(key, "_content"):
		value, err = l.expand(text(value))
		l.vars[key] = text(value)
	case key == "kbd_separator":
		l.warn("the kbd-separator theme key is deprecated; use the kbd-separator-content key instead")
		return l.scalar("kbd_separator_content", value)
	default:
		l.vars[key], err = l.evaluate(value)
	}
	return err
}

// renamedKey は、名前が変わったキーの今の名前を返します。
func renamedKey(key string) (string, bool) {
	if name, ok := deprecatedKeys[key]; ok {
		return name, true
	}
	if strings.HasPrefix(key, "role_") && strings.HasSuffix(key, "_align") {
		return roleAlignKeyRx.ReplaceAllString(key, "_text_align"), true
	}
	return "", false
}

// normalizePadding は、余白が自動で調整されなかった頃のテーマに合わせ、0 以下の下の余白を上と同じ値にします。
func normalizePadding(value any) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	at := func(i int) any {
		if i < len(list) {
			return list[i]
		}
		return nil
	}
	if toFloat(at(0)) >= 0 && toFloat(at(2)) <= 0 {
		top := at(0)
		for len(list) < 3 {
			list = append(list, nil)
		}
		list[2] = top
	}
	return list
}

// color は色の値を処理します。表の罫線の色は、辺や向きごとの配列で指定できます。
func (l *loader) color(key string, value any) (any, error) {
	list, isList := value.([]any)
	if isList && (key == "table_border_color" || key == "table_grid_color" && len(list) == 2) {
		colors := make([]any, len(list))
		for i, item := range list {
			item, err := l.expandAll(item)
			if err != nil {
				return nil, err
			}
			colors[i] = toColor(item)
		}
		return colors, nil
	}
	value, err := l.expandAll(value)
	return toColor(value), err
}

// admonitionIcon は、アドモニションのアイコンの設定を 1 つの連想配列のまま保存します。
func (l *loader) admonitionIcon(key string, value any) error {
	if value == nil || value == false {
		return nil
	}
	icon := map[string]any{}
	l.vars[key] = icon
	m, ok := value.(*mapping)
	if !ok {
		return fmt.Errorf("the value of %s must be a map: %s", hyphenate(key), inspect(value))
	}
	return m.each(func(name string, value any) (err error) {
		name = underscore(name)
		if strings.HasSuffix(name, "_color") {
			value, err = l.expandAll(value)
			icon[name] = toColor(value)
		} else {
			icon[name], err = l.evaluate(value)
		}
		return err
	})
}

// fontCatalog はフォントの一覧を処理します。merge が真なら、継承元の一覧に追加します。
func (l *loader) fontCatalog(m *mapping) error {
	if m == nil {
		l.vars["font_catalog"] = nil
		return nil
	}
	catalog := FontCatalog{}
	if merge := m.values["merge"]; merge != nil && merge != false {
		if inherited, ok := l.vars["font_catalog"].(FontCatalog); ok {
			catalog = inherited
		}
	}
	l.vars["font_catalog"] = catalog
	return m.each(func(family string, value any) error {
		if family == "merge" {
			return nil
		}
		styles, ok := value.(*mapping)
		if path, isText := value.(string); isText {
			styles, ok = &mapping{keys: []string{"*"}, values: map[string]any{"*": path}}, true
		}
		if !ok {
			catalog[family] = nil
			return nil
		}
		files := map[string]string{}
		catalog[family] = files
		return styles.each(func(style string, value any) error {
			path, ok := value.(string)
			if !ok {
				return fmt.Errorf("the path of the font %s (%s) in the font catalog must be a string: %s", family, style, inspect(value))
			}
			expanded, err := l.expand(path)
			for _, name := range fontStyles(style) {
				files[name] = text(expanded)
			}
			return err
		})
	})
}

// fontStyles は、フォントの一覧に書かれたスタイル名が表すスタイルを返します。
func fontStyles(style string) []string {
	switch style {
	case "*":
		return []string{"normal", "bold", "italic", "bold_italic"}
	case "regular":
		return []string{"normal"}
	}
	return []string{style}
}

func (l *loader) fontFallbacks(value any) error {
	list, _ := value.([]any)
	families := make([]string, len(list))
	for i, item := range list {
		family, err := l.expand(text(item))
		if err != nil {
			return err
		}
		families[i] = text(family)
	}
	l.vars["font_fallbacks"] = families
	return nil
}
