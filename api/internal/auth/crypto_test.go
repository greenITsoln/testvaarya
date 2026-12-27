package auth

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"varyaa/api/internal/platform"
)

func TestCodeHashIsBoundAndNotPlaintext(t *testing.T) {
	code := "042817"
	hash := CodeHash("pepper-pepper-pepper-pepper-pepper", PurposeRegister, "HR@Example.com", code)
	if hash == code || len(hash) != 64 {
		t.Fatalf("hash %s", hash)
	}
	if hash == CodeHash("pepper-pepper-pepper-pepper-pepper", PurposeCompany, "hr@example.com", code) {
		t.Fatal("purpose was not bound")
	}
	if hash != CodeHash("pepper-pepper-pepper-pepper-pepper", PurposeRegister, " hr@example.com ", code) {
		t.Fatal("email normalization changed the hash")
	}
}

func TestPasswordAndSealRoundTrip(t *testing.T) {
	encoded, err := hashPassword("correct horse 42")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encoded, "correct horse") || !verifyPassword(encoded, "correct horse 42") || verifyPassword(encoded, "wrong horse 42") {
		t.Fatal("password hash failed")
	}
	key := bytes.Repeat([]byte("k"), 32)
	nonce, ciphertext, err := seal(key, []byte("totp-secret-value"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte("totp-secret-value")) {
		t.Fatal("ciphertext kept the secret")
	}
	plain, err := open(key, nonce, ciphertext)
	if err != nil || string(plain) != "totp-secret-value" {
		t.Fatalf("open %q %v", plain, err)
	}
}

func TestLogRedactsAuthenticationSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: platform.ReplaceAttr}))
	logger.Info("auth", "otp", "654321", "totp", "123123", "recovery_code", "abcd-ef01", "otpauth", "otpauth://totp/secret")
	text := buf.String()
	for _, secret := range []string{"654321", "123123", "abcd-ef01", "otpauth://"} {
		if strings.Contains(text, secret) {
			t.Fatalf("log kept %s in %s", secret, text)
		}
	}
}
