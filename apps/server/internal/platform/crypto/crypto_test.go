package crypto

import (
	"testing"
	"time"
)

// 固定密文与签名样本，确保编码格式稳定不变。
const (
	fixedSealed = "v1.JHmlMa_GZ58N60nW.wjj2hO51pAQl9EJ8P3gZ3A.6Z5Pph0n4I7tArP7Np4Txk4OzXM"
	fixedSigned = "eyJ1IjoiYWJjIiwiYSI6ImNsaV94IiwiZXhwIjoyMTEwNTIzMzQ4fQ.P4s0lFitKA_rk7gdhO3cGGgS5rjo3XT1ELuztvK8ldM"
)

func TestDecryptFixedVector(t *testing.T) {
	got, err := New("dev-only-secret-change-me").Decrypt(fixedSealed)
	if err != nil || got != "飞书 secret 测试" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestVerifyFixedVector(t *testing.T) {
	var s struct{ U, A string }
	if !New("dev-only-secret-change-me").Verify(fixedSigned, &s) || s.U != "abc" || s.A != "cli_x" {
		t.Fatalf("verify failed: %+v", s)
	}
	if New("other").Verify(fixedSigned, &s) {
		t.Fatal("verified with the wrong key")
	}
}

func TestRoundTrip(t *testing.T) {
	b := New("k")
	sealed := b.Encrypt("hello")
	if got, err := b.Decrypt(sealed); err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	tok := b.Sign(map[string]any{"u": "x"}, time.Minute)
	var s struct{ U string }
	if !b.Verify(tok, &s) || s.U != "x" {
		t.Fatal("sign/verify failed")
	}
	if b.Verify(b.Sign(map[string]any{"u": "x"}, -time.Minute), &s) {
		t.Fatal("expired token verified")
	}
}

func TestPassword(t *testing.T) {
	h := HashPassword("correct horse")
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "correct horsE") {
		t.Fatal("check")
	}
	if HashPassword("correct horse") == h {
		t.Fatal("same salt twice")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=1,t=1,p=1$$", "$bcrypt$x$y$z$w"} {
		if CheckPassword(bad, "") {
			t.Fatalf("accepted %q", bad)
		}
	}
	if CheckPasswordOrDummy(nil, "x") {
		t.Fatal("no hash must never match")
	}
}
