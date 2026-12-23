import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { Markdown } from "./Markdown";
import { TooltipProvider } from "./Tooltip";

const render = (text: string, live = false) =>
  renderToStaticMarkup(
    <TooltipProvider>
      <Markdown live={live}>{text}</Markdown>
    </TooltipProvider>,
  );

const plain = (text: string) => render(text).replaceAll(' target="_blank" rel="noreferrer"', "");
const link = (url: string) => `<a href="${url}">${url}</a>`;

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

describe("Markdown 中文里的强调", () => {
  it.each([
    ["**注意：**请先备份", "<strong>注意：</strong>请先备份"],
    ["这是**“重点”**内容", "这是<strong>“重点”</strong>内容"],
    ["上涨**100%**左右", "上涨<strong>100%</strong>左右"],
    ["运行**`ls`**命令", "运行<strong><code>ls</code></strong>命令"],
    ["价格~~“旧的”~~新的", "价格<del>“旧的”</del>新的"],
  ])("%s", (text, html) => {
    expect(render(text)).toContain(`<p>${html}</p>`);
  });

  it("波浪号表示范围时不画删除线", () => {
    expect(render("需要 3~5 天，约10~20元")).toContain("<p>需要 3~5 天，约10~20元</p>");
  });
});

describe("Markdown 输出过程", () => {
  it("没写完的加粗一开始就是粗的，写完后原样显示", () => {
    const bold = /<strong>.*重点.*<\/strong>/;
    expect(render("这是**重点", true)).toMatch(bold);
    expect(render("这是**重点", true)).not.toContain("*");
    expect(render("这是**重点")).toContain("这是**重点");
  });

  it("网址没写完的链接不能点", () => {
    const html = render("见[官网](https://a.co", true);
    expect(html).toContain("<a target");
    expect(html).not.toContain("href");
    expect(render("见[官网](https://a.com)", true)).toContain('href="https://a.com"');
  });
});

describe("Markdown 正文里的网址", () => {
  it.each([
    ["见 https://a.com/x，然后继续", `见 ${link("https://a.com/x")}，然后继续`],
    ["（https://a.com/x）里有", `（${link("https://a.com/x")}）里有`],
  ])("到中文标点为止：%s", (text, html) => {
    expect(plain(text)).toContain(`<p>${html}</p>`);
  });
});
