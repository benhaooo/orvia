import { fmtTime } from "@/lib/format";
import { Button, Dialog, Empty, confirmDialog, toast } from "@/ui";
import { Spinner } from "@/ui/icons";
import { useGrants, useRevokeGrant } from "./api";

/** 我的授权: the systems agents may use with your own account, each revocable. */
export function GrantsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { data } = useGrants(open);
  const revoke = useRevokeGrant();

  async function remove(id: string, name: string) {
    if (!(await confirmDialog({ title: `撤销对「${name}」的授权？`, body: "撤销后智能体不能再用你的账号访问它；下次用到时会再请你授权。", confirmLabel: "撤销", danger: true }))) return;
    revoke.mutate(id, { onSuccess: () => toast("已撤销"), onError: (e) => toast(e.message, "error") });
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="我的授权" description="智能体可以用你自己的账号访问这些系统，只能看到你本来就有权限的内容。">
      {!data ? (
        <div className="grid h-24 place-items-center">
          <Spinner className="h-5 w-5 text-faint" />
        </div>
      ) : data.length === 0 ? (
        <Empty className="py-6">还没有授权过任何系统</Empty>
      ) : (
        <ul className="divide-y divide-line rounded-xl border border-line">
          {data.map((g) => (
            <li key={g.id} className="flex items-center gap-3 px-3.5 py-3">
              <div className="min-w-0 flex-1">
                <div className="truncate text-[14px] font-medium">{g.name}</div>
                <div className="mt-0.5 text-xs text-faint">授权于 {fmtTime(g.createdAt)}</div>
              </div>
              <Button size="sm" variant="ghost" className="text-bad" onClick={() => void remove(g.id, g.name)}>
                撤销
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  );
}
