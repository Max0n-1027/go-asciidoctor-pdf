package rouge

import (
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

var (
	consoleSnipRx    = rubyast.NewRegex(`\A\s*(?:<[.]+>|[.]+)\s*\z`, 0)
	consoleCommentRx = rubyast.NewRegex(`\A\s*?#`, 0)
	irbPromptRx      = rubyast.NewRegex(`^.*?((irb|pry).*?[>"*]|[>"*]>)`, 0)
)

// lexConsole は端末の操作記録を、プロンプト、コマンド、出力に分けて解析します (console と irb)。
func lexConsole(l *Lexer, text string, output func(kind, text string)) {
	c := l.console()
	c.lang.reset()
	c.out.reset()
	for text != "" {
		line, rest, found := strings.Cut(text, "\n")
		if found {
			line += "\n"
		}
		c.line(line, output)
		text = rest
	}
}

type console struct {
	lang, out     *Lexer
	prompt, error *rubyast.Regex
	comments      bool
}

// console はオプションから解析の方法を決めます。
func (l *Lexer) console() *console {
	if l.class.name == "IRBLexer" {
		return &console{lang: classByName("Ruby").new(l.options), out: classByName("IRBOutputLexer").new(l.options), prompt: irbPromptRx, comments: true}
	}
	c := &console{
		lang: l.lexerOption("lang", func() *Lexer { return classByName("Shell").new(l.options) }),
		out:  l.lexerOption("output", func() *Lexer { return classByName("PlainText").new(Options{"token": "Generic.Output"}) }),
	}
	prompts := l.listOption("prompt")
	comments, given := l.boolOption("comments")
	if given {
		c.comments = comments
	} else {
		c.comments = len(prompts) > 0 && !slices.Contains(prompts, "#")
	}
	ends := slices.DeleteFunc(slices.Clone(prompts), func(s string) bool { return s == "" })
	if len(prompts) == 0 {
		ends = []string{"$", "#", ">", ";"}
		if c.comments {
			ends = []string{"$", ">", ";"}
		}
	}
	prefix := `(?m-ix:.*?)`
	if c.comments {
		prefix = `[^<#]*?`
	}
	c.prompt = rubyast.NewRegex(`^`+prefix+`(?:`+alternatives(ends)+`)`, 0)
	if errors := l.listOption("error"); len(errors) > 0 {
		c.error = rubyast.NewRegex(`^(?:`+alternatives(errors)+`)`, 0)
	}
	return c
}

func alternatives(words []string) string {
	escaped := make([]string, len(words))
	for i, word := range words {
		escaped[i] = rubyast.EscapeRegex(word)
	}
	return strings.Join(escaped, "|")
}

func (c *console) line(line string, output func(kind, text string)) {
	if consoleSnipRx.Match(line) != nil {
		c.out.reset()
		c.lang.reset()
		output("Comment", line)
		return
	}
	if m := c.prompt.Match(line); m != nil {
		c.out.reset()
		output("Generic.Prompt", m.String())
		command := string([]rune(line)[m.Start()+m.Len():])
		body := strings.TrimLeft(command, " \t\r\n\f\v")
		if space := command[:len(command)-len(body)]; space != "" {
			output("Text.Whitespace", space)
		}
		c.lang.continueLex(body, output)
		return
	}
	switch {
	case c.comments && consoleCommentRx.Match(line) != nil:
		c.out.reset()
		c.lang.reset()
		output("Comment", line)
	case c.error != nil && c.error.Match(line) != nil:
		c.out.reset()
		c.lang.reset()
		output("Generic.Error", line)
	default:
		c.lang.reset()
		c.out.continueLex(line, output)
	}
}
