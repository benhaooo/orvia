// Package tooldesc 描述工具在名称和 schema 之外的展示与交互元信息，供前端渲染活动列表和自然语言确认卡片。
// 内置工具集在代码中直接构造；外部 MCP server 则通过工具定义及返回结果里 _meta["orvia"] 传入同构 JSON。
// 该结构属于对外适配器契约，变更需保持向后兼容：
//
// Tool _meta:   {"orvia": {"kind": "search", "summary": "query", "confirm": [{"label": "发给", "arg": "to"}]}}
// Result _meta: {"orvia": {"sources": [{"title": "…", "url": "https://…", "snippet": "…"}]}}
package tooldesc

import (
	"encoding/json"
	"fmt"
	"strings"
)

const MetaKey = "orvia"

// 前端可识别的工具类别，决定活动列表的图标、动词文案以及角色动作表现。
const (
	KindSearch = "search"
	KindRead   = "read"
	KindSend   = "send"
	KindWrite  = "write"
)

type Desc struct {
	// Kind 取值为下方 Kind* 常量；未知取值按普通工具展示。
	Kind string `json:"kind,omitempty"`
	// Summary 指定在活动列表中紧随工具名展示的参数名（如 "query" → 「季度报告」）。
	Summary string `json:"summary,omitempty"`
	// Confirm 按顺序指定确认卡片展示的字段；为空时原样展示全部参数。
	Confirm []Field `json:"confirm,omitempty"`
}

type Field struct {
	Label string `json:"label"`
	Arg   string `json:"arg"`
}

type Source struct {
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	Snippet string `json:"snippet,omitempty"`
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

// SourcesFromMeta 从工具返回结果的 _meta 中提取引用来源列表。
func SourcesFromMeta(meta map[string]any) []Source {
	raw, ok := meta[MetaKey]
	if !ok {
		return nil
	}
	var m struct {
		Sources []Source `json:"sources"`
	}
	if b, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	out := m.Sources[:0]
	for _, s := range m.Sources {
		if strings.TrimSpace(s.Title) != "" {
			out = append(out, s)
		}
	}
	return out
}

// SummaryOf 返回活动列表中展示的调用摘要文本。
func (d Desc) SummaryOf(args map[string]any) string {
	if d.Summary == "" {
		return ""
	}
	return cut(text(args[d.Summary]), 80)
}

// ConfirmLines 按 Confirm 配置生成确认卡片的展示行；未配置字段时返回 nil，由调用方自行兜底展示。
func (d Desc) ConfirmLines(args map[string]any) []string {
	var lines []string
	for _, f := range d.Confirm {
		if v := text(args[f.Arg]); v != "" {
			lines = append(lines, fmt.Sprintf("**%s**：%s", f.Label, cut(v, 600)))
		}
	}
	return lines
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, text(e))
		}
		return strings.Join(parts, "、")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
