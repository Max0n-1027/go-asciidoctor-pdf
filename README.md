# go-asciidoctor-pdf

[![CI](https://github.com/Max0n-1027/go-asciidoctor-pdf/actions/workflows/ci.yml/badge.svg)](https://github.com/Max0n-1027/go-asciidoctor-pdf/actions/workflows/ci.yml)

[Asciidoctor PDF](https://github.com/asciidoctor/asciidoctor-pdf) 互換の AsciiDoc → PDF コンバーターを Go で実装したものです。
Ruby も外部コマンドも不要で、単一バイナリとして Linux / macOS / Windows で動作します。

## インストール

[Releases](https://github.com/Max0n-1027/go-asciidoctor-pdf/releases) から OS とアーキテクチャに合ったアーカイブを
ダウンロードして展開し、`asciidoctor-pdf` (Windows では `asciidoctor-pdf.exe`) を PATH の通った場所に置いてください。
Linux / macOS / Windows それぞれの amd64 と arm64 向けを用意しています。`SHA256SUMS` でファイルを検証できます。

macOS のバイナリは署名していないため、ブラウザでダウンロードした場合は初回実行前に次のコマンドで隔離属性を外してください。

```bash
xattr -d com.apple.quarantine asciidoctor-pdf
```

Go の環境がある場合は `go install` でも入れられます。Go 1.26.8 以降が必要です (Go 1.21 以降なら、必要なツールチェーンが自動で取得されます)。

```bash
go install github.com/Max0n-1027/go-asciidoctor-pdf/cmd/asciidoctor-pdf@latest
```

## ビルド

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/asciidoctor-pdf ./cmd/asciidoctor-pdf
```

他の OS 向けには `GOOS` / `GOARCH` を指定します (例: `GOOS=windows GOARCH=amd64`)。
テーマ・フォント・アイコンはすべてバイナリに埋め込まれます。

リリースと同じ配布物 (全プラットフォームのアーカイブと `SHA256SUMS`) は次のコマンドで `dist/` に作れます。

```bash
scripts/dist.sh
```

## CI とリリース

- **CI** (`.github/workflows/ci.yml`): main への push とプルリクエストごとに、gofmt / go vet / go.mod の整合性を確認し、
  Linux・macOS・Windows でテストと実際の変換を行います。配布物のビルドも確認し、成果物 `dist` として 7 日間保存します。
- **リリース** (`.github/workflows/release.yml`): `v` で始まるタグを push すると、テストの後で全プラットフォームの配布物を作り、
  GitHub リリースに添付します。リリースノートは自動生成で、`v0.2.0-rc.1` のようにハイフンを含むタグはプレリリースになります。

```bash
git tag v0.1.0
```

```bash
git push origin v0.1.0
```

## 使い方

本家の `asciidoctor-pdf` コマンドと同じオプションを受け付けます。

```bash
bin/asciidoctor-pdf document.adoc
```

```bash
bin/asciidoctor-pdf -a pdf-theme=default-with-font-fallbacks -a scripts=cjk -o out.pdf document.adoc
```

主なオプション: `-a name=value`、`-o FILE` (`-` で標準出力)、`-D DIR`、`-B DIR`、`-d DOCTYPE`、`-S SAFE_MODE`、
`--theme THEME`、`-n`、`--failure-level LEVEL`、`-q`、`-v`、`-t`、`-V`。入力に `-` を指定すると標準入力を読みます。

拡張やテンプレートのオプション (`-r`、`-I`、`-T`、`-E` など) は受け付けますが、無視します。

日本語の文書では、組み込みの `default-with-font-fallbacks` テーマ (M+ 1p フォールバック) と `scripts=cjk` を指定してください。

## 構成

| パッケージ | 役割 |
| --- | --- |
| `cmd/asciidoctor-pdf` | コマンドライン |
| `internal/asciidoc` | AsciiDoc パーサーと置換処理 (Asciidoctor の Parser / Substitutors の移植) |
| `internal/converter` | レイアウトエンジン (Asciidoctor PDF の converter.rb の移植) |
| `internal/theme` | テーマ (YAML) ローダー |
| `internal/highlight` | シンタックスハイライター (`rouge` は Rouge、`coderay` は CodeRay の字句解析器を実行し、`rubyast` は両者のコードを解釈する) |
| `internal/hyphen` | ハイフネーション (Text::Hyphen のパターンを使用) |
| `internal/pdf` | PDF ライター、PDF リーダー (ページの取り込みと検証用)、TrueType の解析とサブセット化 |
| `internal/svg` | SVG レンダラー (prawn-svg の移植) |
| `internal/data` | 埋め込みのテーマ・フォント |

`internal/highlight` と `internal/hyphen` のデータは、Ruby の gem から次のスクリプトで作ります。
使い方と gem のバージョンは各ファイルの先頭にあります。ふだんのビルドには不要です。

- `scripts/highlight/rouge.rb`、`scripts/highlight/coderay.rb`
- `scripts/hyphen/export.rb`

## 互換性

Asciidoctor PDF の main ブランチ (コミット `a590aa5`) と Asciidoctor 2.0.23 の動作に合わせています。次の方法で確かめました。

- 本家の spec を Go 版のバイナリに対して実行: 1,984 件が合格。48 件は下の「本家との違い」によるもので、
  309 件は Ruby の API や拡張機能を使うため対象外です
- 文書 315 件 (本家のドキュメント、Git のリリースノートなど) と、テーマ・書式を乱数で組み合わせた文書を両方で変換し、
  描画命令と画素を比較
- 構文木、テーマの読み込み結果、ハイライトの字句、ハイフネーションの位置を本家と比較

リポジトリのテストには、この一部を含めています。`internal/converter/testdata/compat/` の `.txt` は、
本家が出力した PDF から読み取った文字列・図形・画像の位置です。

```bash
go test ./...
```

期待値は、本家の `asciidoctor-pdf` コマンドがある環境で作り直せます。

```bash
go test ./internal/converter -run TestCompat -upstream asciidoctor-pdf
```

### 未対応

- Ruby 製の拡張 (`-r`)、テンプレート (`-T`)、Rouge の独自テーマクラス、PDF 以外の出力形式。asciidoctor-diagram などの拡張機能も使えません
- `optimize` 属性 (Ghostscript による最適化)。指定すると警告を出し、最適化せずに出力します
- 数式 (stem) の組版。本家と同じく、式のソースをそのまま表示します
- 取り込んだ PDF ページ内の、元の文書の他ページを指すリンクと注釈のポップアップ。フォーム (AcroForm) も動作しません
- ハイフネーションの辞書のうち、再配布の条件が合わない言語。使えるのは
  ca、da、de1 (de)、de2、en_uk、en_us (en)、es、et、eu、fi、fr、hu1 (hu)、ia、is、it、la、lt、nl、pl、ru、sv です

### 本家との違い

- フォントは Type0 (CID) 形式で埋め込みます。フォントにない文字は、常に □ で表示します
- `source-highlighter=pygments` の色付けは [chroma](https://github.com/alecthomas/chroma) によるため、Pygments と一部異なります。
  rouge と coderay は本家と同じ字句に分けます
- GIF とインターレース形式の PNG は、追加の gem なしで表示できます
- PDF の Producer と Creator、`-V` の表示、一部のエラーの理由の文は、Go 版のものになります
- 索引の並び順には、ICU の照合規則を使いません
- 本家が異常終了する入力 (特定のキーだけを指定したロール、`transparent` のインライン書式など) も変換できます
- 本家の不具合のうち、次のものは再現しません
  - 枠のあるブロックの中で、透過 PNG の表示が崩れる
  - PDF を背景にしたページに、他のページの文字や画像が混ざる
  - 読み込めないページ背景の後で、本文が左端に寄る
  - `<<<` やページの向きの変更で最初の空ページを置き換えたときや、存在しないページの PDF を表紙に指定したときに、用紙が Letter になる
  - 改ページを挟む abstract の最初の行が消える
  - 数式の `<`、`>`、`&` が文字参照のまま表示される

## ライセンス

本プロジェクトは [MIT License](LICENSE) です。

`internal/asciidoc` は [Asciidoctor](https://github.com/asciidoctor/asciidoctor) の、`internal/converter` と `internal/theme` は
[Asciidoctor PDF](https://github.com/asciidoctor/asciidoctor-pdf) の、`internal/svg` は [prawn-svg](https://github.com/mogest/prawn-svg) の
実装を Go に移植したものです (いずれも MIT License)。
元のライセンス文は [licenses/](licenses/) にあります。

## 同梱している第三者の成果物

- `internal/data/themes/`、`internal/data/fonts/` (Noto Serif / Noto Sans / M+ / Noto Emoji のサブセット、アイコンの旧名対応表):
  Asciidoctor PDF (MIT License) より。フォントのライセンスは `internal/data/fonts/LICENSE-*` を参照
- `internal/data/fonts/icons/`: [prawn-icon](https://github.com/jessedoyle/prawn-icon) 同梱の Font Awesome Free、Foundation Icons、PaymentFont。
  各ディレクトリの `LICENSE` を参照
- `internal/data/fonts/afm/`: Adobe の標準 14 フォントの寸法データ。条件は `MustRead.html` を参照
- `internal/highlight/rouge/data/`: [Rouge](https://github.com/rouge-ruby/rouge) の字句解析器とテーマ。`LICENSE` を参照
- `internal/highlight/coderay/data/`: [CodeRay](https://github.com/rubychan/coderay) の字句解析器 (MIT License)。`LICENSE` を参照
- `internal/hyphen/data/patterns.zip`: [Text::Hyphen](https://github.com/halostatue/text-hyphen) のハイフネーションパターン。
  ライセンスは言語ごとに異なり、各ファイルの先頭にあります
- `testdata/examples/`: Asciidoctor PDF のサンプル (MIT License)
- `testdata/pdf/`: Asciidoctor PDF のテスト用 PDF (MIT License) と、それを Ghostscript で変換・加工したもの
