package sandbox

import "context"

// Recommended is a skill the admin console offers to install with one click. The sandbox image carries what these
// need (apps/sandbox/Dockerfile); installing goes through Install like any other source, and the skill gets the
// profile written here instead of one from the model.
type Recommended struct {
	// Source and Name are what Install takes.
	Source  string  `json:"source"`
	Name    string  `json:"name"`
	License string  `json:"license"`
	Profile Profile `json:"profile"`
	// Essential: what most companies want first (making Office files and PDFs).
	Essential bool `json:"essential"`
	Installed bool `json:"installed"`
}

const (
	anthropicSkills = "anthropics/skills/skills"
	minimaxSkills   = "MiniMax-AI/skills/skills"
)

var recommended = []Recommended{
	{Source: minimaxSkills, Name: "minimax-docx", License: "MIT", Essential: true, Profile: Profile{
		Title: "Word 文档", Summary: "写报告、方案、合同，也能套公司模板排版", Category: "docs", Icon: "doc",
		Details:  "从头写一份排版规范的 Word，或者往员工发来的文档、公司模板里填内容。做完会检查格式，标题层级、目录、页眉页脚都按规范来；需要时也能按国家标准排公文。",
		Examples: []string{"写一份项目周报，导出 Word", "按这个模板填一份合同", "把会议纪要整理成正式文档"}}},
	{Source: anthropicSkills, Name: "pptx", License: "Apache-2.0", Essential: true, Profile: Profile{
		Title: "PPT 演示", Summary: "做汇报、方案、培训用的幻灯片", Category: "docs", Icon: "slides",
		Details:  "根据内容做一套 PPT，图表是可以继续编辑的原生图表，做完逐页渲染检查排版。也能读取、修改员工发来的 PPT。",
		Examples: []string{"把这份方案做成 10 页 PPT", "给新员工培训做个课件", "帮我改一下这份 PPT 的配色"}}},
	{Source: anthropicSkills, Name: "xlsx", License: "Apache-2.0", Essential: true, Profile: Profile{
		Title: "Excel 表格", Summary: "整理数据、写公式、做图表和财务模型", Category: "docs", Icon: "sheet",
		Details:  "做带公式、格式和图表的表格，公式会重新计算校验，不会留下错误值。也能读取、分析员工发来的表格。",
		Examples: []string{"把这些数据整理成表格并做汇总", "做一个季度预算表", "分析这份销售表，找出下滑的区域"}}},
	{Source: anthropicSkills, Name: "pdf", License: "Apache-2.0", Essential: true, Profile: Profile{
		Title: "PDF 处理", Summary: "提取文字和表格、合并拆分、填表、识别扫描件", Category: "docs", Icon: "pdf",
		Details:  "处理已有的 PDF：提取文字和表格，合并、拆分、旋转、加水印，填写 PDF 表单，识别扫描件里的文字。",
		Examples: []string{"把这几份 PDF 合成一份", "提取这份 PDF 里的表格", "识别这张扫描件上的文字"}}},
	{Source: minimaxSkills, Name: "minimax-pdf", License: "MIT", Essential: true, Profile: Profile{
		Title: "精美 PDF", Summary: "做带封面、讲究设计的报告、简历和提案", Category: "docs", Icon: "pdf",
		Details:  "从头做一份注重视觉效果的 PDF，有封面、配色和统一的版式，适合对外发送的报告、提案和简历。",
		Examples: []string{"把这份报告做成精美的 PDF", "帮我做一份简历", "做一份给客户的提案"}}},
	{Source: anthropicSkills, Name: "canvas-design", License: "Apache-2.0", Profile: Profile{
		Title: "海报设计", Summary: "做海报、配图和视觉稿，输出图片或 PDF", Category: "design", Icon: "image",
		Details:  "按主题先定设计理念，再做成海报、配图等静态视觉作品，输出 PNG 或 PDF。原创设计，不模仿已有作品。",
		Examples: []string{"给年会做一张海报", "为这篇推文做一张配图", "设计一张活动邀请函"}}},
	{Source: anthropicSkills, Name: "theme-factory", License: "Apache-2.0", Profile: Profile{
		Title: "主题配色", Summary: "给 PPT、文档、网页统一配色和字体", Category: "design", Icon: "palette",
		Details:  "内置 10 套配色和字体搭配，也能按要求新配一套，套用到已经做好的 PPT、文档或网页上。",
		Examples: []string{"给这份 PPT 换一套商务风配色", "用公司品牌色统一这几份文档"}}},
	{Source: "tw93/waza/skills/write", Name: "write", License: "MIT", Profile: Profile{
		Title: "文字润色", Summary: "改写通知、周报和文案，去掉 AI 腔", Category: "writing", Icon: "pen",
		Details:  "改稿、润色、压缩篇幅，让文字更自然、更像人写的。中英文都可以，适合通知、周报、产品文案。",
		Examples: []string{"把这段通知改得简洁一点", "润色一下我的周报", "去掉这段话的 AI 腔"}}},
	{Source: anthropicSkills, Name: "docx", License: "Apache-2.0", Profile: Profile{
		Title: "Word 文档（Anthropic）", Summary: "写和修改 Word，支持修订痕迹和批注", Category: "docs", Icon: "doc",
		Details:  "另一套 Word 技能：写报告、信函等文档，修改员工发来的 Word 时能保留修订痕迹、加批注。和「Word 文档」启用一个即可。",
		Examples: []string{"用修订模式改一下这份合同", "给这份文档加上批注意见"}}},
}

// RecommendedSkills lists the recommended skills, marking those the tenant already has.
func (s *Service) RecommendedSkills(ctx context.Context, tenantID string) ([]Recommended, error) {
	rows, err := s.q.TenantSkills(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[r.Name] = true
	}
	out := make([]Recommended, len(recommended))
	for i, r := range recommended {
		r.Installed = have[r.Name]
		out[i] = r
	}
	return out, nil
}
