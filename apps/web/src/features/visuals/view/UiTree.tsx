import type { ReactNode } from "react";

import { cx } from "@/ui";

import type { UiNode } from "../types";
import { Chart } from "./chart/Chart";
import * as C from "./controls";
import * as D from "./data";
import { Flow } from "./flow/Flow";
import { Gantt } from "./Gantt";
import * as L from "./layout";
import { Animated, Presence } from "./motion";
import { place, placeInGrid, type Piece } from "./place";
import type { ElementNode, ViewProps } from "./props";
import { ready } from "./ready";
import { Sequence } from "./Sequence";
import * as S from "./story";
import * as T from "./text";

const VIEWS: Record<string, (p: ViewProps) => ReactNode> = {
  box: L.Box,
  column: L.Box,
  "grid-item": L.Box,
  row: L.Row,
  grid: L.Grid,
  card: L.Card,
  divider: L.Divider,
  hr: L.Divider,
  spacer: L.Spacer,
  text: T.Text,
  title: T.Title,
  caption: T.Caption,
  label: T.Label,
  bold: T.Bold,
  br: () => <br />,
  code: T.Code,
  pre: T.Pre,
  link: T.Link,
  badge: T.Badge,
  icon: T.Icon,
  button: C.Button,
  "segmented-control": C.SegmentedControl,
  select: C.Select,
  "radio-group": C.RadioGroup,
  radio: C.Radio,
  checkbox: C.Checkbox,
  switch: C.Switch,
  slider: C.Slider,
  input: C.Input,
  textarea: C.Textarea,
  table: D.Table,
  "table-row": D.TableRow,
  "table-cell": D.TableCell,
  list: D.List,
  "list-item": D.ListItem,
  progress: D.Progress,
  chart: Chart,
  stat: S.Stat,
  callout: S.Callout,
  steps: S.Steps,
  step: S.Step,
  timeline: S.Timeline,
  event: S.Event,
  flow: Flow,
  sequence: Sequence,
  gantt: Gantt,
};

/** 这些标签把子节点逐个排开；连续的文字和行内标签要先并成一行，否则 `共 {n} 项` 会被拆成三块。 */
const CONTAINERS = new Set(["box", "column", "grid-item", "row", "grid", "card"]);
/** 子节点横着排开的标签。 */
const SIDE_BY_SIDE = new Set(["row", "grid", "grid-row"]);
const INLINE = new Set(["bold", "code", "link", "br"]);
/** 表格里只能出现行和单元格，多余的内容会让浏览器打乱结构。 */
const ONLY: Record<string, string> = { table: "table-row", "table-row": "table-cell" };

type Fire = (path: string, prop: string, value?: unknown) => void;

/** framed：成组的内容加边框，和正文区分开；单独一张图直接排在正文里。 */
const UiTree = ({
  tree,
  framed,
  drawing,
  fresh,
  fire,
}: {
  tree: UiNode[];
  framed: boolean;
  /** 后面还有内容没写完。 */
  drawing: boolean;
  /** 打开时回复正在输出，播放出现动画。 */
  fresh: boolean;
  fire: Fire;
}) => (
  <Animated fresh={fresh} writing={drawing}>
    <div
      className={cx(
        "flex min-w-0 flex-col gap-3 text-[15px] leading-relaxed whitespace-pre-line [--surface:var(--panel)]",
        framed ? "framed rounded-2xl border border-line p-4 shadow-soft md:p-5" : "py-1",
      )}
    >
      <Presence>
        {nodes({ path: "", tag: "box", props: {}, on: [], children: tree }, fire)}
      </Presence>
    </div>
  </Animated>
);
export default UiTree;

function nodes(parent: ElementNode, fire: Fire): ReactNode[] {
  const list = parent.children;
  if (parent.tag in ONLY)
    return list.flatMap((n) => ("tag" in n && n.tag === ONLY[parent.tag] ? [view(n, fire)] : []));
  if (!CONTAINERS.has(parent.tag)) {
    const last = list.findLastIndex((n) => "tag" in n);
    return list.map((n, i) => view(n, fire, i === last));
  }
  if (parent.tag === "grid")
    return placeInGrid({ ...parent, children: ready(parent) }, (line) => cut(line, fire));
  return place(parent, cut({ ...parent, children: ready(parent) }, fire));
}

/** 把子节点切成一项一项的；连续的文字和行内标签并成一项。 */
function cut(parent: ElementNode, fire: Fire): Piece[] {
  const pieces: Piece[] = [];
  let run: UiNode[] = [];
  const flush = () => {
    // 横排和网格里挨着的几个 `<bold>` 是几项，中间夹着文字的才是一句话。
    if (
      SIDE_BY_SIDE.has(parent.tag) &&
      run.length > 1 &&
      run.every((n) => "tag" in n && n.tag !== "br")
    )
      for (const n of run) pieces.push({ path: n.path, props: {}, content: view(n, fire) });
    else if (run.length > 0)
      pieces.push({
        path: run[0].path,
        props: {},
        content: (
          <span key={run[0].path} className="min-w-0">
            {run.map((n) => view(n, fire))}
          </span>
        ),
      });
    run = [];
  };
  for (const n of parent.children) {
    if ("text" in n || INLINE.has(n.tag)) run.push(n);
    else {
      flush();
      const swatch = parent.tag === "row" && L.isSwatch(n);
      const content = swatch ? <L.Swatch key={n.path} props={n.props} /> : view(n, fire);
      pieces.push({
        path: n.path,
        tag: n.tag,
        props: swatch ? {} : n.props,
        empty: n.children.length === 0,
        content,
      });
    }
  }
  flush();
  return pieces;
}

function view(n: UiNode, fire: Fire, last?: boolean): ReactNode {
  if ("text" in n) return n.text;
  const children = nodes(n, fire);
  const View = Object.hasOwn(VIEWS, n.tag) ? VIEWS[n.tag] : null;
  // 不认识的标签只显示里面的内容。
  if (!View) return children;
  return (
    <View
      key={n.path}
      node={n}
      props={n.props}
      last={last}
      fire={(prop, value) => n.on.includes(prop) && fire(n.path, prop, value)}
    >
      {children}
    </View>
  );
}
