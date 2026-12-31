package theme

import "regexp"

var (
	measurementHintRx  = regexp.MustCompile(`\d(in|mm|cm|p[txc])`)
	insetMeasurementRx = regexp.MustCompile(`(^| |\()(-?\d+(?:\.\d+)?)(in|mm|cm|p[txc])($| |\))`)
	measurementValueRx = regexp.MustCompile(`(\d+|\d*\.\d+)(in|mm|cm|p[txc])?$`)
)

// 1 mm と 1 cm の長さ (pt)。本家と同じ丸め誤差になるよう、定数ではなく float64 の除算で求めます。
var (
	pointsPerInch     = 72.0
	millimeterPerInch = 25.4
	pointsPerMM       = pointsPerInch / millimeterPerInch
	pointsPerCM       = 10 * pointsPerInch / millimeterPerInch
)

// ToPt は単位付きの数値を pt に変換します。
func ToPt(n float64, units string) float64 {
	switch units {
	case "in":
		return n * 72
	case "mm":
		return n * pointsPerMM
	case "cm":
		return n * pointsPerCM
	case "px":
		return n * 0.75
	case "pc":
		return n * 12
	}
	return n
}

// StrToPt は "0.5in" のような文字列を pt に変換します。
func StrToPt(val string) float64 {
	if m := measurementValueRx.FindStringSubmatch(val); m != nil {
		return ToPt(parseFloat(m[1]), m[2])
	}
	return parseFloat(val)
}

// resolveMeasurements は式の中の単位付きの数値を、pt に換算した数値に置き換えます。
func resolveMeasurements(s string) string {
	if !measurementHintRx.MatchString(s) {
		return s
	}
	// 区切りの空白を共有する隣の数値を取りこぼさないよう、変化がなくなるまで繰り返す
	for {
		out := insetMeasurementRx.ReplaceAllStringFunc(s, func(match string) string {
			m := insetMeasurementRx.FindStringSubmatch(match)
			return m[1] + FormatFloat(ToPt(parseFloat(m[2]), m[3])) + m[4]
		})
		if out == s {
			return out
		}
		s = out
	}
}
