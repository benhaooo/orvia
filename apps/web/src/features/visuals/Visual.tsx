import {
  Component,
  lazy,
  memo,
  Suspense,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { toast } from "@/ui";

import { describe } from "./describe";
import { Sandbox } from "./sandbox/host";
import { useVisualStates } from "./store";
import type { UiNode } from "./types";
import { isBlank } from "./view/ready";

/** 组件和动画库比较大，回复里有图形时才下载。 */
const loadView = () => import("./view/UiTree");
const UiTree = lazy(loadView);

/** 告诉模型的显示内容最多这么长。 */
const SHOWN_LIMIT = 1500;

const drawn = new Map<string, UiNode[]>();

/** 一段可视化内容当前显示的文字；还没画出来时为空。 */
export const visualText = (id: string) => describe(drawn.get(id) ?? []);

/** 回复里的一段可视化内容。id 在刷新前后要保持不变，用来找回员工改过的值；同时要用作 key，换内容时重新挂载。 */
export const Visual = memo(function Visual({
  id,
  conversationId,
  source,
  live,
  open,
  onAsk,
}: {
  id: string;
  conversationId: string;
  source: string;
  /** 所在的回复还在输出，这段源码可能还会变长。 */
  live: boolean;
  /** 代码块还没写完。 */
  open: boolean;
  /** 把一句话放进输入框。要保持引用不变，否则别的回复输出时，这个界面也会跟着重画。 */
  onAsk: (text: string) => void;
}) {
  const [tree, setTree] = useState<UiNode[] | null>(null);
  const [failed, setFailed] = useState(false);
  // 写完时不能马上变：最后出现的那部分，动画还没播完。
  const [fresh] = useState(live);
  const sandbox = useRef<Sandbox>(null);
  const ask = useRef(onAsk);
  useEffect(() => {
    ask.current = onAsk;
  }, [onAsk]);

  useEffect(() => {
    // 和沙箱同时准备，不等界面算好了才去下载。失败时由下面的 ErrorBoundary 提示。
    loadView().catch(() => {});
    const { entries, save } = useVisualStates.getState();
    const box = new Sandbox(entries.find((e) => e.id === id)?.state ?? {}, {
      onTree(next) {
        setTree(next);
        drawn.set(id, next);
        setFailed(false);
      },
      onFail: () => setFailed(true),
      onState: (state, next) =>
        save({ id, conversationId, state, shown: describe(next, SHOWN_LIMIT) }),
      onEffect(effect) {
        if (effect.kind === "ask") ask.current(effect.text);
        else
          void navigator.clipboard.writeText(effect.text).then(
            () => toast("已复制"),
            () => toast("复制失败，请手动选择复制", "error"),
          );
      },
    });
    sandbox.current = box;
    return () => box.dispose();
  }, [id, conversationId]);

  // 放在创建沙箱的 effect 之后，首次渲染时也能拿到它。
  const writing = live && open;
  useEffect(() => sandbox.current?.write(source, writing), [source, writing]);

  const broken = failed || tree?.every(isBlank);
  if (!live && broken) return <Broken />;
  // 图形和文字一样是回复的一部分：第一项出现之前，光标停在这里，和等下一个字时一样。
  const waiting = live && (
    <div className="caret">
      <p />
    </div>
  );
  if (!tree || broken) return waiting;
  return (
    <ErrorBoundary fallback={<Broken />}>
      <Suspense fallback={waiting}>
        <UiTree
          tree={tree}
          drawing={writing}
          fresh={fresh}
          framed={isGroup(source)}
          fire={(path, prop, value) => sandbox.current?.fire(path, prop, value)}
        />
      </Suspense>
    </ErrorBoundary>
  );
});

/** 看第一个标签就能定下来：如果等出现控件再加边框，已经显示的内容会被推开。 */
export function isGroup(source: string): boolean {
  const first = source.search(/^[ \t]*<[A-Za-z]/m);
  if (first < 0) return false;
  return /^\s*<box\b/i.test(source.slice(first)) || /\buseState\s*\(/.test(source.slice(0, first));
}

const Broken = () => (
  <p className="text-[14px] text-faint">这部分内容没能显示出来。可以让我换成文字或表格再答一次。</p>
);

/** 界面内容由模型给出，万一画不出来，只让这个界面显示提示，不影响整个对话页。 */
class ErrorBoundary extends Component<{ fallback: ReactNode; children: ReactNode }> {
  state = { failed: false };
  static getDerivedStateFromError = () => ({ failed: true });
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
