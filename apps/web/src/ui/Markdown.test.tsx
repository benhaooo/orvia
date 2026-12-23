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

const plain = (text: string, live = false) =>
  render(text, live).replaceAll(' target="_blank" rel="noreferrer"', "");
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
  const a = link("https://a.com/x");

  it.each([
    ["见 https://a.com/x，然后继续", `见 ${a}，然后继续`],
    ["（https://a.com/x）里有", `（${a}）里有`],
    ["见 https://a.com/x.，再说", `见 ${a}.，再说`],
    ["见 https://a.com/x(b)，再说", `见 ${link("https://a.com/x(b)")}，再说`],
    ["见 www.a.com/x，再说", '见 <a href="http://www.a.com/x">www.a.com/x</a>，再说'],
  ])("到中文标点为止：%s", (text, html) => {
    expect(plain(text)).toContain(`<p>${html}</p>`);
  });

  it.each([
    ["见 https://a.com/x，这是**重点**", `见 ${a}，这是<strong>重点</strong>`],
    [
      "见 https://a.com/x，看[文档](https://b.com)。",
      `见 ${a}，看<a href="https://b.com">文档</a>。`,
    ],
    ["**https://a.com/x**、继续", `<strong>${a}</strong>、继续`],
    ["**见 https://a.com/x，然后**继续", `<strong>见 ${a}，然后</strong>继续`],
  ])("前后的格式照常解析：%s", (text, html) => {
    expect(plain(text)).toContain(`<p>${html}</p>`);
  });

  it.each([
    ["见 https://a.com/x, then **b**", `见 ${a}, then <strong>b</strong>`],
    ["`https://a.com，x`", "<code>https://a.com，x</code>"],
    ["[https://a.com，甲](https://b.com)", '<a href="https://b.com">https://a.com，甲</a>'],
    ["hello，world", "hello，world"],
  ])("不影响其他写法：%s", (text, html) => {
    expect(plain(text)).toContain(`<p>${html}</p>`);
  });

  it("输出过程中不露出补全用的占位内容", () => {
    const text = "见 https://a.com/x，看[文档](https://b.com)，再看**重点**。";
    for (let i = 1; i <= text.length; i++) {
      const shown = plain(text.slice(0, i), true).replace(/<[^>]*>/g, "");
      expect(shown).not.toMatch(/streamdown|\*|\]\(/);
    }
  });
});
