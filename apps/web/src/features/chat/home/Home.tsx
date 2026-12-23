import { useState } from "react";

import type { Me } from "@/features/auth";
import { PixelAvatar } from "@/features/persona";
import { FullBleedPane } from "@/layout/FullBleedPane";
import { toast } from "@/ui";
import { Clock, Doc, Message } from "@/ui/icons";

import { useCurrentAgent } from "../api";
import { Composer } from "../composer/Composer";
import { useChat } from "../store";

const EXAMPLES = [
  { icon: Doc, text: "列出我最近编辑的文档" },
  { icon: Message, text: "test 群昨天聊了什么？帮我总结一下" },
  { icon: Clock, text: "每个工作日早上 9 点，把 test 群前一天的讨论总结发给我" },
];

export function Home({ me }: { me: Me }) {
  const { agent, loaded } = useCurrentAgent();
  const send = useChat((s) => s.send);
  const [starting, setStarting] = useState(false);

  async function start(text: string) {
    setStarting(true);
    try {
      await send(text, agent?.id);
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setStarting(false);
    }
  }

  return (
    <FullBleedPane>
      <div className="flex h-full flex-col overflow-y-auto">
        <div className="mx-auto flex w-full max-w-[680px] flex-1 flex-col justify-center px-5 pt-(--head) pb-10">
          <div className="fade-up text-center">
            {agent && (
              <PixelAvatar
                persona={agent.persona}
                view="full"
                size={120}
                animate
                className="mx-auto"
              />
            )}
            <h1 className="mt-3 text-[28px] font-semibold tracking-tight">
              {greeting()}，{me.name}
            </h1>
            <p className="mt-2 text-[15px] text-muted">
              {agent
                ? agent.description || `我是${agent.name}，有什么可以帮你？`
                : loaded
                  ? "还没有可用的智能体，请联系管理员。"
                  : " "}
            </p>
          </div>
          <div className="mt-8">
            <Composer
              autoFocus
              disabled={!agent}
              attachments
              onSend={(t, files) => send(t, agent?.id, files)}
            />
          </div>
          <ul className="mt-6 space-y-1">
            {EXAMPLES.map(({ icon: Icon, text }) => (
              <li key={text}>
                <button
                  disabled={!agent || starting}
                  onClick={() => void start(text)}
                  className="flex w-full items-center gap-3 rounded-xl px-4 py-2.5 text-left text-[14.5px] text-muted transition hover:bg-sunken hover:text-fg disabled:opacity-50"
                >
                  <Icon className="h-4 w-4 shrink-0 text-faint" />
                  {text}
                </button>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </FullBleedPane>
  );
}

function greeting() {
  const h = new Date().getHours();
  return h < 6 ? "夜深了" : h < 11 ? "早上好" : h < 13 ? "中午好" : h < 18 ? "下午好" : "晚上好";
}
