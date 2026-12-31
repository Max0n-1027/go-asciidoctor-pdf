package theme

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// mapping は YAML の連想配列です。順序を保ちます。
type mapping struct {
	keys   []string
	values map[string]any
}

func (m *mapping) set(key string, value any) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = value
}

// each はキーと値の組を順に fn に渡します。
func (m *mapping) each(fn func(key string, value any) error) error {
	for _, key := range m.keys {
		if err := fn(key, m.values[key]); err != nil {
			return err
		}
	}
	return nil
}

// parseYAML は YAML を、整数 (int)・小数 (float64)・文字列・真偽値・nil・[]any・*mapping の値に変換します。
// 引用符のない値の型は、本家の YAML ライブラリー (Psych) と同じ規則で決めます。
func parseYAML(raw []byte) (any, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil, nil
	}
	return nodeValue(root.Content[0])
}

func nodeValue(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.AliasNode:
		return nodeValue(n.Alias)
	case yaml.ScalarNode:
		if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 ||
			n.Style&yaml.TaggedStyle != 0 && n.ShortTag() == "!!str" {
			return n.Value, nil
		}
		return scalarValue(n.Value)
	case yaml.SequenceNode:
		list := make([]any, len(n.Content))
		for i, c := range n.Content {
			var err error
			if list[i], err = nodeValue(c); err != nil {
				return nil, err
			}
		}
		return list, nil
	case yaml.MappingNode:
		return mappingValue(n)
	}
	return nil, nil
}

func mappingValue(n *yaml.Node) (any, error) {
	m := &mapping{values: map[string]any{}}
	for i := 0; i+1 < len(n.Content); i += 2 {
		value, err := nodeValue(n.Content[i+1])
		if err != nil {
			return nil, err
		}
		if n.Content[i].Value != "<<" {
			m.set(n.Content[i].Value, value)
			continue
		}
		// ほかの連想配列の取り込み
		sources, ok := value.([]any)
		if !ok {
			sources = []any{value}
		}
		for j := len(sources) - 1; j >= 0; j-- {
			if source, ok := sources[j].(*mapping); ok {
				source.each(func(key string, value any) error { m.set(key, value); return nil })
			}
		}
	}
	return m, nil
}

var (
	yamlTextRx     = regexp.MustCompile(`^[^\d.:-]?[\p{L}_\s!@#$%^&*(){}<>|/\\~;=]+`)
	yamlDateRx     = regexp.MustCompile(`^\d{4}-(?:1[012]|0\d|\d)-(?:[12]\d|3[01]|0\d|\d)$`)
	yamlTimeRx     = regexp.MustCompile(`^-?\d{4}-\d{1,2}-\d{1,2}(?:[Tt]|\s+)\d{1,2}:\d\d:\d\d(?:\.\d*)?(?:\s*(?:Z|[-+]\d{1,2}:?(?:\d\d)?))?$`)
	yamlBase60Rx   = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9]){1,2}(\.[0-9_]*)?$`)
	yamlFloatRx    = regexp.MustCompile(`^(?:[-+]?([0-9][0-9_,]*)?\.[0-9]*([eE][-+][0-9]+)?)$`)
	yamlIntegerRx  = regexp.MustCompile(`^(?:[-+]?0b[0-1_,]+|[-+]?0[0-7_,]+|[-+]?(?:0|[1-9](?:[0-9]|,[0-9]|_[0-9])*)|[-+]?0x[0-9a-fA-F_,]+)$`)
	yamlSeparators = strings.NewReplacer(",", "", "_", "")
)

// scalarValue は引用符のない値を、その書き方に応じた型の値にします。
func scalarValue(s string) (any, error) {
	if s == "" {
		return nil, nil
	}
	if yamlTextRx.MatchString(s) || strings.Contains(s, "\n") {
		switch strings.ToLower(s) {
		case "~", "null":
			return nil, nil
		case "yes", "true", "on":
			return true, nil
		case "no", "false", "off":
			return false, nil
		}
		return s, nil
	}
	switch strings.ToLower(s) {
	case ".inf", "+.inf":
		return math.Inf(1), nil
	case "-.inf":
		return math.Inf(-1), nil
	case ".nan":
		return math.NaN(), nil
	}
	switch {
	case yamlTimeRx.MatchString(s):
		return nil, fmt.Errorf("Tried to load unspecified class: Time")
	case yamlDateRx.MatchString(s):
		return nil, fmt.Errorf("Tried to load unspecified class: Date")
	case len(s) > 1 && s[0] == ':':
		return nil, fmt.Errorf("Tried to load unspecified class: Symbol")
	case yamlBase60Rx.MatchString(s):
		return base60(s), nil
	case yamlFloatRx.MatchString(s):
		if f, err := strconv.ParseFloat(yamlSeparators.Replace(s), 64); err == nil {
			return f, nil
		}
	case yamlIntegerRx.MatchString(s):
		if i, err := strconv.ParseInt(yamlSeparators.Replace(s), 0, 64); err == nil {
			return int(i), nil
		}
	}
	return s, nil
}

// base60 は "1:30" のような 60 進数の値を計算します。
func base60(s string) any {
	total := 0.0
	for i, part := range strings.Split(s, ":") {
		total += parseFloat(part) * math.Pow(60, math.Abs(float64(i-2)))
	}
	if strings.Contains(s, ".") {
		return total
	}
	return int(total)
}
