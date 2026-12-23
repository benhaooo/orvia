package tools

import _ "embed"

// Visuals 打开后，模型可以在网页对话的回复里写 ```ui 代码块，网页把它画成流程图、图表、步骤等，也可以带能操作的控件。
// 它不是工具：源码是回复文字的一部分，编译和运行都在员工的浏览器里（apps/web/src/features/visuals）。
const Visuals = "visuals"

// VisualsPrompt 在打开「可视化表达」且是网页对话时拼到 system prompt 末尾。前端测试会编译其中的示例，语法改了两边要一致。
//
//go:embed visuals.md
var VisualsPrompt string
