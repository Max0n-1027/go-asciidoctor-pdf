package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

const usage = `Usage: asciidoctor-pdf [OPTION]... FILE...
Convert the AsciiDoc input FILE(s) to PDF.
Unless specified otherwise, the output is written to a file whose name is derived from the input file.
Application log messages are printed to STDERR.
Example: asciidoctor-pdf input.adoc

    -b, --backend BACKEND            set backend output format: [pdf] (default: pdf)
    -d, --doctype DOCTYPE            document type to use when converting document: [article, book, manpage, inline] (default: article)
    -e, --embedded                   omit the document title unless the showtitle attribute is set (default: false)
    -o, --out-file FILE              output file (default: based on path of input file); use - to output to STDOUT
        --safe                       set safe mode level to safe (default: unsafe)
    -S, --safe-mode SAFE_MODE        set safe mode level explicitly: [unsafe, safe, server, secure] (default: unsafe)
    -s, --no-header-footer           alias of --embedded
    -n, --section-numbers            auto-number section titles
    -a, --attribute name[=value]     a document attribute to set in the form of name, name!, or name=value pair
                                     this attribute takes precedence over the same attribute defined in the source document
                                     unless either the name or value ends in @ (i.e., name@=value or name=value@)
        --theme THEME                the PDF theme to use (shorthand for -a pdf-theme=THEME)
    -B, --base-dir DIR               base directory containing the document and resources (default: directory of source file)
    -R, --source-dir DIR             source root directory (used for calculating path in destination directory)
    -D, --destination-dir DIR        destination output directory (default: directory of source file)
        --failure-level LEVEL        set minimum log level that yields a non-zero exit code: [INFO, WARN, ERROR, FATAL] (default: FATAL)
    -q, --quiet                      silence application log messages (default: false)
    -v, --verbose                    directs application messages logged at DEBUG or INFO level to STDERR (default: false)
        --sourcemap                  add the source location to messages about blocks and table cells
    -t, --timings                    print timings report (default: false)
    -h, --help                       print this help message
    -V, --version                    display the version and runtime environment (or -v if no other flags or arguments)

    -r, -I, -T, -E, -w, --eruby and --trace are accepted for compatibility and ignored.
`

var (
	severityRank = map[string]int{"DEBUG": 0, "INFO": 1, "WARN": 2, "ERROR": 3, "FATAL": 4}
	safeModes    = map[string]int{"unsafe": asciidoc.SafeUnsafe, "safe": asciidoc.SafeSafe, "server": asciidoc.SafeServer, "secure": asciidoc.SafeSecure}
	doctypes     = []string{"article", "book", "manpage", "inline"}
)

type options struct {
	attrs       attributeList
	inputs      []string
	outFile     string
	baseDir     string
	sourceDir   string
	destDir     string
	safe        int
	failLevel   int
	embedded    bool
	quiet       bool
	verbose     bool
	timings     bool
	sourcemap   bool
	showHelp    bool
	showVersion bool
}

// attributeList は指定された順の属性です。同じ名前を再び指定すると、元の位置の値を置き換えます。
type attributeList []attribute

type attribute struct{ name, value string }

func (l *attributeList) set(name, value string) {
	for i := range *l {
		if (*l)[i].name == name {
			(*l)[i].value = value
			return
		}
	}
	*l = append(*l, attribute{name, value})
}

// resolve は属性の指定を対応表にまとめます。同じ属性を設定する指定と解除する指定があれば、後のものを使います。
func (l attributeList) resolve() map[string]string {
	attrs, keys := map[string]string{}, map[string]string{}
	for _, a := range l {
		base := strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(a.name, "@"), "!"), "!"))
		if previous, ok := keys[base]; ok {
			delete(attrs, previous)
		}
		keys[base] = a.name
		attrs[a.name] = a.value
	}
	return attrs
}

// flag はコマンドラインのオプションです。arg は値を取るかどうかを示します。
type flag struct {
	short, long string
	arg         bool
	apply       func(o *options, value string) error
}

var errInvalidArgument = errors.New("invalid argument")

func toggle(field func(o *options) *bool) func(*options, string) error {
	return func(o *options, _ string) error { *field(o) = true; return nil }
}

func text(field func(o *options) *string) func(*options, string) error {
	return func(o *options, value string) error { *field(o) = value; return nil }
}

func ignore(*options, string) error { return nil }

func unsupported(what string) func(*options, string) error {
	return func(_ *options, value string) error {
		fmt.Fprintf(os.Stderr, "asciidoctor: WARNING: %s are not supported; ignoring %s\n", what, value)
		return nil
	}
}

// choose は候補の中から value と一致するもの、または value で始まる唯一のものを返します。
func choose(value string, candidates []string) (string, error) {
	if slices.Contains(candidates, value) {
		return value, nil
	}
	matches := slices.DeleteFunc(slices.Clone(candidates), func(c string) bool { return !strings.HasPrefix(c, value) })
	if value == "" || len(matches) != 1 {
		return "", errInvalidArgument
	}
	return matches[0], nil
}

