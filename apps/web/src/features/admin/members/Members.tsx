import type { Me } from "@/features/auth";
import { fmtTime } from "@/lib/format";
import { Avatar, Badge, Card, Empty, Loading, Select, Switch, Table, Td, Th, Tr, confirmDialog, cx, toast } from "@/ui";
import { useMembers, useUpdateMember } from "../api";
import { Page } from "../Page";
import type { Member } from "../types";

const ROLES = [
  { value: "member", label: "成员", hint: "使用智能体" },
  { value: "admin", label: "管理员", hint: "配置智能体，查看用量和审计" },
] as const;

export function Members({ me }: { me: Me }) {
  const { data: rows } = useMembers();
  const change = useUpdateMember();

  async function update(u: Member, body: { role?: string; status?: string }) {
    try {
      await change.mutateAsync({ id: u.id, ...body });
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  async function setActive(u: Member, active: boolean) {
    if (!active) {
      const ok = await confirmDialog({ title: `停用「${u.name}」？`, body: "停用后他不能登录网页，机器人也不再回应他。之后可以随时恢复。", confirmLabel: "停用", danger: true });
      if (!ok) return;
    }
    await update(u, { status: active ? "active" : "disabled" });
  }

  return (
    <Page title="成员" desc="第一次在飞书里找机器人或登录网页的人会自动加入。管理员可以配置智能体、查看审计和用量。">
      <Card className="overflow-hidden">
        {!rows ? (
          <Loading />
        ) : rows.length === 0 ? (
          <Empty>还没有成员</Empty>
        ) : (
          <Table minWidth={680}>
            <thead>
              <Tr>
                <Th>成员</Th>
                <Th>飞书授权</Th>
                <Th>对话次数</Th>
                <Th>最近使用</Th>
                <Th>角色</Th>
                <Th>启用</Th>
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
                        <span className="font-medium">{u.name}</span>
                        {self && <span className="text-xs text-faint">（你）</span>}
                      </div>
                    </Td>
                    <Td>
                      <Badge tone={u.authorized ? "ok" : "neutral"}>{u.authorized ? "已授权" : "未授权"}</Badge>
                    </Td>
                    <Td className="text-muted tabular-nums">{u.runs}</Td>
                    <Td className="text-muted tabular-nums">{fmtTime(u.lastActiveAt)}</Td>
                    <Td>
                      <Select size="sm" aria-label="角色" value={u.role} options={[...ROLES]} disabled={self} onChange={(role) => void update(u, { role })} className="w-[104px]" />
                    </Td>
                    <Td>
                      <Switch label="启用" checked={u.status === "active"} disabled={self} onChange={(v) => void setActive(u, v)} />
                    </Td>
                  </Tr>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>
    </Page>
  );
}
