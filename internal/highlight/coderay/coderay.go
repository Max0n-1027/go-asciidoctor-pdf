// Package coderay は、シンタックスハイライター CodeRay の字句解析器を Go で実行します。
//
// 字句解析器のデータ (data/) は scripts/highlight/coderay.rb が CodeRay のソースコードから作ります。
// 字句解析器のコードは構文木として含まれていて、rubyast パッケージが実行します。
package coderay

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/json"
	"path"
	"strings"
	"sync"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

//go:embed data/scanners.json.z
var scannersData []byte

type classData struct {
	Methods map[string][]json.RawMessage
	Options any
	Pool    []any
}

var data = sync.OnceValue(func() (data struct {
	Aliases   map[string]string
	FileTypes struct{ Extensions, Names map[string]string } `json:"file_types"`
	Scanners  map[string]classData
}) {
	r, err := zlib.NewReader(bytes.NewReader(scannersData))
	if err == nil {
		err = json.NewDecoder(r).Decode(&data)
	}
	if err != nil {
		panic(err)
	}
	return data
})

// Tokenize は source を字句に分けます。対応していない言語なら、全体を 1 つの字句にします。
func Tokenize(source, language string) (tokens []Token, err error) {
	defer rubyast.Catch(&err)
	mu.Lock()
	defer mu.Unlock()
	c := findClass(language)
	if c == nil {
		c = findClass("text")
	}
	out := &encoder{}
	options := &rubyast.Hash{}
	options.Set("tokens", out)
	c.new(source, options).tokenize(nil, nil)
	return out.tokens, nil
}

// class は字句解析器のクラスです。
type class struct {
	rubyast.Decoder
	name    string
	methods map[string][]*rubyast.Method
	options *rubyast.Hash
}

var (
	// mu は classes と、クラスで共有する値を保護します。
	mu      sync.Mutex
	classes = map[string]*class{}
)

// findClass は、名前または別名からクラスを探します。
func findClass(name string) *class {
	if target, ok := data().Aliases[name]; ok {
		name = target
	}
	if c := classes[name]; c != nil {
		return c
	}
	d, ok := data().Scanners[name]
	if !ok {
		return nil
	}
	c := &class{name: name, methods: map[string][]*rubyast.Method{}}
	c.Decoder = rubyast.Decoder{
		Pool:  d.Pool,
		Class: func(name string) any { return classRef(name) },
		Const: func(name string) any { return constObject(name) },
	}
	c.Load()
	for name, bodies := range d.Methods {
		for _, body := range bodies {
			c.methods[name] = append(c.methods[name], c.Method(body))
		}
	}
	c.options, _ = c.Literal(d.Options).(*rubyast.Hash)
	classes[name] = c
	return c
}

// fileType は、ファイル名から言語を推測します。
func fileType(filename string) string {
	types := data().FileTypes
	name := path.Base(filename)
	_, ext, _ := cutLast(name, ".")
	_, longExt, _ := strings.Cut(filename, ".")
	for _, candidate := range []string{ext, strings.ToLower(ext), longExt, strings.ToLower(longExt)} {
		if language, ok := types.Extensions[candidate]; ok {
			return language
		}
	}
	for _, candidate := range []string{name, strings.ToLower(name)} {
		if language, ok := types.Names[candidate]; ok {
			return language
		}
	}
	return ""
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}
