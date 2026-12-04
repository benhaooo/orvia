package sandbox

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Previews are page images of an Office file or PDF, made in a sandbox (LibreOffice, then pdftoppm) the first time
// someone opens the preview, and kept with the file.

const maxPreviewPages = 30

var previewable = map[string]bool{
	".pptx": true, ".ppt": true, ".docx": true, ".doc": true, ".xlsx": true, ".xls": true, ".pdf": true,
	".odp": true, ".odt": true, ".ods": true, ".rtf": true,
}

// CanPreview reports whether a file gets page images (pictures and text are shown as they are).
func CanPreview(name string) bool { return previewable[strings.ToLower(path.Ext(name))] }

var (
	previewMu       sync.Mutex
	previewInFlight = map[string]chan struct{}{}
)

// FilePreview makes the file's page images if needed and returns how many pages there are, with the file's
// conversation (for access checks by the caller).
func (s *Service) FilePreview(ctx context.Context, tenantID, fileID string) (pages int, conversationID string, err error) {
	row, err := s.q.FilePreviewState(ctx, query.FilePreviewStateParams{ID: fileID, TenantID: tenantID})
	if db.NoRows(err) {
		return 0, "", apperr.ErrNotFound
	}
	if err != nil {
		return 0, "", err
	}
	if row.PreviewPages != nil {
		return int(*row.PreviewPages), row.ConversationID, nil
	}
	if !CanPreview(row.Name) {
		return 0, row.ConversationID, nil
	}
	// One conversion per file at a time; others wait for it.
	previewMu.Lock()
	if ch, ok := previewInFlight[fileID]; ok {
		previewMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return 0, "", ctx.Err()
		}
		return s.FilePreview(ctx, tenantID, fileID)
	}
	ch := make(chan struct{})
	previewInFlight[fileID] = ch
	previewMu.Unlock()
	defer func() {
		previewMu.Lock()
		delete(previewInFlight, fileID)
		close(ch)
		previewMu.Unlock()
	}()
	n, err := s.makePreview(ctx, tenantID, row.ConversationID, fileID)
	if err != nil {
		return 0, row.ConversationID, err
	}
	return n, row.ConversationID, nil
}

// PreviewPage is one page image (PNG).
func (s *Service) PreviewPage(ctx context.Context, fileID string, page int) ([]byte, error) {
	img, err := s.q.FilePreviewPage(ctx, query.FilePreviewPageParams{FileID: fileID, Page: int32(page)})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return img, err
}

func (s *Service) makePreview(ctx context.Context, tenantID, conversationID, fileID string) (int, error) {
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	if !st.Ready() {
		return 0, apperr.Invalidf("沙箱没有启用，暂时不能预览，请下载后查看")
	}
	f, err := s.q.FileForPreview(ctx, fileID)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	// The conversation's own sandbox when it has a live one; otherwise a throwaway one.
	c := st.client()
	var sbx *Sandbox
	throwaway := false
	if row, err := s.q.ConversationSandbox(ctx, conversationID); err == nil && row.KilledAt == nil {
		sbx, err = s.withRoom(ctx, st, tenantID, conversationID, func() (*Sandbox, error) { return c.Connect(ctx, row.SandboxID, st.idle()) })
		if err != nil && !errors.Is(err, ErrGone) {
			return 0, friendly(err)
		}
	}
	if sbx == nil {
		sbx, err = s.withRoom(ctx, st, tenantID, "", func() (*Sandbox, error) {
			return c.Create(ctx, CreateOptions{Template: st.Template, Idle: 3 * time.Minute, Network: NetworkClosed,
				Metadata: map[string]string{"app": "orvia", "purpose": "preview"}})
		})
		if err != nil {
			return 0, friendly(err)
		}
		throwaway = true
		defer func() {
			kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			_ = c.Kill(kctx, sbx.ID)
		}()
	}

	dir := "/tmp/orvia-preview/" + fileID
	src := dir + "/" + safeName(f.Name)
	if err := sbx.WriteFile(ctx, src, f.Content); err != nil {
		return 0, friendly(err)
	}
	pdf := src
	cmd := ""
	if strings.ToLower(path.Ext(f.Name)) != ".pdf" {
		pdf = strings.TrimSuffix(src, path.Ext(src)) + ".pdf"
		cmd = fmt.Sprintf("soffice --headless --norestore --convert-to pdf --outdir %s %s >/dev/null 2>&1; ", shellQuote(dir), shellQuote(src))
	}
	cmd += fmt.Sprintf("test -s %[1]s && pdftoppm -png -r 72 -scale-to 1400 -l %[2]d %[1]s %[3]s/page && ls %[3]s", shellQuote(pdf), maxPreviewPages, shellQuote(dir))
	out, err := sbx.Run(ctx, cmd, dir, 150*time.Second, nil)
	if err != nil {
		return 0, friendly(err)
	}
	// Out of time or memory may pass on another try, so nothing is remembered; a file that cannot be converted is
	// remembered as having no pages.
	if out.TimedOut || out.ExitCode == 137 {
		return 0, errors.New("转换预览超时，稍后再试")
	}
	var pngs []string
	for _, line := range strings.Fields(out.Stdout) {
		if strings.HasPrefix(line, "page-") && strings.HasSuffix(line, ".png") {
			pngs = append(pngs, line)
		}
	}
	sort.Slice(pngs, func(i, j int) bool { return pageNum(pngs[i]) < pageNum(pngs[j]) })
	for i, name := range pngs {
		img, err := sbx.ReadFile(ctx, dir+"/"+name, maxImage)
		if err != nil {
			return 0, friendly(err)
		}
		if err := s.q.InsertFilePreview(ctx, query.InsertFilePreviewParams{FileID: fileID, Page: int32(i + 1), Image: img}); err != nil {
			return 0, err
		}
	}
	if !throwaway {
		_, _ = sbx.Run(ctx, "rm -rf "+shellQuote(dir), "/", 20*time.Second, nil)
	}
	n := int32(len(pngs))
	if err := s.q.SetPreviewPages(ctx, query.SetPreviewPagesParams{ID: fileID, PreviewPages: &n}); err != nil {
		return 0, err
	}
	return len(pngs), nil
}

func pageNum(name string) int {
	n := 0
	fmt.Sscanf(strings.TrimSuffix(strings.TrimPrefix(name, "page-"), ".png"), "%d", &n)
	return n
}
