package files

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/xuri/excelize/v2"
)

func buildWorkbook(t *testing.T, build func(x *excelize.File)) []byte {
	t.Helper()
	x := excelize.NewFile()
	defer func() { _ = x.Close() }()
	build(x)
	buf, err := x.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func parseSheet(t *testing.T, data []byte) sheetData {
	t.Helper()
	out, err := sheet{}.produce(context.Background(), "", source{Name: "a.xlsx", Content: data})
	if err != nil {
		t.Fatal(err)
	}
	if out.Type != "application/json" {
		t.Fatalf("content type %q", out.Type)
	}
	var d sheetData
	if err := json.Unmarshal(out.Body, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSheetValuesStylesMerges(t *testing.T) {
	data := buildWorkbook(t, func(x *excelize.File) {
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(x.SetSheetName("Sheet1", "销售"))
		must(x.SetCellValue("销售", "A1", "季度汇总"))
		must(x.MergeCell("销售", "A1", "C1"))
		head, err := x.NewStyle(&excelize.Style{
			Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
			Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1D6F42"}}, Alignment: &excelize.Alignment{Horizontal: "center"},
		})
		must(err)
		must(x.SetCellStyle("销售", "A1", "C1", head))
		must(x.SetCellValue("销售", "A2", 3))
		must(x.SetCellValue("销售", "B2", 4))
		// 和 openpyxl 一样只写公式、不写缓存值。
		must(x.SetCellFormula("销售", "C2", "A2+B2"))
		_, err = x.NewSheet("隐藏")
		must(err)
		must(x.SetSheetVisible("隐藏", false))
		_, err = x.NewSheet("备注")
		must(err)
		must(x.SetCellValue("备注", "A1", "无"))
	})
	d := parseSheet(t, data)

	if len(d.Sheets) != 2 || d.Sheets[0].Name != "销售" || d.Sheets[1].Name != "备注" {
		t.Fatalf("sheets = %+v, want 销售 and 备注 (hidden sheet skipped)", d.Sheets)
	}
	p := d.Sheets[0]
	if p.Truncated {
		t.Error("small sheet marked truncated")
	}
	if len(p.Cells) != 2 || len(p.Cells[0]) != 3 || len(p.Cells[1]) != 3 || len(p.ColWidths) != 3 {
		t.Fatalf("grid %dx%d, widths %d; want 2x3", len(p.Cells), len(p.Cells[0]), len(p.ColWidths))
	}
	title := p.Cells[0][0]
	if title == nil || title.V != "季度汇总" {
		t.Fatalf("A1 = %+v", title)
	}
	want := cellStyle{Bold: true, Color: "#FFFFFF", Fill: "#1D6F42", Align: "center"}
	if got := d.Styles[title.S]; got != want {
		t.Errorf("A1 style = %+v, want %+v", got, want)
	}
	if p.Cells[0][1] == nil || p.Cells[0][1].S != title.S {
		t.Error("styled empty cell B1 should keep its style")
	}
	if got := p.Cells[1][2]; got == nil || got.V != "7" {
		t.Errorf("C2 (formula without cached value) = %+v, want 7", got)
	}
	if len(p.Merges) != 1 || p.Merges[0] != (merge{R: 0, C: 0, RS: 1, CS: 3}) {
		t.Errorf("merges = %+v", p.Merges)
	}
}

func TestSheetTruncatesLargeSheet(t *testing.T) {
	data := buildWorkbook(t, func(x *excelize.File) {
		for r := 1; r <= sheetMaxRows+20; r++ {
			cell, _ := excelize.CoordinatesToCellName(sheetMaxCols+5, r)
			if err := x.SetCellValue("Sheet1", cell, r); err != nil {
				t.Fatal(err)
			}
		}
		if err := x.MergeCell("Sheet1", "A1", "BZ2"); err != nil {
			t.Fatal(err)
		}
	})
	p := parseSheet(t, data).Sheets[0]
	if !p.Truncated || len(p.Cells) != sheetMaxRows || len(p.Cells[0]) != sheetMaxCols {
		t.Fatalf("truncated=%v grid %dx%d, want %dx%d", p.Truncated, len(p.Cells), len(p.Cells[0]), sheetMaxRows, sheetMaxCols)
	}
	if len(p.Merges) != 1 || p.Merges[0].CS != sheetMaxCols {
		t.Errorf("merge not clipped to preview range: %+v", p.Merges)
	}
}

func TestSheetRejectsBrokenFile(t *testing.T) {
	_, err := sheet{}.produce(context.Background(), "", source{Name: "a.xlsx", Content: []byte("not a zip")})
	if !errors.Is(err, ErrCannotPreview) {
		t.Fatalf("err = %v, want ErrCannotPreview", err)
	}
}

func TestHexColor(t *testing.T) {
	for in, want := range map[string]string{"ff0000": "#FF0000", "FF00FF00": "#00FF00", "#123abc": "#123ABC", "": "", "red": "", "12345G": "", "1;url(": ""} {
		if got := hexColor(in); got != want {
			t.Errorf("hexColor(%q) = %q, want %q", in, got, want)
		}
	}
}
