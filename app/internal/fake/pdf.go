package fake

import (
	"bytes"
	"fmt"
)

// demoPDF has four pages, a link to the web and one to its last page. Its font isn't in it, as in many real ones.
func demoPDF() []byte {
	const pages = 4
	var b bytes.Buffer
	var at []int
	obj := func(s string) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 5+2*i)
	}
	obj("<</Type/Catalog/Pages 2 0 R>>")
	obj(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", pages, kids))
	obj("<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>")
	obj("<</Type/Font/Subtype/Type1/BaseFont/Helvetica-Bold>>")
	for i := range pages {
		links := ""
		if i == 0 {
			links = fmt.Sprintf("/Annots[<</Type/Annot/Subtype/Link/Border[0 0 0]/Rect[72 596 260 614]/A<</S/URI/URI(https://example.com/payments)>>>> <</Type/Annot/Subtype/Link/Border[0 0 0]/Rect[72 572 260 590]/Dest[%d 0 R/Fit]>>]", 5+2*(pages-1))
		}
		obj(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources<</Font<</F1 3 0 R/F2 4 0 R>>>>/Contents %d 0 R%s>>", 6+2*i, links))
		s := fmt.Sprintf("0.18 0.42 0.61 rg 72 706 468 4 re f 0.1 0.15 0.22 rg BT /F2 24 Tf 72 724 Td (Checkout bug, part %d) Tj /F1 12 Tf 0 -48 Td 18 TL (Two orders were charged twice when the page was reloaded while paying.) Tj T* (Each payment now has a key of its own, so a second try finds the first.) Tj T* T* ", i+1)
		if i == 0 {
			s += "0.18 0.42 0.61 rg (How the payments work) Tj 0 -24 Td (Go to the last page) Tj 0.1 0.15 0.22 rg "
		}
		s += "ET"
		for j, h := range []int{60, 110, 80, 150, 40, 95} {
			s += fmt.Sprintf(" 0.%d 0.62 0.7 rg %d 300 50 %d re f", 3+j%2*2, 90+j*72, h+i*20)
		}
		obj(fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(s), s))
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, n := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return b.Bytes()
}
