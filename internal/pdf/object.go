package pdf

import (
	"errors"
)

// 既存の PDF を読み込むための型です。
// Name / String / Array / Dict / Ref / *Stream のほか、nil・bool・int64・float64 を値として扱います。
type (
	// Name は PDF の名前オブジェクトです (先頭の / は含みません)。
	Name string
	// String は PDF の文字列オブジェクトです (バイト列)。
	String []byte
	// Array は PDF の配列です。
	Array []any
	// Dict は PDF の辞書です。
	Dict map[Name]any
	// Ref は間接参照です。
	Ref struct{ Num, Gen int }
)

// Stream はストリームオブジェクトです。Data はフィルターを適用したままの生データです (暗号化は解除済み)。
type Stream struct {
	Dict Dict
	Data []byte
}

// ErrEncrypted はパスワードなしでは読めない暗号化 PDF のエラーです。
var ErrEncrypted = errors.New("the PDF is encrypted and requires a password")
