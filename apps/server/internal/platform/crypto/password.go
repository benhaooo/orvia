package crypto

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// argon2id 参数参考 OWASP 密码存储建议（m=19 MiB, t=2, p=1）。参数会随哈希串一并存储，后续调高只影响新生成的哈希。
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
)

var std = base64.RawStdEncoding

// HashPassword 返回 PHC 格式字符串：$argon2id$v=19$m=…,t=…,p=…$<salt>$<hash>。
func HashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, std.EncodeToString(salt), std.EncodeToString(key))
}

func CheckPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	salt, err1 := std.DecodeString(parts[4])
	want, err2 := std.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// 账号不存在时改用 dummyHash 走一遍完整校验，使“邮箱不存在”与“密码错误”耗时接近，防止时序侧信道探测。
var dummyHash = sync.OnceValue(func() string { return HashPassword("orvia-no-such-account") })

func CheckPasswordOrDummy(hash *string, password string) bool {
	if hash == nil {
		CheckPassword(dummyHash(), password)
		return false
	}
	return CheckPassword(*hash, password)
}
