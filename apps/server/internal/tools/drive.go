package tools

import (
	"context"
	"fmt"
	"strings"

	"orvia/internal/agent"
)

const maxSaved = 10

func saveToFeishu(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Description: "把 /workspace/outputs/ 里的文件存到员工自己的飞书云空间（「我的空间」根目录），用员工本人的身份。" +
			"只在员工要求存到云空间时用；单个文件最大 20 MB。",
		Parameters: agent.ObjectSchema(agent.Schema{
			"paths": agent.Schema{"type": "array", "items": agent.Schema{"type": "string"}, "description": "outputs/ 里的文件路径"},
		}, "paths"),
		Sequential: true,
		Execute: run(func(ctx context.Context, p struct {
			Paths []string `json:"paths"`
		},
		) (agent.Result, error) {
			if len(p.Paths) == 0 || len(p.Paths) > maxSaved {
				return agent.Result{}, fmt.Errorf("paths 要有 1 到 %d 个文件", maxSaved)
			}
			lines := make([]string, len(p.Paths))
			for i, path := range p.Paths {
				name, data, err := c.Outputs.ReadOutput(ctx, path)
				if err != nil {
					return agent.Result{}, err
				}
				link, err := asUser(ctx, c, d, func(token string) (string, error) { return d.Feishu.SaveToDrive(ctx, token, name, data) })
				if err != nil {
					return agent.Result{}, err
				}
				lines[i] = name + "：" + link
			}
			return agent.Text("已存到员工的飞书云空间：\n"+strings.Join(lines, "\n"), nil)
		}),
	}
}