var flags = []flag{
	{"a", "attribute", true, func(o *options, value string) error {
		if value = strings.TrimRight(value, " \t\r\n"); value != "" && value != "=" {
			name, value, _ := strings.Cut(value, "=")
			o.attrs.set(name, value)
		}
		return nil
	}},
	{"", "theme", true, func(o *options, value string) error { o.attrs.set("pdf-theme", value); return nil }},
	{"b", "backend", true, func(o *options, value string) error { o.attrs.set("backend", value); return nil }},
	{"d", "doctype", true, func(o *options, value string) error {
		doctype, err := choose(value, doctypes)
		o.attrs.set("doctype", doctype)
		return err
	}},
	{"e", "embedded", false, toggle(func(o *options) *bool { return &o.embedded })},
	{"s", "no-header-footer", false, toggle(func(o *options) *bool { return &o.embedded })},
	{"o", "out-file", true, text(func(o *options) *string { return &o.outFile })},
	{"", "safe", false, func(o *options, _ string) error { o.safe = asciidoc.SafeSafe; return nil }},
	{"S", "safe-mode", true, func(o *options, value string) error {
		mode, err := choose(value, []string{"unsafe", "safe", "server", "secure"})
		o.safe = safeModes[mode]
		return err
	}},
	{"n", "section-numbers", false, func(o *options, _ string) error { o.attrs.set("sectnums", ""); return nil }},
	{"B", "base-dir", true, text(func(o *options) *string { return &o.baseDir })},
	{"R", "source-dir", true, text(func(o *options) *string { return &o.sourceDir })},
	{"D", "destination-dir", true, text(func(o *options) *string { return &o.destDir })},
	{"", "failure-level", true, func(o *options, value string) error {
		level, err := choose(strings.ToUpper(value), []string{"INFO", "WARNING", "ERROR", "FATAL"})
		o.failLevel = severityRank[strings.TrimSuffix(level, "ING")]
		return err
	}},
	{"q", "quiet", false, func(o *options, _ string) error { o.quiet, o.verbose = true, false; return nil }},
	{"v", "verbose", false, func(o *options, _ string) error { o.quiet, o.verbose = false, true; return nil }},
	{"", "sourcemap", false, toggle(func(o *options) *bool { return &o.sourcemap })},
	{"t", "timings", false, toggle(func(o *options) *bool { return &o.timings })},
	{"h", "help", false, toggle(func(o *options) *bool { return &o.showHelp })},
	{"V", "version", false, toggle(func(o *options) *bool { return &o.showVersion })},
	{"r", "require", true, func(o *options, value string) error {
		if value == "asciidoctor-pdf" {
			return nil
		}
		return unsupported("Ruby extension libraries")(o, value)
	}},
	{"T", "template-dir", true, unsupported("converter templates")},
	{"E", "template-engine", true, ignore},
	{"I", "load-path", true, ignore},
	{"w", "warnings", false, ignore},
	{"", "eruby", true, ignore},
	{"", "trace", false, ignore},
}

func findShort(name string) *flag {
	for i := range flags {
		if flags[i].short == name {
			return &flags[i]
		}
	}
	return nil
}

// findLong は長い名前のオプションを返します。名前は、一意に決まるところまで省略できます。
func findLong(name string) *flag {
	var found *flag
	for i := range flags {
		switch {
		case flags[i].long == name:
			return &flags[i]
		case !strings.HasPrefix(flags[i].long, name):
		case found != nil:
			return nil
		default:
			found = &flags[i]
		}
	}
	return found
}

func parseArgs(args []string) (*options, error) {
	o := &options{safe: asciidoc.SafeUnsafe, failLevel: severityRank["FATAL"]}
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			o.inputs = append(o.inputs, args...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			o.inputs = append(o.inputs, arg)
			continue
		}
		// 短いオプションは -qv のように並べられ、値は -ofile のように続けて書ける
		for rest := arg; rest != ""; {
			var f *flag
			var value string
			name, inline := rest, false
			if strings.HasPrefix(rest, "--") {
				name, value, inline = strings.Cut(rest, "=")
				f, rest = findLong(name[2:]), ""
			} else {
				name = "-" + rest[1:2]
				f, rest = findShort(name[1:]), rest[2:]
				if f != nil && f.arg {
					value, inline, rest = rest, rest != "", ""
				} else if rest != "" {
					rest = "-" + rest
				}
			}
			switch {
			case f == nil:
				return nil, errors.New("invalid option: " + name)
			case !f.arg && inline:
				return nil, errors.New("needless argument: " + arg)
			case f.arg && !inline:
				if len(args) == 0 {
					return nil, errors.New("option missing argument: " + name)
				}
				value, args = args[0], args[1:]
			}
			if err := f.apply(o, value); err != nil {
				return nil, fmt.Errorf("%w: %s %s", err, name, value)
			}
		}
	}
	return o, nil
}

// expandInputs は入力ファイルの指定を展開し、読み込めるかどうかを確かめます。
func expandInputs(inputs []string) ([]string, error) {
	var files []string
	for _, input := range inputs {
		if input == "-" {
			if len(inputs) > 1 {
				fmt.Fprintf(os.Stderr, "asciidoctor: WARNING: extra arguments detected (unparsed arguments: '%s') or incorrect usage of stdin\n", strings.Join(inputs, "', '"))
				continue
			}
			return inputs, nil
		}
		if _, err := os.Stat(input); err != nil {
			if matches, _ := filepath.Glob(input); len(matches) > 0 {
				files = append(files, matches...)
				continue
			}
		}
		files = append(files, input)
	}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return nil, fmt.Errorf("input file %s is missing", file)
		}
		if mode := info.Mode(); !mode.IsRegular() && mode&os.ModeNamedPipe == 0 {
			kind := "special file"
			if mode.IsDir() {
				kind = "directory"
			}
			return nil, fmt.Errorf("input path %s is a %s, not a file", file, kind)
		}
	}
	return files, nil
}
