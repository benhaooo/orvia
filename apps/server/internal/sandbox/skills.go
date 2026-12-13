package sandbox

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

type runSkill struct {
	Name, Description string
	archive           []byte
}

func (s *Service) runSkills(ctx context.Context, tenantID string, allowed []string) []runSkill {
	installed, err := s.q.EnabledSkillArchives(ctx, tenantID)
	if err != nil {
		slog.Warn("skills for run", "err", err)
		return nil
	}
	var out []runSkill
	for _, r := range installed {
		if allowed == nil || contains(allowed, r.Name) {
			out = append(out, runSkill{Name: r.Name, Description: r.Description, archive: r.Archive})
		}
	}
	return out
}

func skillsArchive(list []runSkill) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(name string, mode int64, data []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	for _, sk := range list {
		zr, err := gzip.NewReader(bytes.NewReader(sk.archive))
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(zr)
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			rel, ok := cleanPath(h.Name)
			if !ok || h.Typeflag != tar.TypeReg {
				continue
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			if err := add(sk.Name+"/"+rel, h.Mode&0o755|0o644, data); err != nil {
				return nil, err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// compatLinks 为兼容面向 claude.ai / Claude Code 编写的技能而创建的软链接，映射到本系统的实际路径。
const compatLinks = "mkdir -p /mnt/skills /mnt/user-data /root/.claude" +
	" && ln -sfn /skills /mnt/skills/public && ln -sfn /skills /mnt/skills/user && ln -sfn /skills /mnt/skills/examples" +
	" && ln -sfn /workspace/inputs /mnt/user-data/uploads && ln -sfn /workspace/outputs /mnt/user-data/outputs" +
	" && ln -sfn /skills /root/.claude/skills"

func writeSkills(ctx context.Context, sbx *Sandbox, list []runSkill) error {
	archive, err := skillsArchive(list)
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
