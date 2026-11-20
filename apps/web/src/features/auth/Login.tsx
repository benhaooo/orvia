import { Logo } from "@/ui/icons";

const POINTS = [
  { title: "查资料", text: "按你自己的权限搜索、阅读飞书文档和知识库" },
  { title: "办事情", text: "帮你给同事、群聊发消息，发之前先让你确认" },
  { title: "随处可用", text: "网页和飞书里的机器人，是同一个助手" },
];

export function Login() {
  const next = location.pathname + location.search;
  const href = `/api/auth/feishu?next=${encodeURIComponent(next === "/login" ? "/" : next)}`;

  return (
    <div className="relative flex min-h-full items-center justify-center overflow-hidden px-4 py-10">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-x-0 -top-40 h-[480px]"
        style={{ background: "radial-gradient(50% 60% at 50% 40%, var(--accent-soft), transparent 70%)" }}
      />
      <div className="fade-up relative w-full max-w-[400px]">
        <div className="mb-8 flex items-center justify-center gap-2.5">
          <Logo className="h-9 w-9" />
          <span className="text-xl font-semibold tracking-tight">Orvia</span>
        </div>

        <div className="rounded-2xl border border-line bg-panel p-7 shadow-[0_1px_2px_rgba(16,24,40,.04),0_16px_40px_-16px_rgba(16,24,40,.18)]">
          <h1 className="text-[22px] font-semibold tracking-tight">登录企业智能助手</h1>
          <p className="mt-1.5 text-sm text-muted">用飞书账号登录，不需要另外注册。</p>

          <a
            href={href}
            className="mt-6 flex h-11 w-full items-center justify-center gap-2.5 rounded-xl bg-accent text-sm font-medium text-accent-fg transition hover:brightness-110"
          >
            <FeishuMark />
            使用飞书登录
          </a>

          <ul className="mt-7 space-y-3.5 border-t border-line pt-6">
            {POINTS.map((p) => (
              <li key={p.title} className="flex gap-3">
                <span className="mt-[7px] h-1.5 w-1.5 shrink-0 rounded-full bg-accent" />
                <span className="text-sm leading-relaxed">
                  <span className="font-medium">{p.title}</span>
                  <span className="text-muted"> · {p.text}</span>
                </span>
              </li>
            ))}
          </ul>
        </div>

        <p className="mt-6 text-center text-xs text-faint">登录即表示你同意按企业的规定使用本服务</p>
      </div>
    </div>
  );
}

/** A neutral bird-in-flight mark (not Feishu's logo) to signal "sign in with Feishu". */
function FeishuMark() {
  return (
    <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 12c4-1 7-4 9-8 1 4 4 7 9 8-5 1-8 4-9 8-2-4-5-7-9-8z" />
    </svg>
  );
}
