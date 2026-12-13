// Package files 是文件库：员工发来的附件和智能体做的成品。同一个会话里的同一个路径每次内容变化存一个新版本。
// 提供列表、下载、存到飞书和预览。沙箱（sandbox）开机时从这里取文件放进去，运行结束后把成品存回来。
package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const MaxSize = 50 << 20

// 文件来源，对应 files.source。
const (
	SourceInput  = "input"
	SourceOutput = "output"
)

type Service struct {
	q         *query.Queries
	producers map[PreviewKind]producer
	Jobs      Jobs
}

type Jobs interface {
	Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// New 创建文件库。conv 用来把 Office 文件转成 PDF 预览，可以为 nil（这时 Office 文件不能预览）。
func New(pool *db.Pool, conv Converter) *Service {
	return &Service{q: query.New(pool), producers: map[PreviewKind]producer{
		PreviewOffice: office{conv: conv},
		PreviewSheet:  sheet{},
	}}
}

// File 是一个文件版本。Data 只在交付时带着（发到飞书），不出现在网页事件里。
type File struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	MimeType string      `json:"mimeType"`
	Size     int64       `json:"size"`
	Version  int         `json:"version"`
	Preview  PreviewKind `json:"preview"`
	// Path 是相对于沙箱 /workspace 的路径，例如 outputs/周报.pptx。
	Path string `json:"-"`
	Data []byte `json:"-"`
}

// Scope 指明文件属于哪个会话。RunID、UserID 可以为空。
type Scope struct {
	TenantID       string
	ConversationID string
	RunID          string
	UserID         string
}

// Upload 保存员工在网页上传的附件。
func (s *Service) Upload(ctx context.Context, sc Scope, name string, data []byte) (File, error) {
	if len(data) == 0 {
		return File{}, apperr.Invalidf("文件是空的")
	}
	if len(data) > MaxSize {
		return File{}, apperr.Invalidf("文件不能超过 %d MB", MaxSize>>20)
	}
	return s.SaveInput(ctx, sc, name, data)
}

// SaveInput 把附件存到 inputs/ 下。
func (s *Service) SaveInput(ctx context.Context, sc Scope, name string, data []byte) (File, error) {
	name = safeName(name)
	return s.insert(ctx, sc, SourceInput, "inputs/"+name, data, false)
}

// SaveOutput 保存沙箱里 outputs/ 下的一个成品。内容和最新版本相同时不存新版本，只在需要时标记为已交付；isNew 表示存了新版本。
func (s *Service) SaveOutput(ctx context.Context, sc Scope, rel string, data []byte, delivered bool) (f File, isNew bool, err error) {
	latest, err := s.q.LatestFile(ctx, query.LatestFileParams{ConversationID: sc.ConversationID, Path: rel})
	if err == nil && latest.Sha256 == digest(data) {
		if delivered && !latest.Delivered {
			_ = s.q.MarkFileDelivered(ctx, latest.ID)
		}
		f = newFile(rel, data)
		f.ID, f.Version = latest.ID, int(latest.Version)
		return f, false, nil
	}
	f, err = s.insert(ctx, sc, SourceOutput, rel, data, delivered)
	return f, err == nil, err
}

// insert 新增一个文件版本，并为需要生成预览内容的文件投递预览任务。版本号在最新值上加 1；同一路径并发写入撞上唯一键时重试。
func (s *Service) insert(ctx context.Context, sc Scope, source, rel string, data []byte, delivered bool) (File, error) {
	f := newFile(rel, data)
	p := query.InsertFileParams{
		TenantID: sc.TenantID, ConversationID: sc.ConversationID, RunID: db.NilIfEmpty(sc.RunID),
		UserID: db.NilIfEmpty(sc.UserID), Source: source, Path: rel, Name: f.Name, MimeType: f.MimeType, Size: f.Size,
		Sha256: digest(data), Delivered: delivered, Content: data,
	}
	for try := 0; ; try++ {
		row, err := s.q.InsertFile(ctx, p)
		if err == nil {
			f.ID, f.Version = row.ID, int(row.Version)
			s.queuePreview(ctx, sc.TenantID, f, source)
			return f, nil
		}
		if !db.UniqueViolation(err) || try == 4 {
			return File{}, err
		}
	}
}

func newFile(rel string, data []byte) File {
	name := path.Base(rel)
	return File{Name: name, MimeType: mimeOf(name), Size: int64(len(data)), Preview: PreviewOf(name, int64(len(data))), Path: rel, Data: data}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Service) Latest(ctx context.Context, conversationID, rel string) (query.LatestFileRow, error) {
	return s.q.LatestFile(ctx, query.LatestFileParams{ConversationID: conversationID, Path: rel})
}

func (s *Service) LatestContent(ctx context.Context, conversationID, rel string) ([]byte, error) {
	return s.q.LatestFileContent(ctx, query.LatestFileContentParams{ConversationID: conversationID, Path: rel})
}

// LatestAll 返回会话里每个路径的最新版本（带内容），用来在新沙箱里恢复文件。
func (s *Service) LatestAll(ctx context.Context, conversationID string) ([]query.LatestFilesRow, error) {
	return s.q.LatestFiles(ctx, conversationID)
}

// Inputs 返回会话里指定 ID 的附件，不是附件的 ID 被忽略。
func (s *Service) Inputs(ctx context.Context, conversationID string, ids []string) ([]query.InputFilesRow, error) {
	return s.q.InputFiles(ctx, query.InputFilesParams{ConversationID: conversationID, Ids: ids})
}

// Touch 记一次使用，推迟过期删除。
func (s *Service) Touch(ctx context.Context, id string) error { return s.q.TouchFile(ctx, id) }

func (s *Service) MarkDelivered(ctx context.Context, id string) error {
	return s.q.MarkFileDelivered(ctx, id)
}

// DeleteExpired 删除最后一次使用后超过 days 天的文件，预览随之删除。
func (s *Service) DeleteExpired(ctx context.Context, tenantID string, days int) (int64, error) {
	return s.q.DeleteExpiredFiles(ctx, query.DeleteExpiredFilesParams{TenantID: tenantID, Days: int32(days)})
}

func (s *Service) Stats(ctx context.Context, tenantID string) (count int, bytes int64, err error) {
	st, err := s.q.TenantFileStats(ctx, tenantID)
	return int(st.Files), st.Bytes, err
}
