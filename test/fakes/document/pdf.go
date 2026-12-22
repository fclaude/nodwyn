// Package document makes the documents tests read: PDFs and Office files
// written by code, so no document of anybody's is in the repository, and the
// hostile ones say what is wrong with them.
package document

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
)

// Text is a string on a page, its left end at X and its baseline at Y, in
// points from the bottom left of a Letter page (612 by 792).
type Text struct {
	X, Y, Size float64
	S          string
}

// Lines sets lines one under the other from the top of a page.
func Lines(lines ...string) []Text {
	var out []Text
	for i, l := range lines {
		out = append(out, Text{X: 72, Y: 720 - 16*float64(i), Size: 11, S: l})
	}
	return out
}

// PDF is a document with one page for each list of texts. An empty list is a
// scan: a page with a picture on it and no text.
func PDF(pages ...[]Text) []byte {
	var b builder
	catalog, tree, font, picture := b.reserve(), b.reserve(), b.reserve(), b.reserve()
	b.set(font, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	b.set(picture, stream("/Type /XObject /Subtype /Image /Width 200 /Height 100 /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /DCTDecode", Scan()))
	var kids []string
	for _, texts := range pages {
		var c strings.Builder
		if len(texts) == 0 {
			c.WriteString("q 400 0 0 200 100 400 cm /Im1 Do Q")
		}
		for _, t := range texts {
			fmt.Fprintf(&c, "BT /F1 %g Tf %g %g Td (%s) Tj ET\n", t.Size, t.X, t.Y, escape(t.S))
		}
		content := b.add(stream("", []byte(c.String())))
		page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> /XObject << /Im1 %d 0 R >> >> >>", tree, content, font, picture))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
	}
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	return b.bytes(catalog, "")
}

// Picture is a document of one page, a JPEG of the given size over all of it:
// what a scanner makes.
func Picture(jpeg []byte, width, height int) []byte {
	var b builder
	catalog, tree := b.reserve(), b.reserve()
	picture := b.add(stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode", width, height), jpeg))
	content := b.add(stream("", []byte("q 612 0 0 792 0 0 cm /Im1 Do Q")))
	page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /XObject << /Im1 %d 0 R >> >> >>", tree, content, picture))
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	return b.bytes(catalog, "")
}

// Form is a one-page form whose Name field was filled in with answer: the
// answer is in the field, not on the page.
func Form(answer string) []byte {
	var b builder
	catalog, tree, page, font, field := b.reserve(), b.reserve(), b.reserve(), b.reserve(), b.reserve()
	b.set(font, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	content := b.add(stream("", []byte("BT /F1 11 Tf 72 700 Td (Name:) Tj ET")))
	look := b.add(stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 200 20] /Resources << /Font << /F1 %d 0 R >> >>", font),
		[]byte("/Tx BMC BT /F1 11 Tf 2 5 Td ("+escape(answer)+") Tj ET EMC")))
	b.set(field, fmt.Sprintf("<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (%s) /Rect [120 695 320 715] /F 4 /P %d 0 R /DA (/F1 11 Tf) /AP << /N %d 0 R >> >>", escape(answer), page, look))
	b.set(page, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> /Annots [%d 0 R] >>", tree, content, font, field))
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /AcroForm << /Fields [%d 0 R] /DR << /Font << /F1 %d 0 R >> >> >> >>", tree, field, font))
	return b.bytes(catalog, "")
}

// Locked is a document encrypted with a password nobody has.
func Locked() []byte {
	var b builder
	catalog, tree, page := b.reserve(), b.reserve(), b.reserve()
	b.set(page, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] >>", tree))
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	key := strings.Repeat("a1", 32)
	lock := b.add(fmt.Sprintf("<< /Filter /Standard /V 2 /R 3 /Length 128 /P -44 /O <%s> /U <%s> >>", key, key))
	return b.bytes(catalog, fmt.Sprintf(" /Encrypt %d 0 R /ID [<%s> <%s>]", lock, key[:32], key[:32]))
}

// Endless is a document of one page that would take years to read: forms
// that each draw the next ten times over, and the last a line of text.
func Endless() []byte {
	var b builder
	catalog, tree, page, font := b.reserve(), b.reserve(), b.reserve(), b.reserve()
	b.set(font, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	last := b.add(stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R >> >>", font), []byte("BT /F1 11 Tf 72 700 Td (again) Tj ET")))
	for range 10 {
		last = b.add(stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /XObject << /X %d 0 R >> >>", last), []byte(strings.Repeat("/X Do\n", 10))))
	}
	content := b.add(stream("", []byte("/X Do")))
	b.set(page, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /XObject << /X %d 0 R >> >> >>", tree, content, last))
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	return b.bytes(catalog, "")
}

// Bomb is a document of a few hundred KB whose one page unpacks to size
// bytes of instructions, each a letter of text.
func Bomb(size int) []byte {
	var b builder
	catalog, tree, page, font := b.reserve(), b.reserve(), b.reserve(), b.reserve()
	b.set(font, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	letter := "(a) Tj\n"
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	_, _ = z.Write([]byte("BT /F1 11 Tf 72 700 Td\n" + strings.Repeat(letter, size/len(letter)) + "ET"))
	_ = z.Close()
	content := b.add(stream("/Filter /FlateDecode", packed.Bytes()))
	b.set(page, fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>", tree, content, font))
	b.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	return b.bytes(catalog, "")
}

// Scan is a small grey JPEG, 200 by 100: a picture of a page.
func Scan() []byte {
	img := image.NewGray(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			shade := uint8(255)
			if (x/8+y/8)%2 == 0 {
				shade = 40
			}
			img.SetGray(x, y, color.Gray{Y: shade})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		panic(err) // a fixed picture in memory
	}
	return b.Bytes()
}

// builder numbers a PDF's objects and writes them with their table.
type builder struct{ objects []string }

func (b *builder) reserve() int { return b.add("null") }

func (b *builder) add(body string) int {
	b.objects = append(b.objects, body)
	return len(b.objects)
}

func (b *builder) set(n int, body string) { b.objects[n-1] = body }

func (b *builder) bytes(root int, trailer string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(b.objects))
	for i, o := range b.objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(b.objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(b.objects)+1, root, trailer, xref)
	return out.Bytes()
}

func stream(dict string, body []byte) string {
	return fmt.Sprintf("<< /Length %d %s >>\nstream\n%s\nendstream", len(body), dict, body)
}

func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s)
}
