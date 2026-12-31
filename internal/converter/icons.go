package converter

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/data"
)

var iconSets = []string{"fab", "far", "fas", "fi", "mdi", "pf"}
var fontAwesomeIconSets = []string{"fab", "far", "fas"}

var legacyIconMapping = sync.OnceValue(func() map[string]string {
	mapping := map[string]string{}
	if raw, ok := data.Font("fa-legacy-mapping.yml"); ok {
		_ = yaml.Unmarshal(raw, &mapping)
	}
	return mapping
})

// iconLegend はアイコンセットの名前と文字の対応を返します (セットがなければ nil)。
// テーマのフォントカタログに登録されたフォントは、同じディレクトリに凡例 (セット名.yml) があればアイコンセットとして使えます。
func (c *Converter) iconLegend(set string) map[string]string {
	if legend, ok := c.iconLegends[set]; ok {
		return legend
	}
	raw, ok := data.IconLegend(set)
	if c.fonts != nil && !ok {
		if path := c.fonts.files[set]["normal"]; path != "" {
			raw, _ = os.ReadFile(filepath.Join(filepath.Dir(path), set+".yml"))
		}
	}
	var legend map[string]string
	if len(raw) > 0 {
		var doc map[string]map[string]string
		if err := yaml.Unmarshal(raw, &doc); err == nil {
			for _, legend = range doc {
				break
			}
		}
	}
	c.iconLegends[set] = legend
	return legend
}

// iconGlyph はアイコンセット内の名前に対応する文字を返します。
func (c *Converter) iconGlyph(set, name string) (string, bool) {
	if name == "__font_version__" {
		return "", false
	}
	glyph, ok := c.iconLegend(set)[name]
	return glyph, ok
}

func isIconSet(set string) bool {
	for _, s := range iconSets {
		if s == set {
			return true
		}
	}
	return false
}

// resolveLegacyIconName は Font Awesome 4 以前の名前を、新しいアイコンセットの名前に変換します。
func resolveLegacyIconName(name string) (set, newName string, ok bool) {
	remapped, ok := legacyIconMapping()["fa-"+name]
	set, newName, _ = strings.Cut(remapped, "-")
	return set, newName, ok
}

// splitIconSet は "fas-fire" のような名前を、アイコンセットとセット内の名前に分けます。
func (c *Converter) splitIconSet(name string) (set, icon string, ok bool) {
	set, icon, ok = strings.Cut(name, "-")
	if !ok || len(set) > 3 || set == "fa" || !isIconSet(set) && c.iconLegend(set) == nil {
		return "", name, false
	}
	return set, icon, true
}

// resolveIcon は "fas-fire" や旧式の "fire" からセットと文字を解決します。
func (c *Converter) resolveIcon(name string) (set, glyph string, ok bool) {
	if set, icon, ok := c.splitIconSet(name); ok {
		glyph, ok = c.iconGlyph(set, icon)
		return set, glyph, ok
	}
	name = strings.TrimPrefix(name, "fa-")
	if set, icon, ok := resolveLegacyIconName(name); ok {
		if glyph, ok = c.iconGlyph(set, icon); ok {
			return set, glyph, true
		}
	}
	glyph, ok = c.iconGlyph("fas", name)
	return "fas", glyph, ok
}

func (c *Converter) findFontAwesomeIcon(name string) (set, glyph string, ok bool) {
	for _, set := range fontAwesomeIconSets {
		if glyph, ok := c.iconGlyph(set, name); ok {
			return set, glyph, true
		}
	}
	return "", "", false
}

// inlineIcon はインラインのアイコンを、アイコンフォントの文字か画像に変換します。
func (c *Converter) inlineIcon(n *asciidoc.Inline) string {
	doc := n.Doc
	alt := "[" + n.Attrs["alt"] + "&#93;"
	switch icons, ok := doc.Attributes["icons"]; {
	case !ok:
		return alt
	case icons != "font":
		path := c.iconImagePath(doc, n.Target+"."+doc.AttrOr("icontype", "png"))
		if !c.readable(path) {
			c.logf("WARN", "image icon for '%s' not found or not readable: %s", n.Target, path)
			return "[" + n.Target + "&#93;"
		}
		return `<img src="` + path + `" format="` + doc.AttrOr("icontype", "png") + `" alt="` + encodeQuotes(n.Attrs["alt"]) + `" fit="line">`
	}
	name, set, explicit := strings.Cut(n.Target, "@")
	if !explicit {
		if set, explicit = n.Attrs["set"]; !explicit {
			set = doc.AttrOr("icon-set", "fa")
		}
	}
	glyph, found := "", false
	if set == "fa" || !isIconSet(set) {
		set = "fa"
		if newSet, newName, ok := resolveLegacyIconName(name); ok {
			c.logf("INFO", "%s icon found in deprecated fa icon set; using %s from %s icon set instead", name, newName, newSet)
			set, name = newSet, newName
			glyph, found = c.iconGlyph(set, name)
		} else if newSet, g, ok := c.findFontAwesomeIcon(name); ok {
			c.logf("INFO", "%s icon not found in deprecated fa icon set; using match found in %s icon set instead", name, newSet)
			set, glyph, found = newSet, g, true
		}
	} else {
		glyph, found = c.iconGlyph(set, name)
	}
	if !found && !explicit {
		if s, icon, ok := c.splitIconSet(name); ok {
			set, name = s, icon
			glyph, found = c.iconGlyph(set, name)
		}
	}
	if !found {
		c.logf("WARN", "%s is not a valid icon name in the %s icon set", name, set)
		return alt
	}
	attrs := ""
	if size, ok := n.Attrs["size"]; ok {
		switch size {
		case "lg":
			attrs = ` size="1.333em"`
		case "fw":
			attrs = ` width="1em"`
		default:
			attrs = ` size="` + strings.Replace(size, "x", "em", 1) + `"`
		}
	}
	if role := n.Role(); role != "" {
		attrs += ` class="` + role + `"`
	}
	return `<font name="` + set + `"` + attrs + ">" + glyph + "</font>"
}

// iconImagePath はアイコン画像のファイル名を iconsdir を基準に解決します。
func (c *Converter) iconImagePath(doc *asciidoc.Document, name string) string {
	return c.resolveImagePath(doc.Block, c.iconURI(doc, name), imageBase{})
}

// iconURI は iconsdir と結合したアイコン画像の場所を返します。
func (c *Converter) iconURI(doc *asciidoc.Document, name string) string {
	if isURL(name) || filepath.IsAbs(name) {
		return name
	}
	root := c.rootDoc(doc)
	dir, ok := root.Attributes["iconsdir"]
	if !ok {
		dir = "./images/icons"
		if v := root.Attr("imagesdir"); v != "" {
			dir = v + "/icons"
		}
	}
	if dir == "" {
		return name
	}
	return strings.TrimSuffix(dir, "/") + "/" + name
}
