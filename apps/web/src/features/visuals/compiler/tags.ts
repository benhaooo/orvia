// 各个标签读法上的区别。新增标签时在这里登记。

/** 这些标签没有内容，模型常忘记写 `/`。 */
export const EMPTY = new Set(
  "br chart divider flow gantt hr icon input progress sequence slider".split(" "),
);
/** 这些属性是一条条数据，写完一条就能先显示一条；其余属性要等标签写完，免得滑块先按默认范围出现。 */
export const PROGRESSIVE: Record<string, string[]> = {
  flow: ["nodes", "edges"],
  gantt: ["tasks"],
  sequence: ["messages"],
};
/** 里面的内容横着排，后来的会挤开前面的，所以整行写完再显示。 */
export const WHOLE = new Set(["row", "grid-row", "table-row"]);
/** 这些标签用来布局，文字都写在更里层的标签里，所以直接写在这里的 `const` 是代码，不用别的标记来区分。 */
export const LAYOUT = new Set(
  "box card column grid grid-item grid-row list row steps table table-row timeline".split(" "),
);
/** 里面的大括号是代码示例的一部分。 */
export const VERBATIM = new Set(["code", "pre"]);
