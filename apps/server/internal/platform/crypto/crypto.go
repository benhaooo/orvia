// Package crypto 负责静态凭证加密与短时 token 签名。格式与早期 TypeScript 服务端保持兼容，确保历史密文和链接仍可正常解析。
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

type Box struct{ key []byte }

func New(secret string) *Box {
	k := sha256.Sum256([]byte(secret))
	return &Box{key: k[:]}
}

// Encrypt 使用 AES-256-GCM 加密，输出 base64url 编码的 "v1.<iv>.<tag>.<ciphertext>"。
func (b *Box) Encrypt(plain string) string {
	block, _ := aes.NewCipher(b.key)
	gcm, _ := cipher.NewGCM(block)
	iv := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(iv)
	sealed := gcm.Seal(nil, iv, []byte(plain), nil)
	ct, tag := sealed[:len(sealed)-gcm.Overhead()], sealed[len(sealed)-gcm.Overhead():]
	return strings.Join([]string{"v1", b64.EncodeToString(iv), b64.EncodeToString(tag), b64.EncodeToString(ct)}, ".")
}

func (b *Box) Decrypt(sealed string) (string, error) {
	parts := strings.Split(sealed, ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return "", errors.New("unknown ciphertext version")
	}
	iv, err1 := b64.DecodeString(parts[1])
	tag, err2 := b64.DecodeString(parts[2])
	ct, err3 := b64.DecodeString(parts[3])
	if err := errors.Join(err1, err2, err3); err != nil {
		return "", err
	}
	block, _ := aes.NewCipher(b.key)
	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, iv, append(ct, tag...), nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (b *Box) Sign(payload map[string]any, ttl time.Duration) string {
	data := map[string]any{}
	for k, v := range payload {
		data[k] = v
	}
	data["exp"] = time.Now().Add(ttl).Unix()
	raw, _ := json.Marshal(data)
	body := b64.EncodeToString(raw)
	return body + "." + b.mac(body)
}

func (b *Box) Verify(token string, out any) bool {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || body == "" || sig == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(b.mac(body)), []byte(sig)) != 1 {
		return false
	}
	raw, err := b64.DecodeString(body)
	if err != nil {
		return false
	}
	var exp struct {
		Exp *float64 `json:"exp"`
	}
	if json.Unmarshal(raw, &exp) != nil || exp.Exp == nil || *exp.Exp < float64(time.Now().Unix()) {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

// Derive 按用途（label）派生确定性密钥；所有共享同一 SECRET_KEY 的进程都会得到相同结果。
func (b *Box) Derive(label string) []byte {
	h := hmac.New(sha256.New, b.key)
	h.Write([]byte("derive:" + label))
	return h.Sum(nil)
}

func (b *Box) mac(body string) string {
	h := hmac.New(sha256.New, b.key)
	h.Write([]byte(body))
	return b64.EncodeToString(h.Sum(nil))
}

func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	const hexdigits = "0123456789abcdef"
	out := make([]byte, len(sum)*2)
	for i, c := range sum {
		out[i*2], out[i*2+1] = hexdigits[c>>4], hexdigits[c&15]
	}
	return string(out)
}

func RandomToken() string {
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	return b64.EncodeToString(buf)
}
