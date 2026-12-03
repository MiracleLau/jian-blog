package auth

import "testing"

func TestPasswordHashRoundTrip(t *testing.T) {
	const password = "correct-horse-9"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == password {
		t.Fatal("hash equals the plain password")
	}
	if !VerifyPassword(password, hash) {
		t.Fatal("correct password rejected")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword(password, "$argon2id$v=19$m=65536,t=1,p=4$bad$bad") {
		t.Fatal("malformed hash accepted")
	}
}

func TestPasswordValidation(t *testing.T) {
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := ValidatePassword("long-enough-1"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
}

func TestUsernameValidation(t *testing.T) {
	for _, name := range []string{"admin", "a_b-c", "user123"} {
		if err := ValidateUsername(name); err != nil {
			t.Errorf("%q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"ab", "has space", "中文", ""} {
		if err := ValidateUsername(name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}
