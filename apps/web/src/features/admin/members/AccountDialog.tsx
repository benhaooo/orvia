import { useState } from "react";

import { Button, Dialog, Field, Input, Segmented, toast } from "@/ui";

import { useCreateAccount, useSetAccount } from "../api";
import type { Member } from "../types";

/** 传入 member 时用于修改该成员的登录邮箱与密码；未传时用于新增密码登录成员。 */
export function AccountDialog({
  member,
  open,
  onOpenChange,
}: {
  member?: Member;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState(member?.email ?? "");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<"member" | "admin">("member");
  const create = useCreateAccount();
  const set = useSetAccount();
  const busy = create.isPending || set.isPending;
  const error = create.error ?? set.error;
  // 未设置过密码的成员必须填写新密码；已有密码的成员留空则保持原密码不变。
  const needsPassword = !member?.hasPassword;

  function close(o: boolean) {
    if (!o) {
      setName("");
      setEmail(member?.email ?? "");
      setPassword("");
      setRole("member");
      create.reset();
      set.reset();
    }
    onOpenChange(o);
  }

  const done = (text: string) => () => {
    toast(text);
    close(false);
  };

  function save() {
    if (member)
      set.mutate(
        { id: member.id, email: email.trim(), password },
        { onSuccess: done(password ? "已保存，对方需要用新密码重新登录" : "已保存") },
      );
    else
      create.mutate(
        { name: name.trim(), email: email.trim(), password, role },
        { onSuccess: done("已添加，把邮箱和密码告诉对方就能登录") },
      );
  }

  const ready =
    (member || name.trim()) &&
    email.trim() &&
    (password.length >= 8 || (!needsPassword && password === ""));

  return (
    <Dialog
      open={open}
      onOpenChange={close}
      title={member ? `「${member.name}」的账号密码` : "添加成员"}
      description={
        member
          ? "用邮箱和密码登录网页。"
          : "添加一个用邮箱和密码登录的成员。用单点登录或飞书的人第一次登录时会自动加入，不用在这里添加。"
      }
      footer={
        <>
          <Button onClick={() => close(false)}>取消</Button>
          <Button variant="primary" loading={busy} disabled={!ready} onClick={save}>
            {member ? "保存" : "添加"}
          </Button>
        </>
      }
    >
      <form className="space-y-4" onSubmit={(e) => e.preventDefault()}>
        {!member && (
          <Field label="名字">
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={50}
              autoComplete="off"
            />
          </Field>
        )}
        <Field label="邮箱" hint="用来登录">
          <Input
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            autoComplete="off"
          />
        </Field>
        <Field
          label={member?.hasPassword ? "新密码" : "初始密码"}
          hint={
            member?.hasPassword
              ? "留空表示不修改；修改后对方在其他设备上的登录会退出"
              : "至少 8 位，登录后可以自己修改"
          }
        >
          <Input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
          />
        </Field>
        {!member && (
          <Field label="角色">
            <Segmented
              value={role}
              onChange={setRole}
              options={[
                { value: "member", label: "成员" },
                { value: "admin", label: "管理员" },
              ]}
            />
          </Field>
        )}
        {error && <p className="text-[13px] text-bad">{error.message}</p>}
      </form>
    </Dialog>
  );
}
