package timeline

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
	"orvia/internal/sandbox"
)

// Push 是推送给网页的一次变化，只有 Put、Text、Run、Outputs、Title 五种。
type Push interface{ pushType() string }

// Put 放入一项。已有同键的项时替换它，否则放到末尾。
type Put struct {
	Item Item `json:"item"`
	// 已有同键的项时，把它移到末尾，例如等待的消息开始处理。
	Move bool `json:"move,omitempty"`
}

// Text 给 Key 这一项的文字追加一段；没有这一项时新建。
type Text struct {
	Key   string `json:"key"`
	RunID string `json:"runId"`
	Delta string `json:"delta"`
}

// Run 是一个 run 的状态。有 Start 没有 End 表示正在执行。
type Run struct {
	ID     string      `json:"id"`
	UserID *string     `json:"userId"`
	Start  *httpx.Time `json:"start,omitempty"`
	End    *httpx.Time `json:"end,omitempty"`
}

func NewRun(r query.Run) Run {
	return Run{r.ID, r.UserID, httpx.TimePtr(r.StartedAt), httpx.TimePtr(r.FinishedAt)}
}

// Outputs 是正在制作的成品。同一会话同时只有一个 run，所以不用指明属于谁；run 结束时网页清空它。
type Outputs struct {
	Files []sandbox.LiveOutput `json:"files"`
}

type Title struct {
	Title string `json:"title"`
}

func (Put) pushType() string     { return "put" }
func (Text) pushType() string    { return "text" }
func (Run) pushType() string     { return "run" }
func (Outputs) pushType() string { return "outputs" }
func (Title) pushType() string   { return "title" }

// Emit 把推送写进实时缓冲并通知这个会话的网页。传入改动业务数据的那个事务，两者才会同时生效。
// runID 是推送所属的 run，生成快照时按它读取；不属于任何 run 时为 nil。
func Emit(ctx context.Context, tx pgx.Tx, conversationID string, runID *string, pushes ...Push) error {
	q := query.New(tx)
	if err := q.LockLiveStream(ctx, conversationID); err != nil {
		return err
	}
	for _, p := range pushes {
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if err := q.InsertPush(ctx, query.InsertPushParams{ConversationID: conversationID, RunID: runID, Type: p.pushType(), Data: raw}); err != nil {
			return err
		}
	}
	return q.Notify(ctx, query.NotifyParams{Channel: notify.Conv, Payload: conversationID})
}

// EmitUser 推送一条员工消息的新状态，参数同 NewUser。交给 run 处理时把它移到末尾，因为回复接在它后面。
func EmitUser(ctx context.Context, tx pgx.Tx, m query.Run, status UserStatus, runID *string) error {
	item, err := NewUser(m, status, runID)
	if err != nil {
		return err
	}
	return Emit(ctx, tx, m.ConversationID, runID, Put{Item: item, Move: runID != nil})
}

// Parse 还原实时缓冲里的一次推送。
func Parse(typ string, data []byte) (Push, error) {
	switch typ {
	case Put{}.pushType():
		return parse[Put](data)
	case Text{}.pushType():
		return parse[Text](data)
	case Run{}.pushType():
		return parse[Run](data)
	case Outputs{}.pushType():
		return parse[Outputs](data)
	case Title{}.pushType():
		return parse[Title](data)
	}
	return nil, fmt.Errorf("unknown push type %q", typ)
}

func parse[T Push](data []byte) (Push, error) {
	var p T
	err := json.Unmarshal(data, &p)
	return p, err
}

func (p *Put) UnmarshalJSON(data []byte) error {
	var raw struct {
		Item json.RawMessage `json:"item"`
		Move bool            `json:"move"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var head Base
	if err := json.Unmarshal(raw.Item, &head); err != nil {
		return err
	}
	switch head.Kind {
	case KindUser:
		p.Item = &User{}
	case KindAssistant:
		p.Item = &Assistant{}
	case KindTool:
		p.Item = &Tool{}
	case KindConfirm:
		p.Item = &Confirm{}
	case KindFiles:
		p.Item = &Files{}
	case KindNotice:
		p.Item = &Notice{}
	default:
		return fmt.Errorf("unknown item kind %q", head.Kind)
	}
	p.Move = raw.Move
	return json.Unmarshal(raw.Item, p.Item)
}
