package pdfkern_test

import (
	"bytes"
	"fmt"

	"github.com/pdfkern/pdfkern-go"
)

func Example() {
	pdf := pdfkern.New("P", "mm", "A4", "testdata")
	pdf.AddUTF8Font("dejavu", "", "DejaVuSans.ttf")
	pdf.SetFont("dejavu", "", 14)
	pdf.AddPage()
	pdf.Cell(0, 10, "Grüße, Привет")
	pdf.Ln(12)
	pdf.MultiCell(80, 6, "A longer text is broken in lines at the width of its cell.", "", "L", false)

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil { // also has every error from before
		fmt.Println(err)
		return
	}

	// Draw on a page of an existing PDF, and lock the result.
	form, err := pdfkern.Open(out.Bytes())
	if err != nil {
		fmt.Println(err)
		return
	}
	filled := pdfkern.New("P", "mm", "A4", "")
	page, err := filled.ImportPage(form, 1)
	if err != nil {
		fmt.Println(err)
		return
	}
	width, height := page.Size()
	filled.AddPageSize(width, height)
	filled.UseTemplate(page, 0, 0, 0, 0)
	filled.SetFont("Helvetica", "B", 12)
	filled.Text(20, 100, "Approved")
	filled.SetProtection(pdfkern.Protection{OwnerPassword: "secret", Permissions: pdfkern.PermPrint})
	fmt.Println(filled.Output(&out), form.PageCount())
	// Output: <nil> 1
}

func ExampleTable() {
	pdf := pdfkern.New("P", "mm", "A4", "")
	pdf.SetFont("Helvetica", "", 11)
	pdf.AddPage()

	table := pdf.NewTable(0, 0, 25) // the columns with 0 share the rest by their text
	table.HeaderStyle = pdfkern.CellStyle{Style: "B", Fill: pdfkern.RGB(40, 60, 90), Color: pdfkern.RGB(255, 255, 255)}
	table.Columns = []pdfkern.CellStyle{{}, {}, {Align: "R"}}
	table.AddHeader("Item", "Description", "Price")
	table.AddRow("Paper", "A4, white", 4.5)
	table.AddRow("Ink", pdfkern.TableCell{Runs: []pdfkern.Run{{Text: "Black, "}, {Text: "new", Style: "B"}}}, 12)
	table.AddStyledRow(pdfkern.CellStyle{Style: "B"}, pdfkern.TableCell{Text: "Sum", ColSpan: 2}, 16.5)
	table.Draw()

	fmt.Println(pdf.Output(&bytes.Buffer{}))
	// Output: <nil>
}
