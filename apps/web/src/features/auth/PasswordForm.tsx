import { useState, type FormEvent } from "react";

import { Button, Input, cx } from "@/ui";

import { usePasswordLogin } from "./api";
import { enter, nextPath } from "./session";

export function PasswordForm({ className }: { className?: string }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const login = usePasswordLogin();

  function submit(e: FormEvent) {
    e.preventDefault();
    login.mutate({ email: email.trim(), password }, { onSuccess: () => enter(nextPath()) });
  }

  return (
    <form onSubmit={submit} className={cx("space-y-3", className)}>
      <Input
        className="h-11"
        type="email"
        name="email"
        autoComplete="username"
        placeholder="邮箱"
        aria-label="邮箱"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        required
      />
      <Input
        className="h-11"
        type="password"
        name="password"
        autoComplete="current-password"
        placeholder="密码"
        aria-label="密码"
        value={password}
        onChange={(e) => setPassword(e.target.value)}
        required
      />
      {login.error && <p className="text-[13px] text-bad">{login.error.message}</p>}
      <Button
        type="submit"
        variant="primary"
        className="h-12 w-full"
        loading={login.isPending || login.isSuccess}
      >
        登录
      </Button>
    </form>
  );
}
