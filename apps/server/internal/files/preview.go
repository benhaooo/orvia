package files

import (
	"context"
	"errors"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 预览：每个文件按扩展名和大小得到一种预览方式（PreviewOf）。Office 和 xlsx 要先生成预览内容（producer），
// 存进 file_previews；PDF、图片、文本直接显示原文件。

// PreviewStatus 对应前端 features/preview/types.ts 的 PreviewStatus。
type PreviewStatus string

const (
	PreviewReady   PreviewStatus = "ready"
	PreviewPending PreviewStatus = "pending"
	// PreviewUnavailable 表示这个文件不能预览：格式不支持，或者生成失败。
	PreviewUnavailable PreviewStatus = "none"
)

type PreviewState struct {
	Kind   PreviewKind   `json:"kind"`
	Status PreviewStatus `json:"status"`
	// Retry 是上次生成失败的原因，只在 pending 且正在重试时有值。
	Retry string `json:"retry,omitempty"`
}

type PreviewContent struct {
	Type string
	Body []byte
}

// producer 为一种预览方式生成预览内容。结果存进 file_previews，打开时直接读。
type producer interface {
	// ready 返回 nil 表示现在能生成；否则返回给员工看的原因。
	ready(ctx context.Context, tenantID string) error
	produce(ctx context.Context, tenantID string, f source) (PreviewContent, error)
}

type source struct {
	Name    string
	Content []byte
}

var (
	// ErrCannotPreview 表示文件本身没法预览（损坏、转换失败、结果太大）。记为不能预览，不再重试。
	ErrCannotPreview = errors.New("文件无法预览")
	// ErrBusy 表示暂时没有空闲的沙箱名额。任务延后重试，不算失败次数。
	ErrBusy = errors.New("沙箱暂时都在使用中")
	// ErrNoConverter 表示没有能转换 Office 文件的沙箱。任务直接取消。
	ErrNoConverter = apperr.Invalidf("沙箱没有启用，暂时不能预览，请下载后查看")
)

func (s *Service) PreviewFile(ctx context.Context, tenantID, fileID string) (query.PreviewFileRow, error) {
	f, err := s.q.PreviewFile(ctx, query.PreviewFileParams{ID: fileID, TenantID: tenantID})
	if db.NoRows(err) {
		return f, apperr.ErrNotFound
	}
	return f, err
}

// PreviewState 返回文件的预览状态。预览内容还没生成时，投递一个最高优先级的任务，返回 pending。
func (s *Service) PreviewState(ctx context.Context, tenantID string, f query.PreviewFileRow) (PreviewState, error) {
	kind := PreviewOf(f.Name, f.Size)
	st := PreviewState{Kind: kind, Status: PreviewReady}
	p, generated := s.producers[kind]
	switch {
	case kind == PreviewNone:
		st.Status = PreviewUnavailable
	case !generated:
	case f.HasPreview != nil:
		if !*f.HasPreview {
			st.Status = PreviewUnavailable
		}
	default:
		if err := p.ready(ctx, tenantID); err != nil {
			return PreviewState{}, err
		}
		res, err := s.enqueuePreview(ctx, tenantID, f.ID, priorityOpened, true)
		if err != nil {
			return PreviewState{}, err
		}
		st.Status = PreviewPending
		if errs := res.Job.Errors; len(errs) > 0 {
			st.Retry = errs[len(errs)-1].Error
		}
	}
	return st, nil
}

// PreviewContent 返回可以显示的预览内容：生成的预览，或者原文件。
func (s *Service) PreviewContent(ctx context.Context, tenantID string, f query.PreviewFileRow) (PreviewContent, error) {
	kind := PreviewOf(f.Name, f.Size)
	if _, generated := s.producers[kind]; generated {
		row, err := s.q.StoredPreview(ctx, query.StoredPreviewParams{FileID: f.ID, TenantID: tenantID})
		if db.NoRows(err) {
			return PreviewContent{}, apperr.ErrNotFound
		}
		return PreviewContent{Type: row.ContentType, Body: row.Body}, err
	}
	typ := originalType(kind, f.MimeType)
	if typ == "" {
		return PreviewContent{}, apperr.ErrNotFound
	}
	row, err := s.q.OriginalContent(ctx, query.OriginalContentParams{ID: f.ID, TenantID: tenantID})
	if db.NoRows(err) {
		return PreviewContent{}, apperr.ErrNotFound
	}
	return PreviewContent{Type: typ, Body: row.Content}, err
}

// originalType 按预览方式决定原文件的 Content-Type。文本一律按纯文本返回，.html 之类的文件不会被浏览器当成网页执行。
func originalType(kind PreviewKind, mime string) string {
	switch kind {
	case PreviewPDF:
		return "application/pdf"
	case PreviewImage:
		// files.mime_type 由扩展名得出，PreviewImage 只包含位图格式。
		return mime
	case PreviewMarkdown, PreviewText:
		return "text/plain; charset=utf-8"
	case PreviewOffice, PreviewSheet, PreviewNone:
	}
	return ""
}
