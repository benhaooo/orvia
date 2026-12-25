package sandbox

import (
	"context"
	"fmt"
	"strings"
	"time"

	"orvia/internal/skills"
)

// compatLinks 为兼容面向 claude.ai / Claude Code 编写的技能而创建的软链接，映射到本系统的实际路径。
const compatLinks = "mkdir -p /mnt/skills /mnt/user-data /root/.claude" +
	" && ln -sfn /skills /mnt/skills/public && ln -sfn /skills /mnt/skills/user && ln -sfn /skills /mnt/skills/examples" +
	" && ln -sfn /workspace/inputs /mnt/user-data/uploads && ln -sfn /workspace/outputs /mnt/user-data/outputs" +
	" && ln -sfn /skills /root/.claude/skills"

func writeSkills(ctx context.Context, sbx *Sandbox, list []skills.Usable) error {
	archive, err := skills.Bundle(list)
	if err != nil {
		return err
	}
	if err := sbx.WriteFile(ctx, "/tmp/orvia-skills.tgz", archive); err != nil {
		return err
	}
	// 沙箱内核默认关闭内存超分（无 swap 且内存较小），会导致技能里调用的 Chromium（如 HTML 转 PDF）因申请大块虚拟内存失败而崩溃；
	// 开启 overcommit_memory 使其表现接近普通机器，该状态不随暂停/重建持久化，因此每次打开沙箱时都设置一次。
	out, err := sbx.Run(ctx, "echo 1 > /proc/sys/vm/overcommit_memory 2>/dev/null; chmod -R u+w "+skillsDir+" 2>/dev/null; rm -rf "+skillsDir+" && mkdir -p "+skillsDir+
		" && tar xzf /tmp/orvia-skills.tgz -C "+skillsDir+" && rm -f /tmp/orvia-skills.tgz && chmod -R a-w "+skillsDir+
		" && mkdir -p /workspace/inputs /workspace/outputs && "+compatLinks, "/", 60*time.Second, nil)
	if err != nil {
		return err
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("writing skills: %s", strings.TrimSpace(out.Stderr))
	}
	return nil
}
