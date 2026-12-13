import { fmtTime } from "@/lib/format";
import { Button, Empty, confirmDialog, toast } from "@/ui";
import { Spinner } from "@/ui/icons";

import { useGrants, useRevokeGrant } from "./api";

/** 当前用户已授权智能体代为访问的连接器列表，支持逐项撤销。 */
export function GrantsList() {
  const { data } = useGrants(true);
  const revoke = useRevokeGrant();

  async function remove(id: string, name: string) {
    if (
      !(await confirmDialog({
        title: `撤销对「${name}」的授权？`,
        body: "撤销后智能体不能再用你的账号访问它；下次用到时会再请你授权。",
        confirmLabel: "撤销",
        danger: true,
      }))
    )
      return;
    revoke.mutate(id, {
      onSuccess: () => toast("已撤销"),
      onError: (e) => toast(e.message, "error"),
    });
  }

  if (!data) {
    return (
      <div className="grid h-20 place-items-center">
        <Spinner className="h-5 w-5 text-faint" />
      </div>
    );
  }
  if (data.length === 0) return <Empty className="py-6">还没有授权过任何系统</Empty>;
  return (
    <ul className="divide-y divide-line">
      {data.map((g) => (
        <li key={g.id} className="flex items-center gap-3 px-5 py-3.5">
          <div className="min-w-0 flex-1">
            <div className="truncate text-[14px] font-medium">{g.name}</div>
            <div className="mt-0.5 text-xs text-faint">授权于 {fmtTime(g.createdAt)}</div>
          </div>
          <Button
            size="sm"
            variant="ghost"
            className="text-bad"
            onClick={() => void remove(g.id, g.name)}
          >
            撤销
          </Button>
        </li>
      ))}
    </ul>
  );
}
