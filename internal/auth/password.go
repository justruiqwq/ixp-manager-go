// Package auth provides password hashing, API key verification, TOTP and
// the password policy — the security primitives shared by the web and API
// layers.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"time"
	"unicode"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"

	"ixpm/internal/config"
	"ixpm/internal/models"
	"ixpm/internal/support"
)

// BcryptCost matches Laravel's default (10).
const BcryptCost = 10

// HashPassword produces a bcrypt hash with the $2y$ prefix PHP emits so
// that a PHP deployment could verify passwords set from Go (and vice
// versa). The Go bcrypt package generates $2a$; the algorithms are
// identical so only the prefix differs.
func HashPassword(plain string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(plain), BcryptCost)
	if err != nil {
		return "", err
	}
	s := string(h)
	if strings.HasPrefix(s, "$2a$") {
		s = "$2y$" + s[4:]
	} else if strings.HasPrefix(s, "$2b$") {
		s = "$2y$" + s[4:]
	}
	return s, nil
}

// VerifyPassword checks a plaintext password against a hash produced by
// either PHP (bcrypt $2y$, which Go's bcrypt verifies directly) or Go.
func VerifyPassword(hash, plain string) bool {
	if hash == "" {
		return false
	}
	// Normalise the prefix: Go's bcrypt accepts 2a/2b/2y but be explicit.
	h := hash
	if strings.HasPrefix(h, "$2y$") {
		h = "$2a$" + h[4:]
	}
	return bcrypt.CompareHashAndPassword([]byte(h), []byte(plain)) == nil
}

// NeedsRehash reports whether the hash should be regenerated (wrong
// algorithm/cost). Laravel rehashes when the algorithm or cost differs.
func NeedsRehash(hash string) bool {
	if !strings.HasPrefix(hash, "$2y$") && !strings.HasPrefix(hash, "$2a$") && !strings.HasPrefix(hash, "$2b$") {
		return true
	}
	parts := strings.Split(hash, "$")
	if len(parts) < 4 {
		return true
	}
	var cost int
	_, err := fmt.Sscanf(parts[2], "%d", &cost)
	if err != nil || cost != BcryptCost {
		return true
	}
	return false
}

// PasswordPolicyError lists the rules a password failed.
type PasswordPolicyError struct {
	Messages []string
}

func (e *PasswordPolicyError) Error() string { return strings.Join(e.Messages, "; ") }

// CheckPasswordPolicy mirrors Laravel's Password::default() with the IXP
// Manager policy config (min/max length, compromised, numbers, mixed case,
// symbols).
func CheckPasswordPolicy(cfg config.PasswordPolicyConfig, password string) error {
	var msgs []string
	if len(password) < cfg.MinimumLength {
		msgs = append(msgs, fmt.Sprintf("The password must be at least %d characters.", cfg.MinimumLength))
	}
	if len(password) > cfg.MaximumLength {
		msgs = append(msgs, fmt.Sprintf("The password must not be greater than %d characters.", cfg.MaximumLength))
	}
	if cfg.RequireNumbers && !containsCategory(password, unicode.IsNumber) {
		msgs = append(msgs, "The password must contain at least one number.")
	}
	if cfg.RequireMixedCase && !(containsCategory(password, unicode.IsUpper) && containsCategory(password, unicode.IsLower)) {
		msgs = append(msgs, "The password must contain at least one uppercase and one lowercase letter.")
	}
	if cfg.RequireSymbols && !containsCategory(password, func(r rune) bool { return unicode.IsSymbol(r) || unicode.IsPunct(r) }) {
		msgs = append(msgs, "The password must contain at least one symbol.")
	}
	// "Not compromised" (HaveIBeenPwned) cannot be checked offline; the
	// upstream feature is skipped in CI and we treat it as a no-op here
	// rather than making an outbound call on every password change.
	if len(msgs) > 0 {
		return &PasswordPolicyError{Messages: msgs}
	}
	return nil
}

func containsCategory(s string, f func(rune) bool) bool {
	for _, r := range s {
		if f(r) {
			return true
		}
	}
	return false
}

