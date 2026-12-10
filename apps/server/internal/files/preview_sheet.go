package files

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/xuri/excelize/v2"
)

// 每个工作表只取左上角这一块，超出的部分让员工下载查看。
const (
	sheetMaxRows   = 500
	sheetMaxCols   = 50
	sheetMaxSheets = 20
	// 没有缓存值、需要现场计算的公式，每个文件最多算这么多个。
	sheetMaxFormulas = 200
	sheetMaxJSON     = 8 << 20
)

// sheetData 是表格预览 JSON 的结构，前端 features/preview/types.ts 的 SheetData 与之对应。
type sheetData struct {
	Sheets []sheetPage `json:"sheets"`
	// Styles[0] 是空样式；单元格的 s 是这里的下标，省略时为 0。
	Styles []cellStyle `json:"styles"`
}

type sheetPage struct {
	Name string `json:"name"`
	// Truncated 表示行数或列数超过上限，只取了前面一部分。
	Truncated bool `json:"truncated"`
	// ColWidths 是每列的像素宽度，长度等于每行的单元格数。
	ColWidths []int   `json:"colWidths"`
	Merges    []merge `json:"merges"`
	// Cells 按行存，每行长度相同；null 表示没有内容也没有样式的单元格。
	Cells [][]*cell `json:"cells"`
}

type cell struct {
	V string `json:"v"`
	S int    `json:"s,omitempty"`
}

// merge 的行列从 0 开始，已裁剪到预览范围内。
type merge struct {
	R  int `json:"r"`
	C  int `json:"c"`
	RS int `json:"rs"`
	CS int `json:"cs"`
}

type cellStyle struct {
	Bold   bool   `json:"b,omitempty"`
	Italic bool   `json:"i,omitempty"`
	Color  string `json:"color,omitempty"` // #RRGGBB
	Fill   string `json:"bg,omitempty"`    // #RRGGBB
	Align  string `json:"align,omitempty"` // left | center | right
	Wrap   bool   `json:"wrap,omitempty"`
}

// sheet 在服务进程里用 excelize 把 xlsx 解析成表格 JSON。大文件由 PreviewOf 改走 office，这里不会遇到。
type sheet struct{}

func (sheet) ready(context.Context, string) error { return nil }

