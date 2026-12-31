// asciidoctor-pdf は AsciiDoc 文書を PDF に変換するコマンドです。
// Asciidoctor PDF (Ruby) のコマンドラインと同じオプションを受け付けます。
package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/converter"
)

// toolVersion はこのツールのバージョンです。リリース時は -ldflags "-X main.toolVersion=..." で上書きします。
var toolVersion = "dev"

// logger はメッセージを標準エラー出力に書き、最も重大なメッセージの水準を記録します。
type logger struct {
	level int
	max   int
}

var severityLabel = map[string]string{"WARN": "WARNING", "FATAL": "FAILED"}

func (l *logger) Log(severity, msg string) {
	rank := severityRank[severity]
	l.max = max(l.max, rank)
	if rank < l.level {
		return
	}
	if label, ok := severityLabel[severity]; ok {
		severity = label
	}
	fmt.Fprintf(os.Stderr, "asciidoctor: %s: %s\n", severity, msg)
}

func printVersion() {
	fmt.Printf("Asciidoctor PDF %s (go-asciidoctor-pdf %s) using Asciidoctor %s compatible parser [https://asciidoctor.org]\n", converter.Version, toolVersion, asciidoc.Version)
	fmt.Printf("Runtime Environment (%s %s/%s)\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	o, err := parseArgs(args)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "asciidoctor: %v\n", err)
		fmt.Print(usage)
		return 1
	case o.showHelp:
		fmt.Print(usage)
		return 0
	case o.showVersion || o.verbose && len(o.inputs) == 0:
		printVersion()
		return 0
	case len(o.inputs) == 0:
		fmt.Fprint(os.Stderr, usage)
		return 1
	}
	log := &logger{level: severityRank["WARN"]}
	if o.quiet {
		log.level = severityRank["FATAL"] + 1
	} else if o.verbose {
		log.level = severityRank["DEBUG"]
	}
	if _, ok := os.LookupEnv("IGNORE_SOURCE_DATE_EPOCH"); ok {
		os.Unsetenv("SOURCE_DATE_EPOCH")
	}
	inputs, err := expandInputs(o.inputs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "asciidoctor: FAILED: %v\n", err)
		return 1
	}
	for _, input := range inputs {
		if err := convert(input, len(inputs) == 1, o, log); err != nil {
			fmt.Fprintf(os.Stderr, "asciidoctor: FAILED: %v\n", err)
			return 1
		}
	}
	if log.max >= o.failLevel {
		return 1
	}
	return 0
}

// convert は 1 つの入力を変換します。only は、入力が 1 つだけであることを示します。
func convert(input string, only bool, o *options, log *logger) error {
	start := time.Now()
	outFile := o.outFile
	if outFile == "" && only {
		if info, err := os.Stat(input); input == "-" || err == nil && info.Mode()&os.ModeNamedPipe != 0 {
			outFile = "-"
		}
	}
	conv := converter.New(log.Log)
	conv.Verbose = o.verbose
	doc, err := parse(input, outFile, o, conv, log)
	if err != nil {
		return err
	}
	target := ""
	if outFile != "-" {
		if target, err = o.target(input, outFile, doc); err != nil {
			return err
		}
		if doc.Safe < asciidoc.SafeServer {
			doc.Attributes["outfile"], doc.Attributes["outdir"] = target, filepath.Dir(target)
		}
	}
	parsed := time.Now()
	out, err := conv.Convert(doc)
	if err != nil {
		return err
	}
	converted := time.Now()
	var buf bytes.Buffer
	if _, err := out.WriteTo(&buf); err != nil {
		return err
	}
	if target == "" {
		_, err = os.Stdout.Write(buf.Bytes())
	} else {
		err = os.WriteFile(target, buf.Bytes(), 0o644)
		if err == nil && doc.HasAttr("pdfmark") {
			err = os.WriteFile(target+"mark", []byte(conv.Pdfmark(doc)), 0o644)
		}
	}
	if err != nil {
		return err
	}
	if o.timings {
		fmt.Fprintf(os.Stderr, "Input file: %s\n", input)
		fmt.Fprintf(os.Stderr, "  Time to read and parse source: %.5f\n", parsed.Sub(start).Seconds())
		fmt.Fprintf(os.Stderr, "  Time to convert document: %.5f\n", converted.Sub(parsed).Seconds())
		fmt.Fprintf(os.Stderr, "  Total time (read, parse and convert): %.5f\n", converted.Sub(start).Seconds())
	}
	return nil
}

