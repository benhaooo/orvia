package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// A file is previewed as a PDF in the browser: a PDF as it is, an Office file converted in a sandbox (LibreOffice)
// by a job queued when the file is kept, and the PDF kept with the file.

var converted = map[string]bool{
	".pptx": true, ".ppt": true, ".docx": true, ".doc": true, ".xlsx": true, ".xls": true,
	".odp": true, ".odt": true, ".ods": true, ".rtf": true,
}

// Spreadsheets have no pages: each sheet becomes one page as large as its content, instead of being cut into
// printed pages that split a row across them.
var sheets = map[string]bool{".xlsx": true, ".xls": true, ".ods": true}

const sheetPDF = `pdf:calc_pdf_Export:{"SinglePageSheets":{"type":"boolean","value":"true"}}`

func ext(name string) string { return strings.ToLower(path.Ext(name)) }

func isPDF(name string) bool { return ext(name) == ".pdf" }

// needsConversion reports whether a file is turned into a PDF to be previewed.
func needsConversion(name string) bool { return converted[ext(name)] }

// PreviewState is whether a file's PDF can be shown, or is still being made.
type PreviewState struct {
	Ready   bool `json:"ready"`
	Pending bool `json:"pending,omitempty"`
	// Retry is why the last try failed, while the conversion is tried again.
	Retry string `json:"retry,omitempty"`
}

// FilePreview reports whether the file's PDF is there. When it is still to be made, it asks for it ahead of every
// file nobody is looking at, and the caller asks again.
func (s *Service) FilePreview(ctx context.Context, tenantID, fileID string) (PreviewState, error) {
	row, err := s.q.FilePreviewState(ctx, query.FilePreviewStateParams{ID: fileID, TenantID: tenantID})
	if db.NoRows(err) {
		return PreviewState{}, apperr.ErrNotFound
	}
	if err != nil {
		return PreviewState{}, err
	}
	if isPDF(row.Name) {
		return PreviewState{Ready: true}, nil
	}
	if row.HasPreview != nil {
		return PreviewState{Ready: *row.HasPreview}, nil
	}
	if !needsConversion(row.Name) {
		return PreviewState{}, nil
	}
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return PreviewState{}, err
	}
	if !st.Ready() || s.Jobs == nil {
		return PreviewState{}, errNoPreview
	}
	res, err := s.Jobs.Insert(ctx, PreviewArgs{FileID: fileID, Opened: true}, &river.InsertOpts{Priority: previewOpened})
	if err != nil {
		return PreviewState{}, err
	}
	out := PreviewState{Pending: true}
	if errs := res.Job.Errors; len(errs) > 0 {
		out.Retry = errs[len(errs)-1].Error
	}
	return out, nil
}

// PreviewPDF is the PDF to show for a file: the file itself, or the one made from it.
func (s *Service) PreviewPDF(ctx context.Context, fileID string) ([]byte, error) {
	f, err := s.q.FileForPreview(ctx, fileID)
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if isPDF(f.Name) {
		return f.Content, nil
	}
	pdf, err := s.q.FilePreviewPDF(ctx, fileID)
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	return pdf, err
}

var errNoPreview = apperr.Invalidf("沙箱没有启用，暂时不能预览，请下载后查看")

// makePreview converts the file in a sandbox of its own and keeps the page images. A file that is gone or already
// has them is left alone.
func (s *Service) makePreview(ctx context.Context, fileID string) error {
	info, err := s.q.FileToPreview(ctx, fileID)
	if db.NoRows(err) || err == nil && info.HasPreview != nil {
		return nil
	}
	if err != nil {
		return err
	}
	st, err := s.Settings(ctx, info.TenantID)
	if err != nil {
		return err
	}
	if !st.Ready() {
		return errNoPreview
	}
	f, err := s.q.FileForPreview(ctx, fileID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	// Always a throwaway sandbox of its own: converting in the conversation's sandbox would run LibreOffice next to
	// the model's, and wait for or hold the conversation. Its place under the running limit is held until the end.
	c := st.client()
	seat := &seat{tenantID: info.TenantID, ephemeral: 4 * time.Minute}
	sbx, err := s.withRoom(ctx, st, seat, func() (*Sandbox, error) {
		return c.Create(ctx, CreateOptions{Template: st.Template, Idle: 3 * time.Minute, Network: NetworkClosed,
			Metadata: map[string]string{"app": "orvia", "purpose": "preview"}})
	})
	if errors.Is(err, ErrNoCapacity) {
		return err
	}
	if err != nil {
		return friendly(err)
	}
	defer func() {
		kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := c.Kill(kctx, sbx.ID); err != nil && !errors.Is(err, ErrGone) {
			slog.Warn("kill preview sandbox", "sandbox", sbx.ID, "err", err)
		}
		_ = s.release(kctx, seat)
	}()

	dir := "/tmp/orvia-preview/" + fileID
	src := dir + "/" + safeName(f.Name)
	if err := sbx.WriteFile(ctx, src, f.Content); err != nil {
		return friendly(err)
	}
	target := "pdf"
	if sheets[ext(f.Name)] {
		target = sheetPDF
	}
	pdf := strings.TrimSuffix(src, path.Ext(src)) + ".pdf"
	cmd := fmt.Sprintf("soffice --headless --norestore --convert-to %s --outdir %s %s >/dev/null 2>&1; test -s %s && stat -c %%s %[4]s",
		shellQuote(target), shellQuote(dir), shellQuote(src), shellQuote(pdf))
	out, err := sbx.Run(ctx, cmd, dir, 150*time.Second, nil)
	if err != nil {
		return friendly(err)
	}
	// Out of time or memory may pass on another try, so nothing is remembered; a file that cannot be converted, or
	// whose PDF is too large to keep, is remembered as having no preview.
	if out.TimedOut || out.ExitCode == 137 {
		return errors.New("转换预览超时")
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(out.Stdout), 10, 64)
	if out.ExitCode != 0 || size <= 0 || size > maxFile {
		return s.q.SetNoPreview(ctx, fileID)
	}
	data, err := sbx.ReadFile(ctx, pdf, maxFile)
	if err != nil {
		return friendly(err)
	}
	return s.q.SaveFilePreview(ctx, query.SaveFilePreviewParams{FileID: fileID, Pdf: data})
}
