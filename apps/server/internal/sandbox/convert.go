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

	"orvia/internal/files"
)

// 一次性沙箱在并发上限里占的名额最多保留这么久，进程中途退出时名额也会到期自动归还。
// 不能短于预览任务的时限（files.PreviewWorker 的 4 分钟），否则任务还在用沙箱，名额就被别人抢走了。
const ephemeralHold = 4 * time.Minute

const maxPDF = 50 << 20

// 电子表格没有固定分页：SinglePageSheets 让每个工作表按内容自适应成一整页，不会把同一行切到两页。
const sheetPDF = `pdf:calc_pdf_Export:{"SinglePageSheets":{"type":"boolean","value":"true"}}`

var spreadsheets = map[string]bool{".xlsx": true, ".xls": true, ".ods": true}

// CanConvert 实现 files.Converter。
func (s *Service) CanConvert(ctx context.Context) (bool, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return false, err
	}
	return st.Ready(), nil
}

// ConvertToPDF 实现 files.Converter：在一次性沙箱里用 LibreOffice 把 Office 文件转成 PDF。
// 防卡住的是转换命令自己的时限；开沙箱、传文件这些网络步骤由调用方的时限（预览任务 4 分钟）兜底。
func (s *Service) ConvertToPDF(ctx context.Context, name string, data []byte) ([]byte, error) {
	ext := strings.ToLower(path.Ext(name))
	target := "pdf"
	if spreadsheets[ext] {
		target = sheetPDF
	}
	// 沙箱里用固定的文件名，不用处理原文件名里的特殊字符。
	const dir = "/tmp/orvia-convert"
	src, out := dir+"/source"+ext, dir+"/source.pdf"
	cmd := fmt.Sprintf("soffice --headless --norestore --convert-to %s --outdir %s %s >/dev/null 2>&1; test -s %s && stat -c %%s %s",
		shellQuote(target), dir, shellQuote(src), shellQuote(out), shellQuote(out))

	var pdf []byte
	err := s.ephemeral(ctx, "convert", func(sbx *Sandbox) error {
		if err := sbx.WriteFile(ctx, src, data); err != nil {
			return friendly(err)
		}
		res, err := sbx.Run(ctx, cmd, dir, 150*time.Second, nil)
		if err != nil {
			return friendly(err)
		}
		// 超时或内存不够被杀掉（137）时重试可能成功，不算文件转不了。
		if res.TimedOut || res.ExitCode == 137 {
			return errors.New("转换超时")
		}
		size, _ := strconv.ParseInt(strings.TrimSpace(res.Stdout), 10, 64)
		if res.ExitCode != 0 || size <= 0 || size > maxPDF {
			return files.ErrCannotPreview
		}
		pdf, err = sbx.ReadFile(ctx, out, maxPDF)
		if err != nil {
			return friendly(err)
		}
		return nil
	})
	return pdf, err
}

// ephemeral 开一台断网的一次性沙箱执行 fn，结束后删除沙箱、归还名额。fn 返回的错误原样返回。
// 不复用会话沙箱：那样会和模型的命令抢资源，还要等会话锁。
func (s *Service) ephemeral(ctx context.Context, purpose string, fn func(*Sandbox) error) error {
	st, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if !st.Ready() {
		return files.ErrNoConverter
	}
	c := st.client()
	seat := &seat{ephemeral: ephemeralHold}
	// 不在这里等名额：等待会吃掉调用方的时限，超时报出来的又不是「名额满」，预览任务就会当成失败。
	// 名额满时立即返回 ErrBusy，由预览任务延后重试，等待期间也不占 worker。
	sbx, err := s.withRoom(ctx, seat, 0, func() (*Sandbox, error) {
		return c.Create(ctx, CreateOptions{
			Template: st.Template, Idle: 3 * time.Minute, Network: NetworkClosed,
			Metadata: map[string]string{"app": "orvia", "purpose": purpose},
		})
	})
	if errors.Is(err, ErrNoCapacity) {
		return fmt.Errorf("%w：%w", files.ErrBusy, err)
	}
	if err != nil {
		return friendly(err)
	}
	defer func() {
		kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := c.Kill(kctx, sbx.ID); err != nil && !errors.Is(err, ErrGone) {
			slog.Warn("kill ephemeral sandbox", "sandbox", sbx.ID, "purpose", purpose, "err", err)
		}
		_ = s.release(kctx, seat)
	}()
	return fn(sbx)
}