// parse は入力を読み込んで解析します。
func parse(input, outFile string, o *options, conv *converter.Converter, log *logger) (*asciidoc.Document, error) {
	attrs := o.attrs.resolve()
	if backend, ok := attrs["backend"]; ok && backend != "pdf" {
		return nil, fmt.Errorf("missing converter for backend '%s'. Processing aborted.", backend)
	}
	opts := asciidoc.Options{
		Attributes: attrs, BaseDir: o.baseDir, Safe: o.safe, Embedded: o.embedded, Sourcemap: o.sourcemap, Logger: log, Inline: conv,
	}
	if outFile != "-" {
		opts.OutputFile = outFile
	}
	var src []byte
	var err error
	if input == "-" {
		src, err = io.ReadAll(os.Stdin)
	} else {
		opts.InputFile = input
		src, err = os.ReadFile(input)
	}
	if err != nil {
		return nil, err
	}
	return asciidoc.Parse(string(src), opts)
}

// target は出力ファイルのパスを決め、その親ディレクトリを作ります。
// 相対パスは --base-dir (なければ現在のディレクトリ) を基準とし、safe モード以上ではその外に出力できません。
func (o *options) target(input, outFile string, doc *asciidoc.Document) (string, error) {
	source := ""
	if input != "-" {
		var err error
		if source, err = filepath.Abs(input); err != nil {
			return "", err
		}
	}
	base, err := filepath.Abs(o.baseDir)
	if err != nil {
		return "", err
	}
	name := cmp.Or(outFile, doc.Attr("docname")+doc.OutfileSuffix())
	target := ""
	// dest はコマンドラインで指定された出力先で、safe モードではこの位置を検査する
	dest, checked := "", ""
	switch {
	case o.destDir != "":
		if dest, err = o.mirrorDir(source); err != nil {
			return "", err
		}
		checked = resolve(base, dest)
		target = resolve(checked, name)
	case outFile != "":
		dest = outFile
		target = resolve(base, outFile)
		checked = target
	default:
		target = filepath.Join(filepath.Dir(source), name)
	}
	if _, inside := relative(base, checked); dest != "" && !inside && doc.Safe >= asciidoc.SafeSafe {
		return "", fmt.Errorf("to_dir %s is outside of jail: %s (disallowed in safe mode)", dest, base)
	}
	if target == source {
		return "", fmt.Errorf("input file and output file cannot be the same: %s", target)
	}
	return target, os.MkdirAll(filepath.Dir(target), 0o755)
}

// mirrorDir は出力先のディレクトリを返します。--source-dir があれば、その下のディレクトリの構成を出力先でも保ちます。
func (o *options) mirrorDir(source string) (string, error) {
	if o.sourceDir == "" || source == "" {
		return o.destDir, nil
	}
	root, err := filepath.Abs(o.sourceDir)
	if err != nil {
		return "", err
	}
	if rel, inside := relative(root, filepath.Dir(source)); inside {
		return filepath.Join(o.destDir, rel), nil
	}
	return o.destDir, nil
}

// resolve は name を、相対パスなら dir を基準に絶対パスにします。
func resolve(dir, name string) string {
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	return filepath.Clean(name)
}

// relative は dir から見た path の相対パスと、path が dir の中にあるかどうかを返します。
func relative(dir, path string) (rel string, inside bool) {
	rel, err := filepath.Rel(dir, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
