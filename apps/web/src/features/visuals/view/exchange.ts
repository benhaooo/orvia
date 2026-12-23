import { list, record, text, type Props } from "./props";

export interface Exchange {
  actors: string[];
  /** from、to 是参与方的序号；相同时表示自己做的事。 */
  messages: { from: number; to: number; label: string; dashed: boolean }[];
}

const MAX_ACTORS = 6;

/** 读取 `<sequence actors messages/>`；没有参与方时返回 null。 */
export function exchangeModel(props: Props): Exchange | null {
  const actors: string[] = [];
  /** 消息里可以写 id，也可以直接写名字。 */
  const index = new Map<string, number>();
  const add = (id: string, label = id) => {
    if (index.has(id) || actors.length === MAX_ACTORS) return;
    index.set(id, actors.length);
    index.set(label, actors.length);
    actors.push(label);
  };
  for (const a of list(props.actors)) {
    const id = text(a) ?? text(record(a).id) ?? text(record(a).label);
    if (id !== undefined) add(id, text(record(a).label));
  }
  const messages = list(props.messages).flatMap((m) => {
    const { from: a, to: b, label, dashed } = record(m);
    const [source, target] = [text(a), text(b) ?? text(a)];
    if (source === undefined || target === undefined) return [];
    add(source);
    add(target);
    const [from, to] = [index.get(source), index.get(target)];
    if (from === undefined || to === undefined) return [];
    return [{ from, to, label: text(label) ?? "", dashed: !!dashed }];
  });
  return actors.length > 0 ? { actors, messages } : null;
}
