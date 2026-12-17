package files

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/xuri/excelize/v2"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/queue"
)

func queuedPreviews(t *testing.T, pool *db.Pool, fileID string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `select count(*) from river_job where kind = 'file_preview' and args->>'fileId' = $1
		and state in ('available', 'scheduled', 'retryable')`, fileID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func countPreviews(t *testing.T, pool *db.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `select count(*) from river_job where kind = 'file_preview'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type noSandbox struct{}

func (noSandbox) CanConvert(context.Context) (bool, error) { return false, nil }
func (noSandbox) ConvertToPDF(context.Context, string, []byte) ([]byte, error) {
	return nil, ErrNoConverter
}

func TestFilesAndPreview(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conversation := func() Scope {
		var sc Scope
		var agent string
		must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`).Scan(&agent))
		must(pool.QueryRow(ctx, `insert into conversations (agent_id, kind) values ($1, 'web') returning id`, agent).Scan(&sc.ConversationID))
		return sc
	}
	a := conversation()
	jobs, err := queue.New(pool, queue.Options{})
	must(err)
	s := New(pool, noSandbox{})
	s.Jobs = jobs.Client

	x := excelize.NewFile()
	must(x.SetCellValue("Sheet1", "A1", "你好"))
	buf, err := x.WriteToBuffer()
	must(err)
	sheetFile, isNew, err := s.SaveOutput(ctx, a, "outputs/表.xlsx", buf.Bytes(), true)
	must(err)

	t.Run("saving a sheet queues its preview; saving the same content again keeps the version", func(t *testing.T) {
		if !isNew || sheetFile.Version != 1 || sheetFile.Preview != PreviewSheet {
			t.Fatalf("first save = %+v isNew=%v", sheetFile, isNew)
		}
		if n := queuedPreviews(t, pool, sheetFile.ID); n != 1 {
			t.Fatalf("queued = %d, want one job for the sheet", n)
		}
		again, isNew, err := s.SaveOutput(ctx, a, "outputs/表.xlsx", buf.Bytes(), true)
		must(err)
		if n := queuedPreviews(t, pool, sheetFile.ID); isNew || again.ID != sheetFile.ID || n != 1 {
			t.Fatalf("same content saved again: %+v isNew=%v queued=%d", again, isNew, n)
		}
	})

	t.Run("sheet: pending, generated, then ready", func(t *testing.T) {
		f, err := s.PreviewFile(ctx, sheetFile.ID)
		must(err)
		st, err := s.PreviewState(ctx, f)
		must(err)
		if st.Kind != PreviewSheet || st.Status != PreviewPending {
			t.Fatalf("state = %+v, want sheet/pending", st)
		}
		// 已有任务排队时，反复打开（前端轮询）不新增任务。
		_, err = s.PreviewState(ctx, f)
		must(err)
		if n := queuedPreviews(t, pool, sheetFile.ID); n != 1 {
			t.Fatalf("queued after opening = %d, want the one job from saving", n)
		}
		must(s.generatePreview(ctx, PreviewArgs{FileID: sheetFile.ID}))
		f, err = s.PreviewFile(ctx, sheetFile.ID)
		must(err)
		st, err = s.PreviewState(ctx, f)
		must(err)
		if st.Status != PreviewReady {
			t.Fatalf("state after generate = %+v, want ready", st)
		}
		c, err := s.PreviewContent(ctx, f)
		must(err)
		var d sheetData
		must(json.Unmarshal(c.Body, &d))
		if c.Type != "application/json" || d.Sheets[0].Cells[0][0].V != "你好" {
			t.Fatalf("content = %s %s", c.Type, c.Body)
		}
	})

	t.Run("opening a file whose preview job was given up queues it again", func(t *testing.T) {
		f, _, err := s.SaveOutput(ctx, a, "outputs/再试.xlsx", buf.Bytes(), false)
		must(err)
		_, err = pool.Exec(ctx, `update river_job set state = 'discarded', finalized_at = now()
			where kind = 'file_preview' and args->>'fileId' = $1`, f.ID)
		must(err)
		row, err := s.PreviewFile(ctx, f.ID)
		must(err)
		st, err := s.PreviewState(ctx, row)
		must(err)
		if n := queuedPreviews(t, pool, f.ID); st.Status != PreviewPending || n != 1 {
			t.Fatalf("state = %+v queued = %d, want pending with a new job", st, n)
		}
	})

	t.Run("broken sheet becomes no preview", func(t *testing.T) {
		f, _, err := s.SaveOutput(ctx, a, "outputs/坏.xlsx", []byte("broken"), false)
		must(err)
		must(s.generatePreview(ctx, PreviewArgs{FileID: f.ID}))
		row, err := s.PreviewFile(ctx, f.ID)
		must(err)
		st, err := s.PreviewState(ctx, row)
		must(err)
		if st.Status != PreviewUnavailable {
			t.Fatalf("state = %+v, want none", st)
		}
	})

	t.Run("office without sandbox is unavailable and not queued", func(t *testing.T) {
		before := countPreviews(t, pool)
		f, err := s.Upload(ctx, a, "周报.docx", []byte("doc"))
		must(err)
		if countPreviews(t, pool) != before {
			t.Fatal("queued a conversion although the sandbox is disabled")
		}
		row, err := s.PreviewFile(ctx, f.ID)
		must(err)
		if _, err := s.PreviewState(ctx, row); !errors.Is(err, ErrNoConverter) {
			t.Fatalf("PreviewState err = %v, want ErrNoConverter", err)
		}
	})

	t.Run("html is served as plain text", func(t *testing.T) {
		f, err := s.Upload(ctx, a, "页面.html", []byte("<script>alert(1)</script>"))
		must(err)
		row, err := s.PreviewFile(ctx, f.ID)
		must(err)
		st, err := s.PreviewState(ctx, row)
		must(err)
		if st.Kind != PreviewText || st.Status != PreviewReady {
			t.Fatalf("state = %+v, want text/ready", st)
		}
		c, err := s.PreviewContent(ctx, row)
		must(err)
		if c.Type != "text/plain; charset=utf-8" {
			t.Fatalf("content type = %q", c.Type)
		}
	})
}
