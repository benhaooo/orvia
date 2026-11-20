/**
 * A document's plain text (Feishu gives no structure): the first line is the title, short lines that don't end like a
 * sentence ("一、适用范围", "注意事项") read as headings, the rest as paragraphs.
 */
export function DocView({ text }: { text: string }) {
  const [title, ...rest] = text.trim().split("\n");
  const lines = rest.map((l) => l.trim()).filter(Boolean);
  return (
    <article className="mx-auto max-w-[680px] px-6 py-6 text-[15px] leading-[1.8]">
      <h1 className="mb-4 text-[22px] leading-snug font-semibold tracking-tight">{title}</h1>
      {lines.map((l, i) =>
        isHeading(l, lines[i + 1]) ? (
          <h2 key={i} className="mt-6 mb-2 text-[16.5px] font-semibold">
            {l}
          </h2>
        ) : (
          <p key={i} className="my-2 whitespace-pre-wrap">
            {l}
          </p>
        ),
      )}
    </article>
  );
}

function isHeading(line: string, next: string | undefined) {
  if (!next || line.length > 24) return false;
  if (/^[一二三四五六七八九十]+、/.test(line) || /^第.{1,3}[章节部分]/.test(line)) return true;
  return !/[。；;：:，,.!?！？）)」”]$/.test(line) && !/^\d+[.、]/.test(line);
}
