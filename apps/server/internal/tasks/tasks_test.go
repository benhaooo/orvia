package tasks

import (
	"strings"
	"testing"
	"time"
)

func TestDescribeCron(t *testing.T) {
	cases := map[string]string{
		"0 9 * * 1-5":  "工作日 09:00",
		"30 8 * * *":   "每天 08:30",
		"0 18 * * 5":   "每周五 18:00",
		"0 9 * * 1,3":  "每周一、三 09:00",
		"0 9,18 * * *": "每天 09:00、18:00",
		"15 * * * *":   "每小时第 15 分",
		"0 */2 * * *":  "每 2 小时（第 0 分）",
		"0 9 1 * *":    "每月 1 日 09:00",
		"0 9 * 1 *":    "0 9 * 1 *",
	}
	for in, want := range cases {
		if got := DescribeCron(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	if _, err := Validate("*/10 * * * *"); err == nil || !strings.Contains(err.Error(), "30 分钟") {
		t.Fatalf("too frequent accepted: %v", err)
	}
	if _, err := Validate("0 9 * *"); err == nil {
		t.Fatal("4 fields accepted")
	}
	times, err := Validate("0 9 * * 7")
	if err != nil || len(times) != 3 {
		t.Fatalf("sunday as 7: %v", err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	for _, tm := range times {
		if l := tm.In(loc); l.Weekday() != time.Sunday || l.Hour() != 9 {
			t.Fatalf("next run %v is not Sunday 09:00 in Shanghai", l)
		}
	}
}
