package converter_test

import (
	"bufio"
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// upstream を指定すると、本家の Asciidoctor PDF で変換した結果から期待値を作り直します。
//
//	go test ./internal/converter -run TestCompat -upstream asciidoctor-pdf
var upstream = flag.String("upstream", "", "command of the original Asciidoctor PDF that rewrites the expected files")

// TestCompat は、testdata/compat の文書を変換した結果を、本家の出力から読み取った内容と比べます。
// 期待値のファイル (.txt) には、警告と、各ページの文字列・図形・画像の位置・色・フォントが並びます。
func TestCompat(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("testdata", "compat"))
	if err != nil {
		t.Fatal(err)
	}
	docs, err := filepath.Glob(filepath.Join(dir, "*.adoc"))
	if err != nil || len(docs) == 0 {
		t.Fatalf("no documents found: %v", err)
	}
	for _, doc := range docs {
		t.Run(strings.TrimSuffix(filepath.Base(doc), ".adoc"), func(t *testing.T) {
			t.Parallel()
			golden := strings.TrimSuffix(doc, ".adoc") + ".txt"
			if *upstream != "" {
				writeExpected(t, doc, golden)
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			out, log := convertFile(t, doc, nil)
			compareLines(t, describe(t, out, log.messages, dir), strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"))
		})
	}
}

// writeExpected は本家で doc を変換し、結果を golden に書き出します。
func writeExpected(t *testing.T, doc, golden string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out.pdf")
	args := append(strings.Fields(*upstream), "-o", out, doc)
	cmd := exec.Command(args[0], args[1:]...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, &stderr)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for sc := bufio.NewScanner(&stderr); sc.Scan(); {
		messages = append(messages, strings.Replace(strings.TrimPrefix(sc.Text(), "asciidoctor: "), "WARNING: ", "WARN: ", 1))
	}
	lines := describe(t, data, messages, filepath.Dir(doc))
	if err := os.WriteFile(golden, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// describe は警告と PDF の内容を、1 行に 1 つずつ書き出します。
func describe(t *testing.T, data []byte, messages []string, dir string) []string {
	t.Helper()
	var lines []string
	for _, m := range messages {
		// INFO は本家では -v を付けたときだけ表示される
		if !strings.HasPrefix(m, "INFO: ") {
			// Windows ではパスの区切りをそろえる
			lines = append(lines, "log "+strings.ReplaceAll(filepath.ToSlash(m), filepath.ToSlash(dir), "{dir}"))
		}
	}
	r, err := pdf.OpenReader(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.NumPages() {
		w, h := r.PageSize(i)
		lines = append(lines, fmt.Sprintf("page %d %s %s", i+1, num(w), num(h)))
		marks, err := r.Marks(i)
		if err != nil {
			t.Fatalf("page %d: %v", i+1, err)
		}
		for _, m := range joinText(marks) {
			if m.Kind == pdf.MarkText {
				m = normalizeSpace(m)
			}
			line := fmt.Sprintf("%s %s %s %s %s", m.Kind, num(m.X), num(m.Y), num(m.W), num(m.H))
			switch m.Kind {
			case pdf.MarkText:
				line += fmt.Sprintf(" %s %s %q", m.Color, m.Font, m.Text)
			case pdf.MarkFill:
				line += " " + m.Color
			case pdf.MarkStroke:
				line += " " + m.Color + " " + num(m.Line)
			}
			lines = append(lines, line)
		}
	}
	return lines
}

// normalizeSpace は、紙面に現れない空白の違いを取り除きます。
// 両端揃えの行末の空白は幅が、空白だけの文字列は色が、本家と異なることがあります。
func normalizeSpace(m pdf.Mark) pdf.Mark {
	if strings.HasSuffix(m.Text, " ") {
		m.W = 0
	}
	if strings.Trim(m.Text, " \u00a0") == "" {
		m.Color = "-"
	}
	return m
}

func num(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100+0, 'f', -1, 64)
}

// joinText は、同じ書式で隙間なく続く文字列を 1 つにまとめます。
// 本家はフォントのサブセットを分割するので、同じ行でも文字列の区切りが異なることがあります。
func joinText(marks []pdf.Mark) []pdf.Mark {
	var out []pdf.Mark
	for _, m := range marks {
		if m.Kind == pdf.MarkText && len(out) > 0 {
			prev := &out[len(out)-1]
			joined := prev.Kind == m.Kind && prev.Font == m.Font && prev.Color == m.Color && prev.H == m.H && prev.Y == m.Y
			if joined && math.Abs(prev.X+prev.W-m.X) < 0.05 {
				prev.W = m.X + m.W - prev.X
				prev.Text += m.Text
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// tolerance は数値の違いの許容範囲です。本家とは座標の丸め方が異なります。
const tolerance = 0.03

// compareLines は、行ごとに数値の丸めを許して比べ、違いの始まりを報告します。
func compareLines(t *testing.T, got, want []string) {
	t.Helper()
	failures := 0
	for i := range max(len(got), len(want)) {
		g, w := lineAt(got, i), lineAt(want, i)
		if sameLine(g, w) {
			continue
		}
		t.Errorf("line %d:\n got %s\nwant %s", i+1, g, w)
		if failures++; failures == 8 {
			t.Fatal("too many differences")
		}
	}
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "(none)"
}

func sameLine(a, b string) bool {
	if a == b {
		return true
	}
	fa, fb := strings.Fields(a), strings.Fields(b)
	return len(fa) == len(fb) && slices.EqualFunc(fa, fb, func(x, y string) bool {
		if x == y {
			return true
		}
		vx, errX := strconv.ParseFloat(x, 64)
		vy, errY := strconv.ParseFloat(y, 64)
		return cmp.Or(errX, errY) == nil && math.Abs(vx-vy) <= tolerance
	})
}
