import { useState } from "react";

import { Button, Dialog, Field, Input, toast } from "@/ui";

import { useChangePassword } from "./api";

export function ChangePasswordDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const change = useChangePassword();
  const mismatch = confirm !== "" && password !== confirm;

  function close(o: boolean) {
    if (!o) {
      setCurrent("");
      setPassword("");
      setConfirm("");
      change.reset();
    }
    onOpenChange(o);
  }

  function save() {
    change.mutate(
      { current, password },
      {
        onSuccess: () => {
          toast("密码已修改，其他设备上的登录已退出");
          close(false);
        },
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={close}
      title="修改密码"
      footer={
        <>
          <Button onClick={() => close(false)}>取消</Button>
          <Button
            variant="primary"
            loading={change.isPending}
            disabled={!current || password.length < 8 || password !== confirm}
            onClick={save}
          >
            保存
          </Button>
        </>
      }
    >
      <form className="space-y-4" onSubmit={(e) => e.preventDefault()}>
        <Field label="当前密码">
          <Input
            type="password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
            autoComplete="current-password"
          />
        </Field>
        <Field label="新密码" hint="至少 8 位">
          <Input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
          />
        </Field>
        <Field label="再输一次">
          <Input
            type="password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            autoComplete="new-password"
          />
        </Field>
        {(mismatch || change.error) && (
          <p className="text-[13px] text-bad">
            {mismatch ? "两次输入的密码不一样" : change.error!.message}
          </p>
        )}
      </form>
    </Dialog>
  );
}
