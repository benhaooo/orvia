package feishu

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Department is a node of the company's org chart (open_department_id).
type Department struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parentId"`
}

const orgCacheTTL = 10 * time.Minute

type orgCache struct {
	mu    sync.Mutex
	depts map[string]cached[[]Department]
	users map[string]cached[[]string]
}

var org = &orgCache{depts: map[string]cached[[]Department]{}, users: map[string]cached[[]string]{}}

// Departments is the whole org chart the app may see (needs a contacts scope covering departments).
func (s *Service) Departments(ctx context.Context, appID string) ([]Department, error) {
	org.mu.Lock()
	hit, ok := org.depts[appID]
	org.mu.Unlock()
	if ok && time.Now().Before(hit.until) {
		return hit.value, nil
	}
	c, err := s.Client(appID)
	if err != nil {
		return nil, err
	}
	type item struct {
		Name             string `json:"name"`
		OpenDepartmentID string `json:"open_department_id"`
		ParentID         string `json:"parent_department_id"`
	}
	items, err := ListAll[item](ctx, c, Call{Method: http.MethodGet, Path: "/open-apis/contact/v3/departments/0/children",
		Query: url.Values{"department_id_type": {"open_department_id"}, "fetch_child": {"true"}, "page_size": {"50"}}}, 5000)
	if err != nil {
		return nil, err
	}
	out := make([]Department, 0, len(items))
	for _, it := range items {
		if it.OpenDepartmentID != "" {
			out = append(out, Department{ID: it.OpenDepartmentID, Name: it.Name, ParentID: it.ParentID})
		}
	}
	org.mu.Lock()
	org.depts[appID] = cached[[]Department]{out, time.Now().Add(orgCacheTTL)}
	org.mu.Unlock()
	return out, nil
}

// UserDepartments are the departments a person belongs to directly (needs the user-department contacts scope).
func (s *Service) UserDepartments(ctx context.Context, appID, openID string) ([]string, error) {
	key := appID + ":" + openID
	org.mu.Lock()
	hit, ok := org.users[key]
	org.mu.Unlock()
	if ok && time.Now().Before(hit.until) {
		return hit.value, nil
	}
	c, err := s.Client(appID)
	if err != nil {
		return nil, err
	}
	var res struct {
		Data struct {
			User struct {
				DepartmentIDs []string `json:"department_ids"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/contact/v3/users/" + url.PathEscape(openID),
		Query: url.Values{"user_id_type": {"open_id"}, "department_id_type": {"open_department_id"}}}, &res); err != nil {
		return nil, err
	}
	ids := res.Data.User.DepartmentIDs
	org.mu.Lock()
	org.users[key] = cached[[]string]{ids, time.Now().Add(orgCacheTTL)}
	org.mu.Unlock()
	return ids, nil
}

// ConnectorAuthCard is sent privately: it asks the employee to authorize a connector with their own account.
func ConnectorAuthCard(name, link string) string {
	return encode(card([]any{
		md("智能体要用你自己的账号访问「**" + name + "**」。授权后，它只能看到和操作**你本来就有权限**的内容；可以随时在网页「我的授权」里撤销。"),
		obj{"tag": "action", "actions": []any{obj{"tag": "button", "text": obj{"tag": "plain_text", "content": "去授权"}, "type": "primary", "url": link}}},
		note("链接 30 分钟内有效，只能由你本人使用"),
	}, "授权「"+name+"」", "blue"))
}
