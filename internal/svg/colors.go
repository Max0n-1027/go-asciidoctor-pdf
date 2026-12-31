package svg

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// htmlColors は CSS / SVG の色名と 16 進表記の対応です。
var htmlColors = map[string]string{
	"aliceblue":            "f0f8ff",
	"antiquewhite":         "faebd7",
	"aqua":                 "00ffff",
	"aquamarine":           "7fffd4",
	"azure":                "f0ffff",
	"beige":                "f5f5dc",
	"bisque":               "ffe4c4",
	"black":                "000000",
	"blanchedalmond":       "ffebcd",
	"blue":                 "0000ff",
	"blueviolet":           "8a2be2",
	"brown":                "a52a2a",
	"burlywood":            "deb887",
	"cadetblue":            "5f9ea0",
	"chartreuse":           "7fff00",
	"chocolate":            "d2691e",
	"coral":                "ff7f50",
	"cornflowerblue":       "6495ed",
	"cornsilk":             "fff8dc",
	"crimson":              "dc143c",
	"cyan":                 "00ffff",
	"darkblue":             "00008b",
	"darkcyan":             "008b8b",
	"darkgoldenrod":        "b8860b",
	"darkgray":             "a9a9a9",
	"darkgreen":            "006400",
	"darkgrey":             "a9a9a9",
	"darkkhaki":            "bdb76b",
	"darkmagenta":          "8b008b",
	"darkolivegreen":       "556b2f",
	"darkorange":           "ff8c00",
	"darkorchid":           "9932cc",
	"darkred":              "8b0000",
	"darksalmon":           "e9967a",
	"darkseagreen":         "8fbc8f",
	"darkslateblue":        "483d8b",
	"darkslategray":        "2f4f4f",
	"darkslategrey":        "2f4f4f",
	"darkturquoise":        "00ced1",
	"darkviolet":           "9400d3",
	"deeppink":             "ff1493",
	"deepskyblue":          "00bfff",
	"dimgray":              "696969",
	"dimgrey":              "696969",
	"dodgerblue":           "1e90ff",
	"firebrick":            "b22222",
	"floralwhite":          "fffaf0",
	"forestgreen":          "228b22",
	"fuchsia":              "ff00ff",
	"gainsboro":            "dcdcdc",
	"ghostwhite":           "f8f8ff",
	"gold":                 "ffd700",
	"goldenrod":            "daa520",
	"gray":                 "808080",
	"grey":                 "808080",
	"green":                "008000",
	"greenyellow":          "adff2f",
	"honeydew":             "f0fff0",
	"hotpink":              "ff69b4",
	"indianred":            "cd5c5c",
	"indigo":               "4b0082",
	"ivory":                "fffff0",
	"khaki":                "f0e68c",
	"lavender":             "e6e6fa",
	"lavenderblush":        "fff0f5",
	"lawngreen":            "7cfc00",
	"lemonchiffon":         "fffacd",
	"lightblue":            "add8e6",
	"lightcoral":           "f08080",
	"lightcyan":            "e0ffff",
	"lightgoldenrodyellow": "fafad2",
	"lightgray":            "d3d3d3",
	"lightgreen":           "90ee90",
	"lightgrey":            "d3d3d3",
	"lightpink":            "ffb6c1",
	"lightsalmon":          "ffa07a",
	"lightseagreen":        "20b2aa",
	"lightskyblue":         "87cefa",
	"lightslategray":       "778899",
	"lightslategrey":       "778899",
	"lightsteelblue":       "b0c4de",
	"lightyellow":          "ffffe0",
	"lime":                 "00ff00",
	"limegreen":            "32cd32",
	"linen":                "faf0e6",
	"magenta":              "ff00ff",
	"maroon":               "800000",
	"mediumaquamarine":     "66cdaa",
	"mediumblue":           "0000cd",
	"mediumorchid":         "ba55d3",
	"mediumpurple":         "9370db",
	"mediumseagreen":       "3cb371",
	"mediumslateblue":      "7b68ee",
	"mediumspringgreen":    "00fa9a",
	"mediumturquoise":      "48d1cc",
	"mediumvioletred":      "c71585",
	"midnightblue":         "191970",
	"mintcream":            "f5fffa",
	"mistyrose":            "ffe4e1",
	"moccasin":             "ffe4b5",
	"navajowhite":          "ffdead",
	"navy":                 "000080",
	"oldlace":              "fdf5e6",
	"olive":                "808000",
	"olivedrab":            "6b8e23",
	"orange":               "ffa500",
	"orangered":            "ff4500",
	"orchid":               "da70d6",
	"palegoldenrod":        "eee8aa",
	"palegreen":            "98fb98",
	"paleturquoise":        "afeeee",
	"palevioletred":        "db7093",
	"papayawhip":           "ffefd5",
	"peachpuff":            "ffdab9",
	"peru":                 "cd853f",
	"pink":                 "ffc0cb",
	"plum":                 "dda0dd",
	"powderblue":           "b0e0e6",
	"purple":               "800080",
	"red":                  "ff0000",
	"rosybrown":            "bc8f8f",
	"royalblue":            "4169e1",
	"saddlebrown":          "8b4513",
	"salmon":               "fa8072",
	"sandybrown":           "f4a460",
	"seagreen":             "2e8b57",
	"seashell":             "fff5ee",
	"sienna":               "a0522d",
	"silver":               "c0c0c0",
	"skyblue":              "87ceeb",
	"slateblue":            "6a5acd",
	"slategray":            "708090",
	"slategrey":            "708090",
	"snow":                 "fffafa",
	"springgreen":          "00ff7f",
	"steelblue":            "4682b4",
	"tan":                  "d2b48c",
	"teal":                 "008080",
	"thistle":              "d8bfd8",
	"tomato":               "ff6347",
	"turquoise":            "40e0d0",
	"violet":               "ee82ee",
	"wheat":                "f5deb3",
	"white":                "ffffff",
	"whitesmoke":           "f5f5f5",
	"yellow":               "ffff00",
	"yellowgreen":          "9acd32",
}

