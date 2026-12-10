package files

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/xuri/excelize/v2"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type fakeJobs struct{ inserted []PreviewArgs }

func (f *fakeJobs) Insert(_ context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	f.inserted = append(f.inserted, args.(PreviewArgs))
	return &rivertype.JobInsertResult{Job: &rivertype.JobRow{}}, nil
}

type noSandbox struct{}

func (noSandbox) CanConvert(context.Context, string) (bool, error) { return false, nil }
func (noSandbox) ConvertToPDF(context.Context, string, string, []byte) ([]byte, error) {
	return nil, ErrNoConverter
}

// TestFilesAndPreview 需要通过 ORVIA_TEST_DATABASE_URL 提供一个空数据库，未设置时跳过。
func TestFilesAndPreview(t *testing.T) {
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	tenant := func() Scope {
		var sc Scope
		var agent string
		must(pool.QueryRow(ctx, `insert into tenants (slug, name) values ('files-' || gen_random_uuid(), 'f') returning id`).Scan(&sc.TenantID))
		must(pool.QueryRow(ctx, `insert into agents (tenant_id, name, system_prompt, persona) values ($1, 'a', '', '{}') returning id`, sc.TenantID).Scan(&agent))
		must(pool.QueryRow(ctx, `insert into conversations (tenant_id, agent_id, kind) values ($1, $2, 'web') returning id`, sc.TenantID, agent).Scan(&sc.ConversationID))
		return sc
	}
	a, b := tenant(), tenant()
	jobs := &fakeJobs{}
	s := New(pool, noSandbox{})
	s.Jobs = jobs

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
		if len(jobs.inserted) != 1 || jobs.inserted[0].Opened || jobs.inserted[0].FileID != sheetFile.ID {
			t.Fatalf("jobs = %+v, want one ingest job for the sheet", jobs.inserted)
		}
		again, isNew, err := s.SaveOutput(ctx, a, "outputs/表.xlsx", buf.Bytes(), true)
		must(err)
		if isNew || again.ID != sheetFile.ID || len(jobs.inserted) != 1 {
			t.Fatalf("same content saved again: %+v isNew=%v jobs=%d", again, isNew, len(jobs.inserted))
		}
	})

	t.Run("other tenant cannot see the file or its preview", func(t *testing.T) {
		if _, err := s.PreviewFile(ctx, b.TenantID, sheetFile.ID); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("PreviewFile from other tenant: err = %v, want not found", err)
		}
		must(s.generatePreview(ctx, PreviewArgs{TenantID: b.TenantID, FileID: sheetFile.ID}))
		f, err := s.PreviewFile(ctx, a.TenantID, sheetFile.ID)
		must(err)
		if f.HasPreview != nil {
			t.Fatal("job with another tenant's id generated a preview")
		}
	})

	t.Run("sheet: pending, generated, then ready", func(t *testing.T) {
		f, err := s.PreviewFile(ctx, a.TenantID, sheetFile.ID)
		must(err)
		st, err := s.PreviewState(ctx, a.TenantID, f)
		must(err)
		if st.Kind != PreviewSheet || st.Status != PreviewPending {
			t.Fatalf("state = %+v, want sheet/pending", st)
		}
		opened := jobs.inserted[len(jobs.inserted)-1]
		if !opened.Opened || opened.TenantID != a.TenantID {
			t.Fatalf("last job = %+v, want an opened job for tenant A", opened)
		}
		must(s.generatePreview(ctx, opened))
		f, err = s.PreviewFile(ctx, a.TenantID, sheetFile.ID)
		must(err)
		st, err = s.PreviewState(ctx, a.TenantID, f)
		must(err)
		if st.Status != PreviewReady {
			t.Fatalf("state after generate = %+v, want ready", st)
		}
		c, err := s.PreviewContent(ctx, a.TenantID, f)
		must(err)
		var d sheetData
		must(json.Unmarshal(c.Body, &d))
		if c.Type != "application/json" || d.Sheets[0].Cells[0][0].V != "你好" {
			t.Fatalf("content = %s %s", c.Type, c.Body)
		}
		if _, err := s.q.StoredPreview(ctx, query.StoredPreviewParams{FileID: sheetFile.ID, TenantID: b.TenantID}); !db.NoRows(err) {
			t.Fatalf("stored preview visible to other tenant: err = %v", err)
		}
	})

	t.Run("broken sheet becomes no preview", func(t *testing.T) {
		f, _, err := s.SaveOutput(ctx, a, "outputs/坏.xlsx", []byte("broken"), false)
		must(err)
		must(s.generatePreview(ctx, PreviewArgs{TenantID: a.TenantID, FileID: f.ID}))
		row, err := s.PreviewFile(ctx, a.TenantID, f.ID)
		must(err)
		st, err := s.PreviewState(ctx, a.TenantID, row)
		must(err)
		if st.Status != PreviewUnavailable {
			t.Fatalf("state = %+v, want none", st)
		}
	})

	t.Run("office without sandbox is unavailable and not queued", func(t *testing.T) {
		before := len(jobs.inserted)
		f, err := s.Upload(ctx, a, "周报.docx", []byte("doc"))
		must(err)
		if len(jobs.inserted) != before {
			t.Fatal("queued a conversion although the sandbox is disabled")
		}
		row, err := s.PreviewFile(ctx, a.TenantID, f.ID)
		must(err)
		if _, err := s.PreviewState(ctx, a.TenantID, row); !errors.Is(err, ErrNoConverter) {
			t.Fatalf("PreviewState err = %v, want ErrNoConverter", err)
		}
	})

	t.Run("html is served as plain text", func(t *testing.T) {
		f, err := s.Upload(ctx, a, "页面.html", []byte("<script>alert(1)</script>"))
		must(err)
		row, err := s.PreviewFile(ctx, a.TenantID, f.ID)
		must(err)
		st, err := s.PreviewState(ctx, a.TenantID, row)
		must(err)
		if st.Kind != PreviewText || st.Status != PreviewReady {
			t.Fatalf("state = %+v, want text/ready", st)
		}
		c, err := s.PreviewContent(ctx, a.TenantID, row)
		must(err)
		if c.Type != "text/plain; charset=utf-8" {
			t.Fatalf("content type = %q", c.Type)
		}
	})
}
