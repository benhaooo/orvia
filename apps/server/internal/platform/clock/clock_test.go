package clock

import (
	"testing"
	"time"
)

func TestAtKeepsRealTimeWhenNotFixed(t *testing.T) {
	fixed = time.Time{}
	now := time.Date(2027, 3, 1, 2, 3, 4, 0, time.UTC)
	if got := at(now); !got.Equal(now) {
		t.Fatalf("got %v, want %v", got, now)
	}
}

func TestAtPinsShanghaiDateAndKeepsTimeOfDay(t *testing.T) {
	d, err := ParseDate("2026-12-19")
	if err != nil {
		t.Fatal(err)
	}
	Fix(d)
	t.Cleanup(func() { fixed = time.Time{} })

	// 2027-03-01 23:30 UTC 是北京时间 3 月 2 日 07:30。
	got := at(time.Date(2027, 3, 1, 23, 30, 0, 0, time.UTC)).In(shanghai)
	want := time.Date(2026, 12, 19, 7, 30, 0, 0, shanghai)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseDateRejectsOtherFormats(t *testing.T) {
	for _, s := range []string{"2026/12/19", "2026-12-19T00:00:00Z", "12-19"} {
		if _, err := ParseDate(s); err == nil {
			t.Errorf("ParseDate(%q) succeeded", s)
		}
	}
}
