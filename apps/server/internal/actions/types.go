package actions

type Status string

const (
	StatusPending   Status = "pending"
	StatusConfirmed Status = "confirmed"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
)

type ConfirmState struct {
	ActionID string `json:"actionId"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Status   Status `json:"status"`
	Detail   string `json:"detail,omitempty"`
}

type DecisionResult struct {
	ToastType    string
	ToastContent string
	State        *ConfirmState
}
