package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRFCVector(t *testing.T) {
	// RFC 6238 test secret for SHA1, truncated to 6 digits.
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	code, err := TOTPCode(secret, time.Unix(59, 0))
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" {
		t.Fatalf("code = %q", code)
	}
	if !VerifyTOTP(secret, code, time.Unix(59, 0)) {
		t.Fatal("current code rejected")
	}
	if !VerifyTOTP(secret, code, time.Unix(59+30, 0)) {
		t.Fatal("one-period drift rejected")
	}
	if VerifyTOTP(secret, code, time.Unix(59+120, 0)) {
		t.Fatal("stale code accepted")
	}
}

func TestTOTPRejectsMalformed(t *testing.T) {
	if VerifyTOTP("not-base32!", "123456", time.Now()) {
		t.Fatal("invalid secret accepted")
	}
	if VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "12345", time.Now()) {
		t.Fatal("short code accepted")
	}
	if VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "abcdef", time.Now()) {
		t.Fatal("non-numeric code accepted")
	}
}

func TestTOTPSecretAndURI(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 32 {
		t.Fatalf("secret length = %d", len(secret))
	}
	uri := TOTPURI("myblog", "admin", secret)
	for _, want := range []string{"otpauth://totp/myblog:admin", "secret=" + secret, "issuer=myblog"} {
		if !strings.Contains(uri, want) {
			t.Errorf("uri missing %q: %s", want, uri)
		}
	}
}
