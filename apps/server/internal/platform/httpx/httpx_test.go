package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"orvia/internal/platform/apperr"
)

func TestWriteErrorStatus(t *testing.T) {
	cases := []struct {
		err    error
		status int
		msg    string
	}{
		{Unauthorized(), 401, "Unauthorized"},
		{BadRequest("消息不能为空"), 400, "消息不能为空"},
		{apperr.Invalidf("名称必填"), 400, "名称必填"},
		{apperr.ErrNotFound, 404, "Not Found"},
		{errors.New("db down"), 500, "Internal server error"},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest(http.MethodGet, "/api/x", http.NoBody), c.err)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.msg) {
			t.Errorf("%v: got %d %s", c.err, w.Code, w.Body.String())
		}
	}
}
