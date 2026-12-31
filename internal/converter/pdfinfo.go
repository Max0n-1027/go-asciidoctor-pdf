package converter

import (
	"fmt"
	"strings"
	"time"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// producerName は PDF に記録するソフトウェアの名前です。
const producerName = "go-asciidoctor-pdf"

func pdfDate(t time.Time) string {
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	return fmt.Sprintf("(D:%s%s%02d'%02d')", t.Format("20060102150405"), sign, off/3600, off%3600/60)
}

// parseDocTime は日時の属性を解析します。解析できなければ現在時刻を返します。
func (c *Converter) parseDocTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05 MST", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return c.now
}

// documentAuthor は PDF に記録する著者名を返します。
func documentAuthor(doc *asciidoc.Document) (string, bool) {
	names := []string{"authors", "author"}
	if doc.AttributeLocked("author") && !doc.AttributeLocked("authors") {
		names = []string{"author"}
	}
	for _, name := range names {
		if v, ok := doc.Attributes[name]; ok {
			return sanitize(v), true
		}
	}
	return "", false
}

func (c *Converter) buildPDFInfo(doc *asciidoc.Document) {
	info := &c.pdf.Info
	add := func(key, value string) { *info = append(*info, pdf.InfoEntry{Key: key, Value: value}) }
	addAttr := func(key, name string) bool {
		v, ok := doc.Attributes[name]
		if ok {
			add(key, sanitize(v))
		}
		return ok
	}
	if title := doctitle(doc); title != "" {
		add("Title", sanitize(title))
	}
	author, ok := documentAuthor(doc)
	if ok {
		add("Author", author)
	}
	addAttr("Subject", "subject")
	addAttr("Keywords", "keywords")
	if !addAttr("Creator", "publisher") {
		add("Creator", author)
	}
	hasProducer := addAttr("Producer", "producer")
	if doc.HasAttr("reproducible") {
		if !hasProducer {
			add("Producer", producerName)
		}
		return
	}
	if !hasProducer {
		add("Producer", producerName+" (Asciidoctor PDF "+Version+" compatible)")
	}
	*info = append(*info, pdf.InfoEntry{Key: "ModDate", Value: pdfDate(c.parseDocTime(doc.Attr("docdatetime"))), Raw: true},
		pdf.InfoEntry{Key: "CreationDate", Value: pdfDate(c.parseDocTime(doc.Attr("localdatetime"))), Raw: true})
}

// Pdfmark は文書の情報を、Ghostscript などで使う pdfmark の形式で返します。
func (c *Converter) Pdfmark(doc *asciidoc.Document) string {
	attr := func(name string) string {
		if v, ok := doc.Attributes[name]; ok {
			return pdf.TextString(sanitize(v))
		}
		return "null"
	}
	modified, created := time.Unix(0, 0).UTC(), time.Unix(0, 0).UTC()
	if !doc.HasAttr("reproducible") {
		modified, created = c.parseDocTime(doc.Attr("docdatetime")), c.parseDocTime(doc.Attr("localdatetime"))
	}
	title := doc.Attr("untitled-label")
	if doc.HasHeader() {
		title = doc.Title()
	}
	author := "null"
	if v, ok := documentAuthor(doc); ok {
		author = pdf.TextString(v)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[ /Title %s\n", pdf.TextString(sanitize(title)))
	for _, entry := range [][2]string{
		{"Author", author},
		{"Subject", attr("subject")},
		{"Keywords", attr("keywords")},
		{"ModDate", pdfDate(modified)},
		{"CreationDate", pdfDate(created)},
		{"Creator", pdf.TextString(producerName + " (Asciidoctor PDF " + Version + " compatible)")},
		{"Producer", attr("publisher")},
	} {
		fmt.Fprintf(&b, "  /%s %s\n", entry[0], entry[1])
	}
	b.WriteString("  /DOCINFO pdfmark\n")
	return b.String()
}
