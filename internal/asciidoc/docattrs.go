package asciidoc

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var safeModeNames = map[int]string{SafeUnsafe: "unsafe", SafeSafe: "safe", SafeServer: "server", SafeSecure: "secure"}

// defaultAttributes は文書の属性の既定値です。
var defaultAttributes = map[string]string{
	"attribute-undefined": "drop-line", "attribute-missing": "skip", "prewrap": "", "sectids": "",
	"toc-placement": "auto", "toc-title": "Table of Contents",
	"caution-caption": "Caution", "important-caption": "Important", "note-caption": "Note",
	"tip-caption": "Tip", "warning-caption": "Warning",
	"appendix-caption": "Appendix", "example-caption": "Example", "figure-caption": "Figure", "table-caption": "Table",
	"appendix-refsig": "Appendix", "chapter-refsig": "Chapter", "part-refsig": "Part", "section-refsig": "Section",
	"last-update-label": "Last updated", "untitled-label": "Untitled", "version-label": "Version",
}

// intrinsicAttributes は、定義しなくても参照できる属性です。
var intrinsicAttributes = map[string]string{
	"startsb": "[", "endsb": "]", "vbar": "|", "caret": "^", "asterisk": "*", "tilde": "~",
	"plus": "&#43;", "backslash": "\\", "backtick": "`", "blank": "", "empty": "", "sp": " ",
	"two-colons": "::", "two-semicolons": ";;", "nbsp": "&#160;", "deg": "&#176;", "zwsp": "&#8203;",
	"quot": "&#34;", "apos": "&#39;", "lsquo": "&#8216;", "rsquo": "&#8217;", "ldquo": "&#8220;",
	"rdquo": "&#8221;", "wj": "&#8288;", "brvbar": "&#166;", "pp": "&#43;&#43;", "cpp": "C&#43;&#43;",
	"amp": "&", "lt": "<", "gt": ">",
}

// override は API や CLI から渡された属性です。soft でなければ、文書からは変更できません。
type override struct {
	value       string
	unset, soft bool
}

// parseOverride は属性の指定 (name、name@、name!、!name と値) を解釈します。
func parseOverride(key, value string) (name string, o override) {
	name, o.soft = strings.CutSuffix(key, "@")
	if name, o.unset = strings.CutPrefix(name, "!"); !o.unset {
		name, o.unset = strings.CutSuffix(name, "!")
	}
	if !o.soft {
		if o.unset {
			o.soft = value == "@"
		} else {
			value, o.soft = strings.CutSuffix(value, "@")
		}
	}
	o.value = value
	return Downcase(name), o
}

// overrides は、名前ごとの指定です。
type overrides map[string]override

// fallback は、値の指定がない属性を value に固定します。
func (o overrides) fallback(name, value string) {
	if v, ok := o[name]; !ok || v.unset {
		o.set(name, value)
	}
}

// fallbackUnset は、値の指定がない属性を未定義に固定します。
func (o overrides) fallbackUnset(name string) {
	if v, ok := o[name]; !ok || v.unset {
		o[name] = override{unset: true}
	}
}

// opposite は、of と逆の意味を持つ属性 name を、of の指定に合わせます。of の指定がなければ false を返します。
func (o overrides) opposite(name, of string) bool {
	v, ok := o[of]
	if ok {
		o[name] = override{unset: !v.unset, soft: v.soft}
	}
	return ok
}

// initAttributes は API や CLI の指定と既定値から、文書の属性の初期値を作ります。
func (d *Document) initAttributes(opts Options) {
	maps.Copy(d.Attributes, defaultAttributes)
	o := overrides{}
	for key, value := range opts.Attributes {
		name, v := parseOverride(key, value)
		o[name] = v
		d.specified[name] = true
	}
	o.setFiles(opts)
	if opts.Embedded {
		o.set("embedded", "")
		if !o.opposite("notitle", "showtitle") && !o.opposite("showtitle", "notitle") {
			d.Attributes["notitle"] = ""
		}
	} else {
		o["embedded"] = override{unset: true}
		for _, name := range []string{"copycss", "iconfont-remote", "stylesheet", "webfonts"} {
			d.Attributes[name] = ""
		}
	}
	o.set("asciidoctor", "")
	o.set("asciidoctor-version", Version)
	for legacy, name := range map[string]string{"numbered": "sectnums", "hardbreaks": "hardbreaks-option"} {
		if v, ok := o[legacy]; ok {
			delete(o, legacy)
			o[name] = v
		}
	}
	d.BaseDir = baseDir(opts.BaseDir, o["docdir"].value)
	o.set("docdir", d.BaseDir)
	o.set("backend", cmp.Or(opts.Backend, "pdf"))
	if opts.Doctype != "" {
		o.set("doctype", opts.Doctype)
	}
	d.restrictBySafeMode(o)
	if size := o["max-attribute-value-size"]; !size.unset {
		limit := Int(size.value)
		d.maxAttrValueSize = &limit
	}
	for name, v := range o {
		if v.unset {
			delete(d.Attributes, name)
		} else {
			d.Attributes[name] = v.value
		}
		if !v.soft {
			d.locked[name] = true
		}
	}
	d.Compat = d.HasAttr("compat-mode")
	d.initBackend()
	d.initDates(opts)
}

