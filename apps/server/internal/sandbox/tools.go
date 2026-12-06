package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"orvia/internal/agent"
)

// ToolNames are the sandbox's tools, in the order the model sees them.
var ToolNames = []string{"bash", "view", "create_file", "str_replace", "present_files"}

// Labels are the tools' names for people.
var Labels = map[string]string{
	"bash": "执行命令", "view": "查看文件", "create_file": "写文件", "str_replace": "修改文件", "present_files": "交付文件",
	"save_to_feishu": "存到云空间",
}

const (
	maxOutput   = 20_000
	maxTextFile = 2 << 20
	maxImage    = 5 << 20
	// maxImageSource is the largest picture view shrinks; the shrunk copy must fit maxImage.
	maxImageSource = 50 << 20
	maxLines       = 2000
)

type schema = map[string]any

func object(props schema, required ...string) schema {
	return schema{"type": "object", "properties": props, "required": required}
}

func str(desc string) schema { return schema{"type": "string", "description": desc} }

// argAliases are what other agents' file tools (Claude Code's Read, Write, Edit …) call our arguments; models
// used to them, and skills written for them, send these names too.
var argAliases = map[string]string{"file_path": "path", "content": "file_text", "old_string": "old_str", "new_string": "new_str"}

func parse[T any](args json.RawMessage) (T, error) {
	var v T
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) == nil {
		changed := false
		for alias, name := range argAliases {
			if raw, ok := m[alias]; ok {
				if _, has := m[name]; !has {
					m[name] = raw
					changed = true
				}
			}
		}
		if changed {
			args, _ = json.Marshal(m)
		}
	}
	if err := json.Unmarshal(args, &v); err != nil {
		return v, fmt.Errorf("参数格式不正确：%v", err)
	}
	return v, nil
}

// The tools that change the sandbox run one at a time: what a command reads or writes cannot be told from its
// text, so two in parallel could race. Looking (view) runs in parallel.
func (r *Run) tools() []*agent.Tool {
	list := []*agent.Tool{
		{
			Name: "bash", Label: Labels["bash"],
			Description: "在沙箱里执行 bash 命令，工作目录 /workspace。用来运行 Python 脚本、转换文件、安装依赖等。" +
				"命令默认最多运行 120 秒（timeout 最多 600）。输出过长时只保留开头和结尾。",
			Parameters: object(schema{
				"command": str("要执行的命令"),
				"timeout": schema{"type": "integer", "description": "超时秒数，默认 120，最多 600"},
			}, "command"),
			Sequential: true,
			Execute:    r.bash,
		},
		{
			Name: "view", Label: Labels["view"],
			Description: "查看沙箱里的文件或目录。目录列出两层内容；文本文件带行号显示，可以用 view_range 只看一部分；" +
				"图片（png、jpg、gif、webp）会直接给你看。Office 文件和 PDF 不能直接看，先用 bash 转成文本或图片。",
			Parameters: object(schema{
				"path":       str("文件或目录路径，相对路径从 /workspace 算起"),
				"view_range": schema{"type": "array", "items": schema{"type": "integer"}, "description": "只看这几行：[起始行, 结束行]，结束行 -1 表示到末尾"},
			}, "path"),
			Execute: r.view,
		},
		{
			Name: "create_file", Label: Labels["create_file"],
			Description: "在沙箱里新建或覆盖一个文本文件（比如脚本），目录不存在会自动创建。",
			Parameters: object(schema{
				"path":      str("文件路径，相对路径从 /workspace 算起"),
				"file_text": str("文件的完整内容"),
			}, "path", "file_text"),
			Sequential: true,
			Execute:    r.createFile,
		},
		{
			Name: "str_replace", Label: Labels["str_replace"],
			Description: "把沙箱里一个文本文件中的一段文字替换成另一段。old_str 必须在文件里只出现一次，要带上足够的上下文。",
			Parameters: object(schema{
				"path":    str("文件路径"),
				"old_str": str("要替换的原文，必须一字不差且只出现一次"),
				"new_str": str("替换成的内容，可以为空"),
			}, "path", "old_str"),
			Sequential: true,
			Execute:    r.strReplace,
		},
		{
			Name: "present_files", Label: Labels["present_files"],
			Description: "把 /workspace/outputs/ 里做好的文件交给员工：回复结束后，飞书里会发出这些文件，网页上会显示在回复下面。" +
				"只交员工真正需要的成品（比如最终的 PPT），中间文件不用交。一次最多 10 个。",
			Parameters: object(schema{
				"paths": schema{"type": "array", "items": schema{"type": "string"}, "description": "outputs/ 里的文件路径"},
			}, "paths"),
			Sequential: true,
			Execute:    r.presentFiles,
		},
	}
	if r.info.SaveToDrive != nil {
		list = append(list, &agent.Tool{
			Name: "save_to_feishu", Label: Labels["save_to_feishu"],
			Description: "把 /workspace/outputs/ 里的文件存到员工自己的飞书云空间（「我的空间」根目录），用员工本人的身份。" +
				"只在员工要求存到云空间时用；单个文件最大 20 MB。",
			Parameters: object(schema{
				"paths": schema{"type": "array", "items": schema{"type": "string"}, "description": "outputs/ 里的文件路径"},
			}, "paths"),
			Sequential: true,
			Execute:    r.saveToFeishu,
		})
	}
	// Whenever the sandbox may have changed, the web learns what outputs/ holds now.
	for _, t := range list {
		if t.Name == "view" {
			continue
		}
		run := t.Execute
		t.Execute = func(ctx context.Context, args json.RawMessage) (agent.Result, error) {
			res, err := run(ctx, args)
			r.watchOutputs(ctx)
			return res, err
		}
	}
	return list
}