// color は不透明度を伴う色です。
type color struct {
	c     pdf.Color
	alpha float64
}

var black = color{pdf.ParseColor("000000"), 1}

var hexColorRx = regexp.MustCompile(`(?i)^#(?:[0-9a-f]{3}|[0-9a-f]{6})$`)

// parseColor は色の名前、16 進表記、または rgb() などの関数を色に変換します。
func parseColor(v cssValue) (color, bool) {
	switch args := v.args; v.fn {
	case "rgb", "rgba":
		if len(args) == 3 || len(args) == 4 {
			return parseRGB(args)
		}
	case "hsl", "hsla":
		if len(args) == 3 || len(args) == 4 {
			return parseHSL(args)
		}
	case "device-cmyk":
		if len(args) == 4 {
			return parseCMYK(args)
		}
	case "":
		name := strings.ToLower(v.text)
		if hexColorRx.MatchString(name) {
			return color{pdf.ParseColor(name), 1}, true
		}
		if name == "transparent" {
			return color{black.c, 0}, true
		}
		if hex, ok := htmlColors[name]; ok {
			return color{pdf.ParseColor(hex), 1}, true
		}
	}
	return color{}, false
}

// colorComponents は色の成分を数値にします。百分率には percent を掛けます。
func colorComponents(args []string, percent float64) ([]float64, bool) {
	out := make([]float64, len(args))
	for i, arg := range args {
		number, isPercent := strings.CutSuffix(arg, "%")
		v, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return nil, false
		}
		if isPercent {
			v *= percent
		}
		out[i] = v
	}
	return out, true
}

// rgbColor は、0〜255 の成分と、省略できる不透明度 (alpha の先頭の要素) から色を作ります。
func rgbColor(components []float64, alpha []string) (color, bool) {
	out := color{pdf.Color{IsSet: true}, 1}
	if len(alpha) > 0 {
		v, err := strconv.ParseFloat(alpha[0], 64)
		if err != nil {
			return color{}, false
		}
		out.alpha = clamp(v, 0, 1)
	}
	for i, v := range components {
		out.c.V[i] = math.Round(clamp(v, 0, 255)) / 255
	}
	return out, true
}

func parseRGB(args []string) (color, bool) {
	components, ok := colorComponents(args[:3], 2.55)
	if !ok {
		return color{}, false
	}
	return rgbColor(components, args[3:])
}

func parseHSL(args []string) (color, bool) {
	hue, err := strconv.ParseFloat(args[0], 64)
	components, ok := colorComponents(args[1:3], 0.01)
	if err != nil || !ok || !strings.HasSuffix(args[1], "%") || !strings.HasSuffix(args[2], "%") {
		return color{}, false
	}
	saturation, lightness := clamp(components[0], 0, 1), clamp(components[1], 0, 1)
	chroma := saturation * min(lightness, 1-lightness)
	rgb := make([]float64, 3)
	for i, offset := range [3]float64{0, 8, 4} {
		k := math.Mod(math.Mod(offset+hue/30, 12)+12, 12)
		rgb[i] = (lightness - chroma*max(-1, min(k-3, 9-k, 1))) * 255
	}
	return rgbColor(rgb, args[3:])
}

func parseCMYK(args []string) (color, bool) {
	c, ok := colorComponents(args, 0.01)
	if !ok {
		return color{}, false
	}
	for i := range c {
		c[i] = clamp(c[i]*100, 0, 100)
	}
	return color{pdf.CMYKColor(c[0], c[1], c[2], c[3]), 1}, true
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
