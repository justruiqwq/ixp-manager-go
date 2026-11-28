package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"ixpm/internal/config"
)

// Reference values produced with PHP (password_hash / crc32 / sha256).
const (
	phpBcryptHash = "$2y$10$djC/IW.oKEl2BnwXMOcoA.Fj19T9kD1nZ9dYimLiye.8rjhzDnWkO"
	phpAPIKey     = "ixpm_anugMLqnD5jG_SBmwXo6gicSwu0hcOp7vntndPo8s7a6r2UDwtc"
	phpAPIKeyID   = "anugMLqnD5jG"
	phpAPIKeyHash = "594680898ccde1202326e161be3b67def798f450d36d8ddaf23ff9fc8c7ea834"
)

func TestBcryptCompatWithPHP(t *testing.T) {
	if !VerifyPassword(phpBcryptHash, "TestPassw0rd!") {
		t.Errorf("Go must verify a PHP password_hash() bcrypt hash")
	}
	if VerifyPassword(phpBcryptHash, "wrong") {
		t.Errorf("wrong password must not verify")
	}
	h, err := HashPassword("another")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$2y$10$") {
		t.Errorf("generated hash should carry the $2y$ prefix for PHP interop, got %q", h[:7])
	}
	if !VerifyPassword(h, "another") {
		t.Errorf("round trip failed")
	}
	if NeedsRehash(h) {
		t.Errorf("fresh hash should not need rehash")
	}
	if !NeedsRehash("$2y$05$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234") {
		t.Errorf("cost 5 hash should need rehash")
	}
}

func TestAPIKeyRoundTripAndPHPCompat(t *testing.T) {
	// Parse a PHP-generated key.
	id, secret, err := ParseAPIKey(phpAPIKey)
	if err != nil {
		t.Fatalf("ParseAPIKey(PHP key): %v", err)
	}
	if id != phpAPIKeyID {
		t.Errorf("identifier = %q", id)
	}
	if HashAPISecret(secret) != phpAPIKeyHash {
		t.Errorf("secret hash mismatch")
	}
	// Corrupt the checksum.
	bad := phpAPIKey[:50] + "000000"
	if _, _, err := ParseAPIKey(bad); err != ErrAPIKeyInvalidChecksum {
		t.Errorf("expected checksum error, got %v", err)
	}
	if _, _, err := ParseAPIKey("ixpm_short"); err != ErrAPIKeyMalformed {
		t.Errorf("expected malformed error, got %v", err)
	}
	// Generate and re-parse.
	m, err := GenerateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Key) != 56 {
		t.Errorf("key length = %d", len(m.Key))
	}
	id2, secret2, err := ParseAPIKey(m.Key)
	if err != nil {
		t.Fatalf("ParseAPIKey(generated): %v", err)
	}
	if id2 != m.Identifier || HashAPISecret(secret2) != m.SecretHash {
		t.Errorf("generated key round trip mismatch")
	}
}

func TestPasswordPolicy(t *testing.T) {
	cfg := config.PasswordPolicyConfig{MinimumLength: 8, MaximumLength: 72}
	if err := CheckPasswordPolicy(cfg, "longenough"); err != nil {
		t.Errorf("plain password should pass: %v", err)
	}
	if err := CheckPasswordPolicy(cfg, "short"); err == nil {
		t.Errorf("short password must fail")
	}
	cfg.RequireNumbers = true
	cfg.RequireMixedCase = true
	cfg.RequireSymbols = true
	if err := CheckPasswordPolicy(cfg, "longenough"); err == nil {
		t.Errorf("must fail without number/case/symbol")
	}
	p := GeneratePassword(cfg, 12)
	if err := CheckPasswordPolicy(cfg, p); err != nil {
		t.Errorf("generated password must satisfy policy: %v (%q)", err, p)
	}
}

func TestTOTP(t *testing.T) {
	secret, err := TOTPGenerateSecret("user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 32 {
		t.Errorf("expected 32 char base32 secret, got %d", len(secret))
	}
	uri := TOTPProvisioningURI(secret, "user@example.com")
	if !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Errorf("provisioning uri = %q", uri)
	}
	// A known secret/time pair: compute a valid code with the library and validate.
	code, err := totpCode(secret)
	if err != nil {
		t.Fatal(err)
	}
	if !TOTPValidate(secret, code, 1) {
		t.Errorf("valid code rejected")
	}
	if TOTPValidate(secret, "000000", 0) && code != "000000" {
		t.Errorf("bogus code accepted")
	}
}

// totpCode computes the current TOTP code for a secret.
func totpCode(secret string) (string, error) {
	return totp.GenerateCode(secret, time.Now().UTC())
}
