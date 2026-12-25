// Package tooldesc 定义工具怎么展示给员工：类别、活动列表里的摘要、确认卡片列出的字段。
// 类别供全部工具使用；外部 MCP server 在工具定义的 _meta["orvia"] 里声明这些信息，例如：
//
//	{"orvia": {"kind": "search", "summary": "query", "confirm": [{"label": "发给", "arg": "to"}]}}
//
// 这是对外的约定，只增加，不修改已有的字段和取值。
//
// 工具返回结果里的 _meta["orvia"]（以前用来带 sources）不再读取；适配服务继续带上也没有影响。
package tooldesc

import (
	"encoding/json"
	"fmt"
	"strings"
)

const MetaKey = "orvia"

// Kind 是工具的类别，决定活动列表的图标和智能体形象的动作。没有类别或前端不认识时，按普通工具展示。
type Kind string

const (
	KindSearch Kind = "search"
	KindRead   Kind = "read"
	KindSend   Kind = "send"
	KindWrite  Kind = "write"
	// 执行命令。
	KindRun Kind = "run"
	// 时间和定时任务。
	KindSchedule Kind = "schedule"
	// 把文件交给员工。
	KindDeliver Kind = "deliver"
)

type Desc struct {
	Kind Kind `json:"kind,omitempty"`
	// Summary 指定在活动列表中紧随工具名展示的参数名（如 "query" → 「季度报告」）。
	Summary string `json:"summary,omitempty"`
	// Confirm 按顺序指定确认卡片展示的字段；为空时原样展示全部参数。
	Confirm []Field `json:"confirm,omitempty"`
}

type Field struct {
	Label string `json:"label"`
	Arg   string `json:"arg"`
}

// FromMeta 从工具的 _meta 中提取 Desc；缺失或格式非法时返回零值。
func FromMeta(meta map[string]any) Desc {
	var d Desc
	if raw, ok := meta[MetaKey]; ok {
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &d)
		}
	}
	return d
}

// Parse 解析持久化在 connector_tools.meta 中的 Desc。
func Parse(raw []byte) Desc {
	var d Desc
	_ = json.Unmarshal(raw, &d)
	return d
}

// Arg 返回一个摘要函数：把参数 name 的值当作摘要。
func Arg(name string) func(args map[string]any) string {
	return func(args map[string]any) string { return Text(args[name]) }
}

// ConfirmLines 按 Confirm 配置生成确认卡片的展示行；未配置字段时返回 nil，由调用方自行兜底展示。
func (d Desc) ConfirmLines(args map[string]any) []string {
	var lines []string
	for _, f := range d.Confirm {
		if v := Text(args[f.Arg]); v != "" {
			lines = append(lines, fmt.Sprintf("**%s**：%s", f.Label, Cut(v, 600)))
		}
	}
	return lines
}

// Text 把一个参数值写成文字；列表用顿号连接。
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, Text(e))
		}
		return strings.Join(parts, "、")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// Cut 超过 n 个字时截断，并加上省略号。
func Cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
