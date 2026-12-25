package tools

import (
	"context"
	"slices"

	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// FeishuTool 是一个飞书工具，带上管理员的设置。
type FeishuTool struct {
	Definition
	Enabled bool `json:"enabled"`
	// 补充说明，接在工具说明后面给模型看。
	Note string `json:"note"`
}

// FeishuTools 返回全部飞书工具和管理员的设置，按定义的顺序。哪些工具开着只从这里判断。
func FeishuTools(ctx context.Context, q *query.Queries) ([]FeishuTool, error) {
	rows, err := q.ToolSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FeishuTool, len(Feishu))
	for i, d := range Feishu {
		out[i] = FeishuTool{Definition: d, Enabled: true}
		for _, r := range rows {
			if r.Tool == d.Name {
				out[i].Enabled, out[i].Note = r.Enabled, r.Note
			}
		}
	}
	return out, nil
}

// FeishuToolOn 判断管理员是否开着一个飞书工具。有没有接入飞书由调用方另外判断。
func FeishuToolOn(ctx context.Context, q *query.Queries, name string) (bool, error) {
	list, err := FeishuTools(ctx, q)
	return slices.ContainsFunc(list, func(t FeishuTool) bool { return t.Name == name && t.Enabled }), err
}

// FeishuScopes 返回开着的飞书工具要员工授权的权限，不含 feishu.BaseScopes。
func FeishuScopes(ctx context.Context, q *query.Queries) ([]feishu.Scope, error) {
	list, err := FeishuTools(ctx, q)
	if err != nil {
		return nil, err
	}
	out := []feishu.Scope{}
	for _, t := range list {
		if t.Enabled {
			out = append(out, t.Scopes...)
		}
	}
	return out, nil
}

// InstructionsOf 返回给模型的飞书工具使用说明，管理员没有改过时是默认说明。
func InstructionsOf(app query.FeishuApp) string {
	if app.Instructions == nil {
		return FeishuInstructions
	}
	return *app.Instructions
}

// BuildFeishu 构建智能体勾选的、管理员开着的飞书工具，按定义的顺序排列，并返回使用说明。没有接入飞书，或停用了接入时，没有工具和说明。
//
// 结果不随提问的人变化：群聊里换人发言，工具列表和说明不变，请求开头的缓存才能接着用。没有关联飞书的人用到时，工具返回请他去关联的说明。
func BuildFeishu(ctx context.Context, names []string, c *Context, d *Deps) ([]*agent.Tool, Guide, error) {
	q := query.New(d.Pool)
	app, err := q.FeishuApp(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, Guide{}, err
	}
	// 没有接入时 app 是零值，也算停用。
	if !app.Enabled {
		return nil, Guide{}, nil
	}
	list, err := FeishuTools(ctx, q)
	if err != nil {
		return nil, Guide{}, err
	}
	var out []*agent.Tool
	for _, def := range list {
		if !def.Enabled || !def.usable(names, c) {
			continue
		}
		t := def.tool(c, d)
		if def.Note != "" {
			t.Description += "\n\n" + def.Note
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, Guide{}, nil
	}
	return out, Guide{System: feishuName, Text: InstructionsOf(app)}, nil
}
