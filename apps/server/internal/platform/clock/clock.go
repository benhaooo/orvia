// Package clock 提供模型看到的「现在」：消息时间戳和 current_time 工具都从这里取。
// 设置 FIXED_DATE 后日期固定为该日（北京时间），时分秒仍取真实时间，用于让评测题的答案不随真实日期漂移；
// 定时任务、令牌过期等系统逻辑仍用真实时间。
package clock

import "time"

var shanghai = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

// fixed 为零值表示不固定；只在启动时由 Fix 设置一次，之后只读。
var fixed time.Time

func Fix(date time.Time) { fixed = date }

func Fixed() bool { return !fixed.IsZero() }

func Now() time.Time { return at(time.Now()) }

func at(now time.Time) time.Time {
	if fixed.IsZero() {
		return now
	}
	s := now.In(shanghai)
	return time.Date(fixed.Year(), fixed.Month(), fixed.Day(), s.Hour(), s.Minute(), s.Second(), s.Nanosecond(), shanghai)
}

// ParseDate 解析 FIXED_DATE 的取值（YYYY-MM-DD）。
func ParseDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", s, shanghai)
}
