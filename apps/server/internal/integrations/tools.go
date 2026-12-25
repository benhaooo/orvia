package integrations

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

type toolGroup struct {
	tools.Group
	Tools []toolView `json:"tools"`
}

type toolView struct {
	tools.FeishuTool
	// 近 30 天的调用次数，和其中失败的。
	Calls  int32 `json:"calls"`
	Errors int32 `json:"errors"`
}

func (h *Service) toolGroups(ctx context.Context) ([]toolGroup, error) {
	list, err := tools.FeishuTools(ctx, h.q)
	if err != nil {
		return nil, err
	}
	stats, err := h.q.ToolStats(ctx, 30)
	if err != nil {
		return nil, err
	}
	out := []toolGroup{}
	for _, t := range list {
		v := toolView{FeishuTool: t}
		for _, x := range stats {
			if x.Tool == t.Name {
				v.Calls, v.Errors = x.Calls, x.Errors
			}
		}
		if n := len(out); n == 0 || out[n-1].Group != t.Group {
			out = append(out, toolGroup{Group: t.Group})
		}
		g := &out[len(out)-1]
		g.Tools = append(g.Tools, v)
	}
	return out, nil
}

// giveDefaultTools 给回复飞书消息的智能体勾上默认的飞书工具；它已经有飞书工具时不动，那是管理员自己选的。
func giveDefaultTools(ctx context.Context, q *query.Queries, agentID string) error {
	p := query.AddAgentToolsUnlessAnyParams{AgentID: agentID, Tools: tools.Defaults(tools.Feishu)}
	for _, t := range tools.Feishu {
		p.AnyOf = append(p.AnyOf, t.Name)
	}
	return q.AddAgentToolsUnlessAny(ctx, p)
}

// ToolInput 是管理员对一个飞书工具的设置；没有传的字段不改。
type ToolInput struct {
	Enabled *bool   `json:"enabled"`
	Note    *string `json:"note"`
}

func (h *Service) SaveTool(ctx context.Context, name string, in ToolInput) (*Detail, error) {
	if !slices.ContainsFunc(tools.Feishu, func(d tools.Definition) bool { return d.Name == name }) {
		return nil, apperr.ErrNotFound
	}
	if in.Note != nil {
		note := strings.TrimSpace(*in.Note)
		if utf8.RuneCountInString(note) > 1000 {
			return nil, apperr.Invalidf("补充说明最多 1000 字")
		}
		in.Note = &note
	}
	if err := h.q.SaveToolSetting(ctx, query.SaveToolSettingParams{Tool: name, Enabled: in.Enabled, Note: in.Note}); err != nil {
		return nil, err
	}
	return h.Feishu(ctx)
}

// SaveInstructions 保存给模型的飞书工具使用说明。和默认说明相同时不存，以后默认说明更新了就跟着变。
func (h *Service) SaveInstructions(ctx context.Context, text string) (*Detail, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 4000 {
		return nil, apperr.Invalidf("使用说明最多 4000 字")
	}
	var own *string
	if text != tools.FeishuInstructions {
		own = &text
	}
	n, err := h.q.SetFeishuInstructions(ctx, own)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, apperr.Invalidf("还没有接入飞书")
	}
	return h.Feishu(ctx)
}
