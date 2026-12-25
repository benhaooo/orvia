package runs

import (
	"strings"
	"testing"
)

func TestReplyUUID(t *testing.T) {
	if got := replyUUID(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
	if got := replyUUID("om_dc13264520392913993dd051dba21dcf"); got != "om_dc13264520392913993dd051dba21dcf" {
		t.Fatalf("short = %q", got)
	}
	exact := strings.Repeat("a", 50)
	if got := replyUUID(exact); got != exact {
		t.Fatalf("50 chars = %q", got)
	}
	long1 := strings.Repeat("x", 60)
	long2 := strings.Repeat("y", 60)
	got1, got2 := replyUUID(long1), replyUUID(long2)
	if got1 == "" || len(got1) > 50 || got1 != replyUUID(long1) || got1 == got2 {
		t.Fatalf("long = %q vs %q", got1, got2)
	}
}
