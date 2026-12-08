// Package tooldesc is what Orvia knows about a tool beyond its name and schema, so the web can show it well and
// confirmations read like sentences. Native tool packs fill it in code; an MCP server sends the same JSON in the
// tool's _meta under "orvia", and its results' sources in the result's _meta under "orvia". This is the contract
// with customer adapters: change it compatibly.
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

// Kinds the web knows: an icon, a verb in the activity list, and what the agent's character acts out.
const (
	KindSearch = "search"
	KindRead   = "read"
	KindSend   = "send"
	KindWrite  = "write"
)

type Desc struct {
	// Kind is one of the Kind constants; anything else shows as a plain tool.
	Kind string `json:"kind,omitempty"`
	// Summary names the argument shown next to the tool in the activity list ("query" → 「季度报告」).
	Summary string `json:"summary,omitempty"`
	// Confirm lists what a confirmation card shows, in order; empty shows every argument as is.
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

// FromMeta reads a Desc out of a tool's _meta; a missing or malformed one is empty.
func FromMeta(meta map[string]any) Desc {
	var d Desc
	if raw, ok := meta[MetaKey]; ok {
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &d)
		}
	}
	return d
}

// Parse reads a stored Desc (connector_tools.meta).
func Parse(raw []byte) Desc {
	var d Desc
	_ = json.Unmarshal(raw, &d)
	return d
}

// SourcesFromMeta reads the sources a result's _meta carries.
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

// SummaryOf is the text shown next to a call in the activity list.
func (d Desc) SummaryOf(args map[string]any) string {
	if d.Summary == "" {
		return ""
	}
	return cut(text(args[d.Summary]), 80)
}

// ConfirmLines are the lines a confirmation card shows for the listed fields; nil when none are listed (the caller
// then shows its own fallback).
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
