package sandbox

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

// runSkill is a skill a run's sandbox gets, with its folder as tar.gz.
type runSkill struct {
	Name, Description string
	archive           []byte
}

// runSkills are the skills an agent may use: the tenant's enabled skills, limited to the agent's choice when it
// made one (nil = all).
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

// skillsArchive packs the run's skills as one tar.gz, each under its name.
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
			if err == io.EOF {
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

// compatLinks are the paths skills written for Claude expect (claude.ai and Claude Code), pointing at ours.
const compatLinks = "mkdir -p /mnt/skills /mnt/user-data /root/.claude" +
	" && ln -sfn /skills /mnt/skills/public && ln -sfn /skills /mnt/skills/user && ln -sfn /skills /mnt/skills/examples" +
	" && ln -sfn /workspace/inputs /mnt/user-data/uploads && ln -sfn /workspace/outputs /mnt/user-data/outputs" +
	" && ln -sfn /skills /root/.claude/skills"

// writeSkills replaces /skills in the sandbox with the run's skills.
func writeSkills(ctx context.Context, sbx *Sandbox, list []runSkill) error {
	archive, err := skillsArchive(list)
	if err != nil {
		return err
	}
	if err := sbx.WriteFile(ctx, "/tmp/orvia-skills.tgz", archive); err != nil {
		return err
	}
	// The sandbox kernel refuses large memory reservations by default (no swap, little RAM), which crashes
	// Chromium (HTML-to-PDF in skills); let it overcommit like a normal machine. Kernel state, so set on every open.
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
