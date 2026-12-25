package confirmations

import "encoding/json"

// Status 是一张卡片（confirmations.status），或其中一项的状态。一项只在执行之后才有状态，是 StatusDone 或 StatusFailed。
type Status string

const (
	StatusPending Status = "pending"
	// StatusConfirmed 表示已经同意，正在执行。
	StatusConfirmed Status = "confirmed"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
	// StatusDone 表示全部执行成功。
	StatusDone Status = "done"
	// StatusFailed 表示执行完了，至少有一项失败。
	StatusFailed Status = "failed"
)

// Item 是卡片上的一项操作，对应一次工具调用，也是 confirmations.items 里的一项。
type Item struct {
	CallID string `json:"callId"`
	Title  string `json:"title"`
	// Markdown。
	Body   string `json:"body"`
	Status Status `json:"status,omitempty"`
	// 执行结果，写给员工看。
	Detail string `json:"detail,omitempty"`
}

// Card 是一张确认卡片。里面的操作一起同意或拒绝。
type Card struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	Items  []Item `json:"items"`
}

// CardOf 用 confirmations 的一行还原卡片。
func CardOf(id, status string, items []byte) (Card, error) {
	c := Card{ID: id, Status: Status(status)}
	return c, json.Unmarshal(items, &c.Items)
}

// Failed 返回有几项执行失败。
func (c *Card) Failed() int {
	n := 0
	for _, it := range c.Items {
		if it.Status == StatusFailed {
			n++
		}
	}
	return n
}
