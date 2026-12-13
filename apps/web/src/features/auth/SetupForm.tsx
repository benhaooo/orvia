import { useState, type FormEvent } from "react";

import { Button, Field, Input } from "@/ui";

import { useSetup, type SetupInput } from "./api";
import { enter } from "./session";

export function SetupForm() {
  const [v, setV] = useState<SetupInput>({
    code: "",
    company: "",
    name: "",
    email: "",
    password: "",
  });
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const setup = useSetup();
  const set = (k: keyof SetupInput) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setV({ ...v, [k]: e.target.value });

  function submit(e: FormEvent) {
    e.preventDefault();
    if (v.password !== confirm) {
      setMismatch(true);
      return;
    }
    setMismatch(false);
    setup.mutate(
      {
        ...v,
        code: v.code.trim(),
        company: v.company.trim(),
        name: v.name.trim(),
        email: v.email.trim(),
      },
      { onSuccess: () => enter("/admin") },
    );
  }

  return (
    <form onSubmit={submit} className="mt-10 space-y-4">
      <Field label="安装口令" hint="启动日志里的 setupCode，或运行 orvia setup-code">
        <Input
          value={v.code}
          onChange={set("code")}
          placeholder="XXXX-XXXX-XXXX"
          className="font-mono"
          autoComplete="off"
          spellCheck={false}
          required
        />
      </Field>
      <Field label="企业名称">
        <Input value={v.company} onChange={set("company")} maxLength={50} required />
      </Field>
      <Field label="你的名字">
        <Input value={v.name} onChange={set("name")} autoComplete="name" maxLength={50} required />
      </Field>
      <Field label="登录邮箱">
        <Input
          type="email"
          value={v.email}
          onChange={set("email")}
          autoComplete="username"
          required
        />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="密码">
          <Input
            type="password"
            value={v.password}
            onChange={set("password")}
            autoComplete="new-password"
            minLength={8}
            placeholder="至少 8 位"
            required
          />
        </Field>
        <Field label="再输一次">
          <Input
            type="password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            autoComplete="new-password"
            required
          />
        </Field>
      </div>
      {(mismatch || setup.error) && (
        <p className="text-[13px] text-bad">
          {mismatch ? "两次输入的密码不一样" : setup.error!.message}
        </p>
      )}
      <Button
        type="submit"
        variant="primary"
        className="h-12 w-full"
        loading={setup.isPending || setup.isSuccess}
      >
        创建并进入
      </Button>
    </form>
  );
}
