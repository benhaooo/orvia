package tasks

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	digits    = regexp.MustCompile(`^\d+$`)
	hourList  = regexp.MustCompile(`^\d+(,\d+)+$`)
	everyHour = regexp.MustCompile(`^\*/(\d+)$`)
	dowList   = regexp.MustCompile(`^[0-7](,[0-7])*$`)
)

func DescribeCron(expr string) string {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return expr
	}
	m, h, dom, mon, dow := f[0], f[1], f[2], f[3], f[4]
	if !digits.MatchString(m) || mon != "*" {
		return expr
	}
	names := []string{"日", "一", "二", "三", "四", "五", "六", "日"}
	pad := func(s string) string {
		if len(s) < 2 {
			return "0" + s
		}
		return s
	}
	minute := pad(m)
	mi, _ := strconv.Atoi(m)
	if h == "*" && dom == "*" && dow == "*" {
		return fmt.Sprintf("每小时第 %d 分", mi)
	}
	if hourList.MatchString(h) && dom == "*" && dow == "*" {
		var parts []string
		for x := range strings.SplitSeq(h, ",") {
			parts = append(parts, pad(x)+":"+minute)
		}
		return "每天 " + strings.Join(parts, "、")
	}
	if !digits.MatchString(h) {
		if e := everyHour.FindStringSubmatch(h); e != nil && dom == "*" && dow == "*" {
			return fmt.Sprintf("每 %s 小时（第 %d 分）", e[1], mi)
		}
		return expr
	}
	at := pad(h) + ":" + minute
	switch {
	case dom == "*" && dow == "*":
		return "每天 " + at
	case dom == "*" && (dow == "1-5" || dow == "MON-FRI"):
		return "工作日 " + at
	case dom == "*" && dowList.MatchString(dow):
		var ds []string
		for d := range strings.SplitSeq(dow, ",") {
			n, _ := strconv.Atoi(d)
			ds = append(ds, names[n])
		}
		return "每周" + strings.Join(ds, "、") + " " + at
	case digits.MatchString(dom) && dow == "*":
		return "每月 " + dom + " 日 " + at
	}
	return expr
}
