export type Segment =
  | { kind: "markdown"; text: string }
  /** closed 为 false 表示图形还在输出。 */
  | { kind: "ui"; source: string; closed: boolean };

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`]*)$/;
const TAGS = /^\s*<[A-Za-z]/m;
/** 直接写在正文里也认的标签。 */
const BARE =
  /^ {0,3}<(box|callout|card|chart|flow|gantt|grid|row|sequence|stat|steps|timeline)(?=[\s/>]|$)/;

/**
 * 把回复文字分成 Markdown 和图形（```ui 代码块）。写在其他代码块里的 ```ui 是给人看的示例，不当作图形。
 * 模型不总是照格式写，几种常见的写法也认：代码块写成 `<ui>…</ui>`；标签不放进代码块，直接写在正文里；声明和标签拆成两处，这里拼回一个。
 */
export function splitReply(text: string): Segment[] {
  const out: Segment[] = [];
  let lines: string[] = [];
  let fence: { mark: string; ui: boolean } | null = null;
  /** 正在读的、直接写在正文里的标签名。 */
  let bare: string | null = null;
  const flush = (closed = true) => {
    const source = lines.join("\n");
    lines = [];
    if (!fence?.ui && !bare) {
      if (source.trim()) out.push({ kind: "markdown", text: source });
      return;
    }
    const last = out.at(-1);
    if (last?.kind === "ui" && !TAGS.test(last.source)) {
      last.source += `\n${source}`;
      last.closed = closed;
    } else out.push({ kind: "ui", source, closed });
  };
  const all = text.split("\n");
  /** 正在读的代码块是用 `<ui>` 开头的。 */
  let tagged = false;
  for (const [i, line] of all.entries()) {
    // 开头还没写完（```、```u、<call）时先不显示，免得闪出代码块或半截标签。
    if (!fence && !bare && i === all.length - 1 && /^ {0,3}(?:`{1,3}u?|<[a-z]*)$/.test(line)) break;
    if (!fence && !bare && /^ {0,3}<ui>\s*$/.test(line)) {
      flush();
      fence = { mark: "<ui>", ui: true };
      tagged = true;
      continue;
    }
    if (tagged && fence) {
      // 末尾的 `</u` 还没写完，不能当成源码。
      if (i === all.length - 1 && /^\s*<\/?u?i?$/.test(line)) break;
      if (/^\s*<\/ui>\s*$/.test(line)) {
        flush();
        fence = null;
        tagged = false;
      } else lines.push(line);
      continue;
    }
    const m = bare ? null : FENCE.exec(line);
    if (fence) {
      const closes =
        m && !m[2].trim() && m[1][0] === fence.mark[0] && m[1].length >= fence.mark.length;
      if (closes && fence.ui) {
        flush();
        fence = null;
        continue;
      }
      if (closes) fence = null;
    } else if (m) {
      const ui = m[2].trim() === "ui";
      if (ui) flush();
      fence = { mark: m[1], ui };
      if (ui) continue;
    } else if (!bare) {
      const tag = BARE.exec(line)?.[1];
      if (tag) {
        flush();
        bare = tag;
      }
    }
    lines.push(line);
    if (bare && ends(lines.join("\n"), bare)) {
      flush();
      bare = null;
    }
  }
  flush(false);
  return out;
}

/** 从 `<name` 开始的这段源码，标签是不是已经结束。 */
function ends(source: string, name: string): boolean {
  const code = source.trimEnd();
  const count = (pattern: string) => code.match(new RegExp(pattern, "g"))?.length ?? 0;
  if (code.endsWith(`</${name}>`)) return count(`</${name}>`) >= count(`<${name}[\\s/>]`);
  // 里面没有别的标签，以 `/>` 结束的就是自己。
  return code.endsWith("/>") && count("<[a-z]") === 1;
}

/** 文字里有几个图形。流式输出时每来一段都会调用，不可能有图形的文字直接跳过。 */
export const countVisuals = (text: string) =>
  /`{3}|~{3}|^ {0,3}<[a-z]/m.test(text)
    ? splitReply(text).filter((s) => s.kind === "ui").length
    : 0;
