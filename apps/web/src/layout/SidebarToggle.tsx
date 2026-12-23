import { IconButton } from "@/ui";
import { PanelLeft } from "@/ui/icons";

import { useFrame } from "./AppFrame";

export function SidebarToggle() {
  const { toggleSidebar } = useFrame();
  return (
    <IconButton label="显示/隐藏侧栏" onClick={toggleSidebar}>
      <PanelLeft className="h-[18px] w-[18px]" />
    </IconButton>
  );
}
