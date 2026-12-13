import { useState } from "react";

import type { Me } from "@/features/auth";
import { fmtTime } from "@/lib/format";
import {
  Avatar,
  Badge,
  Button,
  Card,
  Empty,
  IconButton,
  Loading,
  Menu,
  MenuItem,
  Select,
  Switch,
  Table,
  Td,
  Th,
  Tr,
  confirmDialog,
  cx,
  toast,
} from "@/ui";
import { Lock, More, Plus, X } from "@/ui/icons";

import { useMembers, useRemovePassword, useUpdateMember } from "../api";
import { Page } from "../Page";
import type { Member } from "../types";
import { AccountDialog } from "./AccountDialog";

const ROLES = [
  { value: "member", label: "成员", hint: "使用智能体" },
  { value: "admin", label: "管理员", hint: "配置智能体，查看用量和审计" },
] as const;

export function Members({ me }: { me: Me }) {
  const { data: rows } = useMembers();
  const change = useUpdateMember();
  const removePassword = useRemovePassword();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<Member | null>(null);
  // 仅当存在飞书登录成员时，才需要展示「飞书授权」列。
  const feishu = rows?.some((u) => u.signIns.some((s) => s.type === "feishu")) ?? false;

  async function update(u: Member, body: { role?: string; status?: string }) {
    try {
      await change.mutateAsync({ id: u.id, ...body });
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  async function setActive(u: Member, active: boolean) {
    if (!active) {
      const ok = await confirmDialog({
        title: `停用「${u.name}」？`,
        body: "停用后对方不能登录网页，机器人也不再回应。之后可以随时恢复。",
        confirmLabel: "停用",
        danger: true,
      });
      if (!ok) return;
    }
    await update(u, { status: active ? "active" : "disabled" });
  }

  async function dropPassword(u: Member) {
    const ok = await confirmDialog({
      title: `取消「${u.name}」的账号密码登录？`,
      body: "之后只能用单点登录或飞书登录。",
      confirmLabel: "取消密码登录",
      danger: true,
    });
    if (!ok) return;
    removePassword.mutate(u.id, {
      onSuccess: () => toast("已取消"),
      onError: (e) => toast(e.message, "error"),
    });
  }

  return (
    <Page
      title="成员"
      desc="用单点登录或飞书第一次登录的人会自动加入；用账号密码登录的成员在这里添加。管理员可以配置智能体、查看审计和用量。"
      actions={
        <Button
          size="sm"
          variant="primary"
          icon={<Plus className="h-3.5 w-3.5" />}
          onClick={() => setAdding(true)}
        >
          添加成员
        </Button>
      }
    >
      <Card className="overflow-hidden">
        {!rows ? (
          <Loading />
        ) : rows.length === 0 ? (
          <Empty>还没有成员</Empty>
        ) : (
          <Table minWidth={feishu ? 880 : 780}>
            <thead>
              <Tr>
                <Th>成员</Th>
                <Th>登录方式</Th>
                {feishu && <Th>飞书授权</Th>}
                <Th>对话次数</Th>
                <Th>最近使用</Th>
                <Th>角色</Th>
                <Th>启用</Th>
                <Th className="w-10" />
              </Tr>
            </thead>
            <tbody>
              {rows.map((u) => {
                const self = u.id === me.id;
                return (
                  <Tr key={u.id} className={cx(u.status === "disabled" && "opacity-55")}>
                    <Td>
                      <div className="flex items-center gap-2.5">
                        <Avatar name={u.name} src={u.avatarUrl} className="h-7 w-7 text-[11px]" />
                        <div className="min-w-0">
                          <div className="flex items-center gap-1">
                            <span className="font-medium">{u.name}</span>
                            {self && <span className="text-xs text-faint">（你）</span>}
                          </div>
                          {u.email && <div className="truncate text-xs text-muted">{u.email}</div>}
                        </div>
                      </div>
                    </Td>
                    <Td>
                      <SignIns u={u} />
                    </Td>
                    {feishu && (
                      <Td>
                        <Badge tone={u.authorized ? "ok" : "neutral"}>
                          {u.authorized ? "已授权" : "未授权"}
                        </Badge>
                      </Td>
                    )}
                    <Td className="text-muted tabular-nums">{u.runs}</Td>
                    <Td className="text-muted tabular-nums">{fmtTime(u.lastActiveAt)}</Td>
                    <Td>
                      <Select
                        size="sm"
                        aria-label="角色"
                        value={u.role}
                        options={[...ROLES]}
                        disabled={self}
                        onChange={(role) => void update(u, { role })}
                        className="w-[104px]"
                      />
                    </Td>
                    <Td>
                      <Switch
                        label="启用"
                        checked={u.status === "active"}
                        disabled={self}
                        onChange={(v) => void setActive(u, v)}
                      />
                    </Td>
                    <Td>
                      <Menu
                        align="end"
                        trigger={
                          <IconButton label="更多">
                            <More className="h-4 w-4" />
                          </IconButton>
                        }
                      >
                        <MenuItem
                          icon={<Lock className="h-4 w-4" />}
                          onSelect={() => setTimeout(() => setEditing(u))}
                        >
                          {u.hasPassword ? "修改邮箱和密码" : "设置账号密码登录"}
                        </MenuItem>
                        {u.hasPassword && (
                          <MenuItem
                            icon={<X className="h-4 w-4" />}
                            danger
                            onSelect={() => void dropPassword(u)}
                          >
                            取消密码登录
                          </MenuItem>
                        )}
                      </Menu>
                    </Td>
                  </Tr>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>
      <AccountDialog open={adding} onOpenChange={setAdding} />
      {editing && (
        <AccountDialog
          key={editing.id}
          member={editing}
          open
          onOpenChange={(o) => !o && setEditing(null)}
        />
      )}
    </Page>
  );
}

function SignIns({ u }: { u: Member }) {
  const list = [
    ...u.signIns.map((s) => (s.type === "feishu" ? "飞书" : "单点登录")),
    ...(u.hasPassword ? ["账号密码"] : []),
  ];
  if (list.length === 0) return <span className="text-faint">—</span>;
  return (
    <div className="flex flex-wrap gap-1">
      {[...new Set(list)].map((s) => (
        <Badge key={s}>{s}</Badge>
      ))}
    </div>
  );
}