func (sheet) produce(_ context.Context, _ string, f source) (out PreviewContent, err error) {
	// excelize 遇到结构异常的文件可能 panic，当成文件无法预览处理。
	defer func() {
		if recover() != nil {
			out, err = PreviewContent{}, ErrCannotPreview
		}
	}()
	x, err := excelize.OpenReader(bytes.NewReader(f.Content), excelize.Options{UnzipSizeLimit: 256 << 20, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return PreviewContent{}, ErrCannotPreview
	}
	defer func() { _ = x.Close() }()

	r := sheetReader{x: x, data: sheetData{Styles: []cellStyle{{}}}, byID: map[int]int{}, byValue: map[cellStyle]int{{}: 0}}
	for _, name := range x.GetSheetList() {
		if visible, _ := x.GetSheetVisible(name); !visible {
			continue
		}
		if len(r.data.Sheets) == sheetMaxSheets {
			break
		}
		page, err := r.page(name)
		if err != nil {
			return PreviewContent{}, ErrCannotPreview
		}
		r.data.Sheets = append(r.data.Sheets, page)
	}
	if len(r.data.Sheets) == 0 {
		return PreviewContent{}, ErrCannotPreview
	}
	body, err := json.Marshal(r.data)
	if err != nil {
		return PreviewContent{}, err
	}
	if len(body) > sheetMaxJSON {
		return PreviewContent{}, ErrCannotPreview
	}
	return PreviewContent{Type: "application/json", Body: body}, nil
}

type sheetReader struct {
	x        *excelize.File
	data     sheetData
	byID     map[int]int       // excelize 样式 ID → Styles 下标
	byValue  map[cellStyle]int // 去重：不同样式 ID 可能对应同样的显示效果
	formulas int
}

func (r *sheetReader) page(name string) (sheetPage, error) {
	rows, err := r.x.Rows(name)
	if err != nil {
		return sheetPage{}, err
	}
	defer func() { _ = rows.Close() }()
	p := sheetPage{Name: name, ColWidths: []int{}, Merges: []merge{}, Cells: [][]*cell{}}
	width := 0
	for rows.Next() {
		if len(p.Cells) == sheetMaxRows {
			p.Truncated = true
			break
		}
		values, err := rows.Columns()
		if err != nil {
			return sheetPage{}, err
		}
		if len(values) > sheetMaxCols {
			values, p.Truncated = values[:sheetMaxCols], true
		}
		y := len(p.Cells) + 1
		row := make([]*cell, len(values))
		for i, v := range values {
			row[i] = r.cell(name, i+1, y, v)
		}
		width = max(width, len(row))
		p.Cells = append(p.Cells, row)
	}
	if err := rows.Error(); err != nil {
		return sheetPage{}, err
	}
	// excelize 读一行时会去掉行尾的空单元格，但这些格子可能有底色（例如合并后的标题行），补齐时再查一次。
	for i, row := range p.Cells {
		for c := len(row) + 1; c <= width; c++ {
			row = append(row, r.cell(name, c, i+1, ""))
		}
		p.Cells[i] = row
	}
	for c := 1; c <= width; c++ {
		p.ColWidths = append(p.ColWidths, r.colWidth(name, c))
	}
	p.Merges = r.merges(name, len(p.Cells), width)
	return p, nil
}

func (r *sheetReader) cell(sheet string, col, row int, v string) *cell {
	axis, _ := excelize.CoordinatesToCellName(col, row)
	// 程序（例如 openpyxl）写的公式没有缓存值，读出来是空的，只能现场计算；算不出来就显示公式本身。
	if v == "" && r.formulas < sheetMaxFormulas {
		if formula, _ := r.x.GetCellFormula(sheet, axis); formula != "" {
			r.formulas++
			if got, err := r.x.CalcCellValue(sheet, axis); err == nil {
				v = got
			} else {
				v = "=" + formula
			}
		}
	}
	s := r.style(sheet, axis)
	if v == "" && s == 0 {
		return nil
	}
	return &cell{V: v, S: s}
}

func (r *sheetReader) style(sheet, axis string) int {
	id, err := r.x.GetCellStyle(sheet, axis)
	if err != nil || id == 0 {
		return 0
	}
	if i, ok := r.byID[id]; ok {
		return i
	}
	var cs cellStyle
	if st, err := r.x.GetStyle(id); err == nil {
		cs = toCellStyle(st)
	}
	i, ok := r.byValue[cs]
	if !ok {
		i = len(r.data.Styles)
		r.data.Styles = append(r.data.Styles, cs)
		r.byValue[cs] = i
	}
	r.byID[id] = i
	return i
}

// colWidth 把 Excel 的列宽（字符数）换算成像素，和 Excel 在 100% 缩放下大致相同。
func (r *sheetReader) colWidth(sheet string, col int) int {
	name, _ := excelize.ColumnNumberToName(col)
	w, err := r.x.GetColWidth(sheet, name)
	if err != nil {
		w = 9.14
	}
	return min(max(int(w*7+5), 24), 480)
}

func (r *sheetReader) merges(sheet string, rows, cols int) []merge {
	out := []merge{}
	list, err := r.x.GetMergeCells(sheet, true)
	if err != nil {
		return out
	}
	for _, m := range list {
		c1, r1, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		c2, r2, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 != nil || err2 != nil || r1 > rows || c1 > cols {
			continue
		}
		r2, c2 = min(r2, rows), min(c2, cols)
		out = append(out, merge{R: r1 - 1, C: c1 - 1, RS: r2 - r1 + 1, CS: c2 - c1 + 1})
	}
	return out
}

func toCellStyle(st *excelize.Style) cellStyle {
	var cs cellStyle
	if f := st.Font; f != nil {
		cs.Bold, cs.Italic, cs.Color = f.Bold, f.Italic, hexColor(f.Color)
	}
	if st.Fill.Type == "pattern" && st.Fill.Pattern == 1 && len(st.Fill.Color) > 0 {
		cs.Fill = hexColor(st.Fill.Color[0])
	}
	if a := st.Alignment; a != nil {
		switch a.Horizontal {
		case "left", "right", "center":
			cs.Align = a.Horizontal
		case "centerContinuous":
			cs.Align = "center"
		}
		cs.Wrap = a.WrapText
	}
	return cs
}

// hexColor 只接受 RRGGBB 或 AARRGGBB。主题色和索引色 excelize 不换算成 RGB，这类单元格按默认颜色显示。
func hexColor(c string) string {
	c = strings.TrimPrefix(c, "#")
	if len(c) == 8 {
		c = c[2:]
	}
	if len(c) != 6 || strings.Trim(strings.ToUpper(c), "0123456789ABCDEF") != "" {
		return ""
	}
	return "#" + strings.ToUpper(c)
}
