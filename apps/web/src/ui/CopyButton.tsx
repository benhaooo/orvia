import { useState } from "react";

import { IconButton } from "./Button";
import { Check, Copy } from "./icons";
import { toast } from "./toast";

export function CopyButton({
  value,
  label = "复制",
  className,
}: {
  value: string;
  label?: string;
  className?: string;
}) {
  const [done, setDone] = useState(false);
  return (
    <IconButton
      label={done ? "已复制" : label}
      className={className}
      onClick={() =>
        void navigator.clipboard.writeText(value).then(
          () => {
            setDone(true);
            setTimeout(() => setDone(false), 1500);
          },
          () => toast("复制失败，请手动选择复制", "error"),
        )
      }
    >
      {done ? <Check className="h-4 w-4 text-ok" /> : <Copy className="h-4 w-4" />}
    </IconButton>
  );
}
