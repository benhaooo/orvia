import { generate } from "./generate";
import { parseProgram } from "./program";
import type { Problem } from "./tree";

export type { Problem };

/**
 * 把界面源码编译成函数体，由运行时在沙箱里执行。
 * 源码写到一半时，编译已经写完的部分；写错的地方记在 problems 里，不影响其他内容。
 * writing 表示源码还在输出：写完之后就算缺了结尾，也要把已有的内容都显示出来。
 */
export function compile(source: string, writing = false): { code: string; problems: Problem[] } {
  const problems: Problem[] = [];
  const program = parseProgram(source, writing, (at, message) =>
    problems.push({ line: source.slice(0, at).split("\n").length, message }),
  );
  return { code: generate(program), problems };
}