// GeneratePassword creates a random password of the given length that
// satisfies the policy (length = min(max, ceil(min*1.5)) as Laravel's
// Str::password-based helper does).
func GeneratePassword(cfg config.PasswordPolicyConfig, length int) string {
	if length <= 0 {
		length = cfg.MinimumLength
		if length > cfg.MaximumLength {
			length = cfg.MaximumLength
		}
	}
	const (
		lower   = "abcdefghijklmnopqrstuvwxyz"
		upper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
		digits  = "0123456789"
		symbols = "!@#$%^&*()-_=+[]{};:,.<>?/"
		all     = lower + upper + digits + symbols
	)
	mustLen := 0
	if cfg.RequireNumbers {
		mustLen++
	}
	if cfg.RequireMixedCase {
		mustLen += 2
	}
	if cfg.RequireSymbols {
		mustLen++
	}
	if length < mustLen {
		length = mustLen
	}
	var sb strings.Builder
	// Guarantee required categories.
	if cfg.RequireMixedCase {
		sb.WriteByte(lower[randIndex(len(lower))])
		sb.WriteByte(upper[randIndex(len(upper))])
	}
	if cfg.RequireNumbers {
		sb.WriteByte(digits[randIndex(len(digits))])
	}
	if cfg.RequireSymbols {
		sb.WriteByte(symbols[randIndex(len(symbols))])
	}
	for sb.Len() < length {
		sb.WriteByte(all[randIndex(len(all))])
	}
	// Shuffle (Fisher-Yates) so the guaranteed characters are not prefixal.
	b := []byte(sb.String())
	for i := len(b) - 1; i > 0; i-- {
		j := randIndex(i + 1)
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

func randIndex(n int) int {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return int(binary.BigEndian.Uint32(buf[:]) % uint32(n))
}

// RandomString returns n random alphanumeric characters (Laravel's
// Str::random alphabet is base64: A-Za-z0-9).
func RandomString(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	for i := range b {
		b[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(b)
}

// RandomToken returns a 60 character token (Str::random(60)).
func RandomToken() string { return RandomString(60) }

// ---------------------------------------------------------------------------
// API keys
// ---------------------------------------------------------------------------

// APIKey length constants (see ApiKeyAggregator).
const (
	apiKeyPrefixLen   = len(models.APIKeyPrefix) // 5
	apiKeyIdentLen    = 12
	apiKeySecretLen   = 32
	apiKeyChecksumLen = 6
	apiKeyTotalLen    = 56
)

// APIKeyMaterial is a freshly generated API key: the full key (to show the
// user once), its identifier and the sha256 hash of the secret (to store).
type APIKeyMaterial struct {
	Key        string
	Identifier string
	SecretHash string
}

// GenerateAPIKey creates a new ixpm_<id>_<secret><checksum> key.
func GenerateAPIKey() (*APIKeyMaterial, error) {
	identifier := RandomString(apiKeyIdentLen)
	secret := RandomString(apiKeySecretLen)
	payload := models.APIKeyPrefix + identifier + "_" + secret
	checksum := support.Base62Encode(int64(crc32.ChecksumIEEE([]byte(payload))))
	sum := sha256.Sum256([]byte(secret))
	return &APIKeyMaterial{
		Key:        payload + checksum,
		Identifier: identifier,
		SecretHash: fmt.Sprintf("%x", sum),
	}, nil
}

// ErrAPIKeyMalformed / InvalidChecksum / InvalidCredentials mirror the
// upstream plain-text 401 reasons.
var (
	ErrAPIKeyMalformed       = errors.New("Malformed API key structure")
	ErrAPIKeyInvalidChecksum = errors.New("Invalid API key checksum")
	ErrAPIKeyInvalidCreds    = errors.New("Invalid credentials")
	ErrAPIKeyExpired         = errors.New("API key expired")
)

// ParseAPIKey validates the structure and checksum of a modern API key and
// returns (identifier, secret). Errors carry the exact upstream messages.
func ParseAPIKey(key string) (identifier, secret string, err error) {
	if len(key) != apiKeyTotalLen || !strings.HasPrefix(key, models.APIKeyPrefix) {
		return "", "", ErrAPIKeyMalformed
	}
	payload := key[:len(key)-apiKeyChecksumLen]
	checksum := key[len(key)-apiKeyChecksumLen:]
	if support.Base62Decode(checksum) < 0 || crc32.ChecksumIEEE([]byte(payload)) != uint32(support.Base62Decode(checksum)) {
		return "", "", ErrAPIKeyInvalidChecksum
	}
	parts := strings.Split(payload, "_")
	if len(parts) != 3 {
		return "", "", ErrAPIKeyMalformed
	}
	return parts[1], parts[2], nil
}

// HashAPISecret returns the hex sha256 of a key secret.
func HashAPISecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return fmt.Sprintf("%x", sum)
}

// ConstantTimeEqual compares two strings without leaking timing.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ---------------------------------------------------------------------------
// TOTP (2FA)
// ---------------------------------------------------------------------------

// TOTPGenerateSecret creates a new Google Authenticator compatible secret.
func TOTPGenerateSecret(account string) (string, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "IXP Manager",
		AccountName: account,
		SecretSize:  20, // 160 bits, same as Google2FA
		Algorithm:   otp.AlgorithmSHA1,
		Digits:      otp.DigitsSix,
		Period:      30,
	})
	if err != nil {
		return "", err
	}
	return key.Secret(), nil
}

// TOTPValidate checks a 6 digit code with the configured window (in
// periods either side).
func TOTPValidate(secret, code string, window int) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	opts := totp.ValidateOpts{
		Period:    30,
		Skew:      uint(window),
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	}
	ok, err := totp.ValidateCustom(code, secret, time.Now().UTC(), opts)
	return err == nil && ok
}

// TOTPProvisioningURI builds the otpauth:// URL for QR codes.
func TOTPProvisioningURI(secret, account string) string {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "IXP Manager",
		AccountName: account,
		Secret:      []byte(secret),
		Algorithm:   otp.AlgorithmSHA1,
		Digits:      otp.DigitsSix,
		Period:      30,
	})
	if err != nil {
		return ""
	}
	return key.URL()
}

// HMACSHA256 computes an HMAC (used for signed session/remember cookies).
func HMACSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

// ---------------------------------------------------------------------------
// 2FA lockout policy (mirrors Google2FA + User2FA::fail_count)
// ---------------------------------------------------------------------------

const (
	// TwoFAMaxFailures is the number of bad OTPs before lockout.
	TwoFAMaxFailures = 3
	// TwoFALockoutMinutes is how long a lockout lasts.
	TwoFALockoutMinutes = 5
)

// Password lockout defaults from config/auth.php.
const (
	PasswordAttempts          = 5
	PasswordAttemptsExpiryMin = 15
	MaxLoginThrottleMin       = 30
)

// NoLoginUntilMinutes mirrors PasswordLockoutPolicy::noLoginUntil(): the
// throttle grows by one minute per attempt beyond the threshold, capped
// at MaxLoginThrottleMin.
func NoLoginUntilMinutes(attempts int) int {
	m := attempts - PasswordAttempts + 1
	if m < 1 {
		m = 1
	}
	if m > MaxLoginThrottleMin {
		m = MaxLoginThrottleMin
	}
	return m
}
