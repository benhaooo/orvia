const NUMBER = /\d[\d,]*(?:\.\d+)?/g;

/** 两段文字只有数字不同时，把数字换成中间的值；其他部分也变了就直接用新的。 */
export function blend(from: string, to: string, part: number): string {
  if (from.replace(NUMBER, "0") !== to.replace(NUMBER, "0")) return to;
  const before = from.match(NUMBER)?.map(parse) ?? [];
  let i = 0;
  return to.replace(NUMBER, (written) => {
    const start = before[i++];
    const value = start + (parse(written) - start) * part;
    const digits = written.split(".")[1]?.length ?? 0;
    return value.toLocaleString("en-US", {
      minimumFractionDigits: digits,
      maximumFractionDigits: digits,
      useGrouping: written.includes(","),
    });
  });
}

const parse = (s: string) => Number(s.replaceAll(",", ""));
