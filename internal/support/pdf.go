package support

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"time"
)

// PDF is a minimal text-only PDF document builder (Helvetica, A4 portrait)
// used for the patch panel port Letter of Authority. It produces a plain,
// universally readable PDF without external dependencies.
type PDF struct {
	pages   [][]string // content operators per page
	current []string
	y       float64
}

const (
	pdfPageWidth  = 595.28
	pdfPageHeight = 841.89
	pdfMargin     = 50.0
	pdfLeading    = 14.0
	pdfMaxChars   = 95 // characters per line at 10pt Helvetica
)

// NewPDF creates an empty document.
func NewPDF() *PDF {
	p := &PDF{y: pdfPageHeight - pdfMargin}
	p.current = []string{}
	return p
}

func pdfEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	// strip characters outside Latin-1 / the WinAnsi subset we rely on
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32 && r != '\t':
		case r > 126 && r < 160:
			b.WriteRune('?')
		case r == '—':
			b.WriteString("-")
		case r == '–':
			b.WriteString("-")
		case r > 255:
			b.WriteRune('?') // non-Latin-1 text is not representable in the base fonts
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (p *PDF) newline() {
	p.y -= pdfLeading
	if p.y < pdfMargin {
		p.pages = append(p.pages, p.current)
		p.current = []string{}
		p.y = pdfPageHeight - pdfMargin
	}
}

// Text adds a wrapped line of regular text.
func (p *PDF) Text(s string) {
	for _, line := range wrap(s, pdfMaxChars) {
		p.current = append(p.current, fmt.Sprintf("BT /F1 10 Tf %.2f %.2f Td (%s) Tj ET", pdfMargin, p.y, pdfEscape(line)))
		p.newline()
	}
}

// Bold adds a wrapped line of bold text.
func (p *PDF) Bold(s string) {
	for _, line := range wrap(s, pdfMaxChars) {
		p.current = append(p.current, fmt.Sprintf("BT /F2 10 Tf %.2f %.2f Td (%s) Tj ET", pdfMargin, p.y, pdfEscape(line)))
		p.newline()
	}
}

// Heading adds a larger bold heading.
func (p *PDF) Heading(s string) {
	p.current = append(p.current, fmt.Sprintf("BT /F2 14 Tf %.2f %.2f Td (%s) Tj ET", pdfMargin, p.y, pdfEscape(s)))
	p.newline()
}

// Blank adds an empty line.
func (p *PDF) Blank() { p.newline() }

// Rule draws a horizontal line.
func (p *PDF) Rule() {
	p.current = append(p.current, fmt.Sprintf("0.5 w %.2f %.2f m %.2f %.2f l S", pdfMargin, p.y+4, pdfPageWidth-pdfMargin, p.y+4))
	p.newline()
}

// KV writes a bold label followed by a regular value on the same line.
func (p *PDF) KV(label, value string) {
	p.current = append(p.current, fmt.Sprintf("BT /F2 10 Tf %.2f %.2f Td (%s) Tj ET", pdfMargin+20, p.y, pdfEscape(label)))
	for i, line := range wrap(value, pdfMaxChars-25) {
		x := pdfMargin + 220
		if i > 0 {
			p.newline()
		}
		p.current = append(p.current, fmt.Sprintf("BT /F1 10 Tf %.2f %.2f Td (%s) Tj ET", x, p.y, pdfEscape(line)))
	}
	p.newline()
}

func wrap(s string, max int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := words[0]
		for _, w := range words[1:] {
			if len(line)+1+len(w) > max {
				out = append(out, line)
				line = w
				continue
			}
			line += " " + w
		}
		out = append(out, line)
	}
	return out
}

// Bytes renders the document.
func (p *PDF) Bytes() []byte {
	if len(p.current) > 0 || len(p.pages) == 0 {
		p.pages = append(p.pages, p.current)
	}
	var objs []string
	add := func(body string) int {
		objs = append(objs, body)
		return len(objs)
	}
	catalogID := add("") // placeholder, fixed below
	pagesID := add("")
	fontRegular := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	fontBold := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	var pageIDs []int
	for _, ops := range p.pages {
		content := strings.Join(ops, "\n")
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write([]byte(content))
		_ = zw.Close()
		streamID := add(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n", buf.Len()) + string(buf.Bytes()) + "\nendstream")
		pageID := add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> /Contents %d 0 R >>", pagesID, pdfPageWidth, pdfPageHeight, fontRegular, fontBold, streamID))
		pageIDs = append(pageIDs, pageID)
	}
	kids := make([]string, len(pageIDs))
	for i, id := range pageIDs {
		kids[i] = fmt.Sprintf("%d 0 R", id)
	}
	objs[catalogID-1] = fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)
	objs[pagesID-1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pageIDs))
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs)+1)
	for i, body := range objs {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info << /Producer (IXP Manager) /CreationDate (D:%s) >> >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, catalogID, time.Now().UTC().Format("20060102150405"), xref)
	return out.Bytes()
}
