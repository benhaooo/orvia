import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { Markdown } from "./Markdown";
import { TooltipProvider } from "./Tooltip";

const render = (text: string) =>
  renderToStaticMarkup(
    <TooltipProvider>
      <Markdown>{text}</Markdown>
    </TooltipProvider>,
  );

describe("Markdown 代码块", () => {
  it("显示语言名、复制按钮和原样的代码", () => {
    const html = render('```bash\ngit config user.name "<你>"\n```');
    expect(html).toContain("<span>Shell</span>");
    expect(html).toContain('aria-label="复制代码"');
    expect(html).toContain("<code>git config user.name &quot;&lt;你&gt;&quot;</code>");
  });

  it("没写完、没写语言的代码块也能显示", () => {
    expect(render("```\n第一行")).toContain("<code>第一行</code>");
    expect(render("```python")).toContain("<span>Python</span>");
    expect(render("```text\na\n```")).toContain("<span></span>");
  });

  it("行内代码不当成代码块", () => {
    expect(render("运行 `ls`")).not.toContain("code-block");
  });
});
