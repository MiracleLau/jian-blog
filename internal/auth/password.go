package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const MinPasswordLength = 10

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)

func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return fmt.Errorf("用户名需为 3–32 位字母、数字、下划线或短横线")
	}
	return nil
}

func ValidatePassword(password string) error {
	n := len([]rune(password))
	if n < MinPasswordLength {
		return fmt.Errorf("密码至少 %d 个字符", MinPasswordLength)
	}
	if n > 128 {
		return fmt.Errorf("密码不能超过 128 个字符")
	}
	return nil
}

func HashPassword(password string) (string, error) {
	const (
		memory      = 64 * 1024
		iterations  = 1
		parallelism = 4
		keyLen      = 32
	)
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, keyLen)
	return fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		memory, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	memory, iterations, parallelism, err := parseParams(parts[3])
	if err != nil {
		return false
	}
	if memory == 0 || memory > 1<<20 || iterations == 0 || iterations > 10 || parallelism == 0 || parallelism > 16 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) < 16 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(want)))
	return subtle.ConstantTimeCompare(want, got) == 1
}

func parseParams(raw string) (memory, iterations uint32, parallelism uint8, err error) {
	seen := make(map[string]bool, 3)
	for _, part := range strings.Split(raw, ",") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			return 0, 0, 0, fmt.Errorf("invalid argon2 params")
		}
		n, convErr := strconv.Atoi(kv[1])
		if convErr != nil || n <= 0 {
			return 0, 0, 0, fmt.Errorf("invalid argon2 params")
		}
		switch kv[0] {
		case "m":
			memory = uint32(n)
		case "t":
			iterations = uint32(n)
		case "p":
			parallelism = uint8(n)
		default:
			return 0, 0, 0, fmt.Errorf("invalid argon2 params")
		}
		seen[kv[0]] = true
	}
	if !seen["m"] || !seen["t"] || !seen["p"] {
		return 0, 0, 0, fmt.Errorf("invalid argon2 params")
	}
	return memory, iterations, parallelism, nil
}