func (r *Run) saveToFeishu(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Paths []string `json:"paths"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	if len(p.Paths) == 0 || len(p.Paths) > maxDelivered {
		return agent.Result{}, fmt.Errorf("paths 要有 1 到 %d 个文件", maxDelivered)
	}
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	var lines []string
	for _, raw := range p.Paths {
		full := resolve(raw)
		if !strings.HasPrefix(full, outputsDir+"/") {
			return agent.Result{}, fmt.Errorf("%s 不在 %s/ 里：先把文件放进 outputs/", full, outputsDir)
		}
		f, _, err := r.keep(ctx, sbx, full, false)
		if NotFound(err) {
			return agent.Result{}, fmt.Errorf("%s 不存在", full)
		}
		if err != nil {
			return agent.Result{}, friendly(err)
		}
		link, err := r.info.SaveToDrive(ctx, f.Name, f.Data)
		if err != nil {
			return agent.Result{}, err
		}
		lines = append(lines, fmt.Sprintf("%s：%s", f.Name, link))
	}
	return agent.Result{Text: "已存到员工的飞书云空间：\n" + strings.Join(lines, "\n")}, nil
}

func (r *Run) bash(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	if strings.TrimSpace(p.Command) == "" {
		return agent.Result{}, errors.New("command 不能为空")
	}
	timeout := 120
	if p.Timeout > 0 {
		timeout = min(p.Timeout, 600)
	}
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	out, err := sbx.Run(ctx, p.Command, workspace, time.Duration(timeout)*time.Second, nil)
	if err != nil {
		return agent.Result{}, friendly(err)
	}
	var b strings.Builder
	if out.Stdout != "" {
		b.WriteString(out.Stdout)
	}
	if out.Stderr != "" {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}
		b.WriteString("[stderr]\n" + out.Stderr)
	}
	text := clip(b.String(), maxOutput)
	if text == "" {
		text = "（没有输出）"
	}
	switch {
	case out.TimedOut:
		text += fmt.Sprintf("\n[超过 %d 秒，命令被终止]", timeout)
	case out.ExitCode != 0:
		text += fmt.Sprintf("\n[退出码 %d]", out.ExitCode)
	}
	return agent.Result{Text: text, Details: map[string]any{"exitCode": out.ExitCode}}, nil
}

// clip keeps the start and end of a long output.
func clip(s string, limit int) string {
	rs := []rune(s)
	if len(rs) <= limit {
		return s
	}
	head, tail := limit*2/5, limit*3/5
	return string(rs[:head]) + fmt.Sprintf("\n…（中间省略 %d 字）…\n", len(rs)-head-tail) + string(rs[len(rs)-tail:])
}

var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

func (r *Run) view(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Path      string `json:"path"`
		ViewRange []int  `json:"view_range"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	full := resolve(p.Path)
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	kind, err := sbx.Run(ctx, fmt.Sprintf(`if [ -d %[1]s ]; then echo dir; elif [ -f %[1]s ]; then stat -c 'file %%s' %[1]s; else echo none; fi`, shellQuote(full)),
		workspace, 20*time.Second, nil)
	if err != nil {
		return agent.Result{}, friendly(err)
	}
	k := strings.Fields(kind.Stdout)
	switch {
	case len(k) == 0 || k[0] == "none":
		return agent.Result{}, fmt.Errorf("%s 不存在", full)
	case k[0] == "dir":
		out, err := sbx.Run(ctx, fmt.Sprintf(`cd %s && find . -maxdepth 2 -not -path '*/.*' -not -name . -printf '%%y %%s %%P\n' | sort -k3 | head -300`, shellQuote(full)),
			workspace, 20*time.Second, nil)
		if err != nil {
			return agent.Result{}, friendly(err)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s 的内容（两层）：\n", full)
		for _, line := range strings.Split(strings.TrimSpace(out.Stdout), "\n") {
			f := strings.SplitN(line, " ", 3)
			if len(f) < 3 {
				continue
			}
			if f[0] == "d" {
				fmt.Fprintf(&b, "%s/\n", f[2])
			} else {
				var n int64
				fmt.Sscan(f[1], &n)
				fmt.Fprintf(&b, "%s  (%s)\n", f[2], sizeText(n))
			}
		}
		return agent.Result{Text: b.String()}, nil
	}
	var size int64
	if len(k) > 1 {
		fmt.Sscan(k[1], &size)
	}
	if mt, ok := imageTypes[strings.ToLower(path.Ext(full))]; ok {
		if !r.info.Vision {
			return agent.Result{Text: "当前模型不能看图片，只能知道这是一张图片（" + sizeText(size) + "）。"}, nil
		}
		return viewImage(ctx, sbx, full, mt, size)
	}
	if size > maxTextFile {
		return agent.Result{}, fmt.Errorf("文件太大（%s），用 bash（head、grep、sed）看需要的部分", sizeText(size))
	}
	data, err := sbx.ReadFile(ctx, full, maxTextFile)
	if err != nil {
		return agent.Result{}, friendly(err)
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return agent.Result{Text: fmt.Sprintf("%s 是二进制文件（%s），不能直接看。Office 文件和 PDF 可以用 bash 转成文本或图片再看。", full, sizeText(size))}, nil
	}
	lines := strings.Split(string(data), "\n")
	start, end := 1, len(lines)
	if len(p.ViewRange) == 2 {
		start = max(p.ViewRange[0], 1)
		if p.ViewRange[1] > 0 {
			end = min(p.ViewRange[1], len(lines))
		}
	}
	if start > end {
		return agent.Result{}, fmt.Errorf("view_range 超出文件范围（共 %d 行）", len(lines))
	}
	var b strings.Builder
	shown := 0
	for i := start; i <= end; i++ {
		if shown == maxLines {
			fmt.Fprintf(&b, "…（还有 %d 行，用 view_range 继续看）\n", end-i+1)
			break
		}
		fmt.Fprintf(&b, "%6d\t%s\n", i, lines[i-1])
		shown++
	}
	return agent.Result{Text: clip(b.String(), 50_000)}, nil
}

func (r *Run) createFile(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Path     string  `json:"path"`
		FileText *string `json:"file_text"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	if p.FileText == nil {
		return agent.Result{}, errors.New("缺少 file_text：要写入的完整内容")
	}
	text := *p.FileText
	full := resolve(p.Path)
	if strings.HasPrefix(full, skillsDir+"/") || full == skillsDir {
		return agent.Result{}, errors.New("技能目录是只读的")
	}
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	if err := sbx.WriteFile(ctx, full, []byte(text)); err != nil {
		return agent.Result{}, friendly(err)
	}
	return agent.Result{Text: fmt.Sprintf("已写入 %s（%s）", full, sizeText(int64(len(text))))}, nil
}

func (r *Run) strReplace(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Path   string `json:"path"`
		OldStr string `json:"old_str"`
		NewStr string `json:"new_str"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	full := resolve(p.Path)
	if p.OldStr == "" {
		return agent.Result{}, errors.New("old_str 不能为空")
	}
	if strings.HasPrefix(full, skillsDir+"/") || full == skillsDir {
		return agent.Result{}, errors.New("技能目录是只读的")
	}
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	data, err := sbx.ReadFile(ctx, full, maxTextFile)
	if NotFound(err) {
		return agent.Result{}, fmt.Errorf("%s 不存在", full)
	}
	if err != nil {
		return agent.Result{}, friendly(err)
	}
	text := string(data)
	switch n := strings.Count(text, p.OldStr); n {
	case 0:
		return agent.Result{}, fmt.Errorf("在 %s 里没找到 old_str，先用 view 看一下原文", full)
	case 1:
	default:
		return agent.Result{}, fmt.Errorf("old_str 在 %s 里出现了 %d 次，多带一些上下文让它只出现一次", full, n)
	}
	if err := sbx.WriteFile(ctx, full, []byte(strings.Replace(text, p.OldStr, p.NewStr, 1))); err != nil {
		return agent.Result{}, friendly(err)
	}
	return agent.Result{Text: "已修改 " + full}, nil
}

func (r *Run) presentFiles(ctx context.Context, args json.RawMessage) (agent.Result, error) {
	p, err := parse[struct {
		Paths []string `json:"paths"`
	}](args)
	if err != nil {
		return agent.Result{}, err
	}
	if len(p.Paths) == 0 {
		return agent.Result{}, errors.New("paths 不能为空")
	}
	r.mu.Lock()
	room := maxDelivered - len(r.presented)
	r.mu.Unlock()
	if len(p.Paths) > room {
		return agent.Result{}, fmt.Errorf("一次回复最多交付 %d 个文件，还能交 %d 个", maxDelivered, room)
	}
	sbx, err := r.open(ctx)
	if err != nil {
		return agent.Result{}, err
	}
	var names []string
	for _, raw := range p.Paths {
		full := resolve(raw)
		if !strings.HasPrefix(full, outputsDir+"/") {
			return agent.Result{}, fmt.Errorf("%s 不在 %s/ 里：先把成品放进 outputs/ 再交付", full, outputsDir)
		}
		f, _, err := r.keep(ctx, sbx, full, true)
		if NotFound(err) {
			return agent.Result{}, fmt.Errorf("%s 不存在", full)
		}
		if err != nil {
			return agent.Result{}, friendly(err)
		}
		r.mu.Lock()
		dup := false
		for _, x := range r.presented {
			dup = dup || x.ID == f.ID
		}
		if !dup {
			r.presented = append(r.presented, f)
		}
		r.mu.Unlock()
		names = append(names, f.Name)
	}
	return agent.Result{Text: "已交付：" + strings.Join(names, "、") + "。回复结束后会发给员工，回复里不用再贴文件内容。"}, nil
}

// chineseDocs is how documents for Chinese readers are set: technique comes from the skills (written for English),
// the Chinese conventions from here.
const chineseDocs = "- 给员工做的文档默认用中文习惯：A4 纸，日期写成「2026年11月25日」，金额用千分位。字体由员工电脑上的 Office 显示，" +
	"中文用 Office 自带的：一般文档、制度、报告和 PPT 用微软雅黑（Microsoft YaHei）或正文宋体（SimSun）、标题黑体（SimHei），" +
	"正文五号到小四（10.5–12 磅）。只有员工要公文、红头文件时才按 GB/T 9704 排：标题方正小标宋简体，正文仿宋_GB2312 三号，小标题黑体、楷体_GB2312。" +
	"英文和数字用技能推荐的字体。中英文混排时同时设置东亚字体（eastAsia）和西文字体，否则中文会落到默认字体上。" +
	"沙箱里用思源黑体、思源宋体代替这些中文字体渲染预览，字宽相同，排版检查可以信。\n" +
	"- 员工说的页数、字数是大概的，内容合适、版面整齐就行，不要为了凑准页数反复调字号和行距。\n"

func prompt(st Settings, vision bool, list []runSkill) string {
	var b strings.Builder
	b.WriteString("\n\n## 电脑\n\n你有一台 Linux 电脑（沙箱），用 bash、view、create_file、str_replace 在里面工作，工作目录 /workspace。\n\n")
	b.WriteString("- 员工发来的文件在 /workspace/inputs/。\n")
	b.WriteString("- 要交给员工的成品放在 /workspace/outputs/；脚本、草稿和中间文件放在 /workspace 的其他位置。\n")
	b.WriteString("- 做完后用 present_files 交付成品，回复里用一两句话说明做了什么，不要重复文件内容。\n")
	b.WriteString("- 已装好 Python 3.12（python-pptx、python-docx、openpyxl、pandas、matplotlib、pypdf、pdfplumber、reportlab、markitdown 等）、" +
		"Node 22（pptxgenjs、docx、exceljs、react-icons、sharp、playwright）、pandoc、LibreOffice、.NET 9 和中文字体。\n")
	b.WriteString(chineseDocs)
	switch st.Network {
	case NetworkClosed:
		b.WriteString("- 沙箱不能访问外网，缺少的依赖装不了，只能用已装好的。\n")
	case NetworkAllowlist:
		b.WriteString("- 沙箱只能访问这些域名：" + strings.Join(st.AllowDomains, "、") + "。\n")
	default:
		b.WriteString("- 沙箱可以访问外网，缺少的依赖可以用 pip install 或 npm install -g 安装。\n")
	}
	if vision {
		b.WriteString("- 你能用 view 看图片。做好的 PPT、Word、Excel、PDF 要转成图片逐页看一遍，有问题改完再交付：技能里写了怎么转的按技能做；" +
			"没写的先 `soffice --headless --convert-to pdf --outdir <目录> <文件>`，再 `pdftoppm -png -r 80 <pdf> <前缀>`，用 view 看图片。\n")
	}
	if len(list) == 0 {
		return b.String()
	}
	b.WriteString("\n## 技能\n\n做相关的事之前，先用 view 读对应技能的 SKILL.md，按里面的步骤做；技能里的相对路径从技能所在的文件夹算起。\n\n")
	for _, s := range list {
		fmt.Fprintf(&b, "- %s/%s/SKILL.md：%s\n", skillsDir, s.Name, s.Description)
	}
	b.WriteString("\n有的技能是为其他 AI 写的，提到的路径和工具在这里这样对应：/mnt/skills/… 就是 /skills/…，/mnt/user-data/uploads 是 /workspace/inputs，" +
		"/mnt/user-data/outputs 是 /workspace/outputs（这些路径都能直接用）；bash_tool、Bash 是 bash，Read 是 view，Write 是 create_file，Edit 是 str_replace。\n")
	return b.String()
}