// setFiles は、入力と出力のファイルから決まる属性を設定します。
func (o overrides) setFiles(opts Options) {
	if opts.InputFile != "" {
		path, _ := filepath.Abs(opts.InputFile)
		ext := filepath.Ext(path)
		o.set("docfile", path)
		o.set("docdir", filepath.Dir(path))
		o.set("docname", strings.TrimSuffix(filepath.Base(path), ext))
		o.set("docfilesuffix", ext)
	}
	if opts.OutputFile != "" {
		o.set("outfilesuffix", filepath.Ext(opts.OutputFile))
	}
}

// baseDir は、相対パスの起点になるディレクトリを決めます。
func baseDir(specified, docdir string) string {
	switch {
	case specified != "":
		dir, _ := filepath.Abs(specified)
		return dir
	case docdir != "":
		return docdir
	}
	dir, _ := os.Getwd()
	return dir
}

// restrictBySafeMode は、セーフモードに応じて属性を固定します。
func (d *Document) restrictBySafeMode(o overrides) {
	o.set("safe-mode-name", safeModeNames[d.Safe])
	o.set("safe-mode-"+safeModeNames[d.Safe], "")
	o.set("safe-mode-level", strconv.Itoa(d.Safe))
	o.fallback("max-include-depth", "64")
	o.fallbackUnset("allow-uri-read")
	home, _ := os.UserHomeDir()
	if d.Safe >= SafeServer {
		home = "."
		o.fallbackUnset("copycss")
		o.fallbackUnset("source-highlighter")
		if docfile, ok := o["docfile"]; ok {
			o.set("docfile", d.relativePath(docfile.value))
		}
		o.set("docdir", "")
	}
	o.fallback("user-home", home)
	if d.Safe >= SafeSecure {
		for name, value := range map[string]string{"max-attribute-value-size": "4096", "linkcss": ""} {
			if _, ok := o[name]; !ok {
				o.set(name, value)
			}
		}
		o.fallbackUnset("icons")
	}
	o.fallbackUnset("max-attribute-value-size")
}

// initBackend は出力形式と文書タイプから決まる属性を設定します。
func (d *Document) initBackend() {
	a := d.Attributes
	backend := a["backend"]
	a["backend-"+backend] = ""
	a["basebackend"], a["basebackend-html"] = "html", ""
	a["filetype"], a["filetype-"+backend] = backend, ""
	a["htmlsyntax"], a["pagewidth"] = "html", "425"
	setDefault(a, "outfilesuffix", "."+backend)
	setDefault(a, "stylesdir", ".")
	setDefault(a, "iconsdir", d.AttrOr("imagesdir", "./images")+"/icons")
	d.setDoctype(d.AttrOr("doctype", "article"))
}

// setDoctype は文書タイプと、文書タイプから決まる属性を設定します。
func (d *Document) setDoctype(doctype string) {
	a := d.Attributes
	names := func(doctype string) []string {
		return []string{"doctype-" + doctype, "backend-" + a["backend"] + "-doctype-" + doctype, "basebackend-" + a["basebackend"] + "-doctype-" + doctype}
	}
	if d.doctype != "" {
		for _, name := range names(d.doctype) {
			delete(a, name)
		}
	}
	d.doctype, a["doctype"] = doctype, doctype
	for _, name := range names(doctype) {
		a[name] = ""
	}
}

func setDefault(attrs map[string]string, name, value string) {
	if _, ok := attrs[name]; !ok {
		attrs[name] = value
	}
}

// initDates は日時の属性を設定します。環境変数 SOURCE_DATE_EPOCH があれば、その日時を使います。
func (d *Document) initDates(opts Options) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	modified := now
	if secs, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64); err == nil {
		now = time.Unix(secs, 0).UTC()
		modified = now
	} else if opts.InputFile != "" {
		if info, err := os.Stat(opts.InputFile); err == nil {
			modified = info.ModTime()
		}
	}
	a := d.Attributes
	fill := func(prefix, yearName string, t time.Time) {
		date, given := a[prefix+"date"]
		if !given {
			date = t.Format("2006-01-02")
			a[prefix+"date"] = date
			setDefault(a, yearName, strconv.Itoa(t.Year()))
		} else if strings.Index(date, "-") == 4 {
			setDefault(a, yearName, date[:4])
		}
		zone := "-0700"
		if _, offset := t.Zone(); offset == 0 {
			zone = "UTC"
		}
		setDefault(a, prefix+"time", t.Format("15:04:05 "+zone))
		setDefault(a, prefix+"datetime", date+" "+a[prefix+"time"])
	}
	fill("local", "localyear", now)
	fill("doc", "docyear", modified)
}

// attributeValue は属性の値に置換を適用します。pass マクロがあれば、そこに指定された置換だけを適用します。
func (d *Document) attributeValue(value string) string {
	if value == "" {
		return ""
	}
	if m := attributeEntryPassMacroRx.Match(value); m != nil {
		if value = m.S(2); m.Has(1) {
			value = d.ApplySubs(value, d.resolvePassSubs(m.S(1)), d.Block)
		}
	} else {
		value = d.ApplySubs(value, HeaderSubs, d.Block)
	}
	if limit := d.maxAttrValueSize; limit != nil && len(value) > *limit {
		for value = value[:*limit]; !utf8.ValidString(value); {
			value = value[:len(value)-1]
		}
	}
	return value
}

func (o overrides) set(name, value string) { o[name] = override{value: value} }
