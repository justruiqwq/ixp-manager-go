package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
)

// PasswordResetRepo mirrors Laravel's password broker over `password_resets`
// (upstream keys tokens by username via User::getEmailForPasswordReset()).
type PasswordResetRepo struct {
	db      *sqlx.DB
	hashKey []byte
	// Expire is the token lifetime (config auth.passwords.users.expire, 7 days).
	Expire time.Duration
	// Throttle is the minimum interval between two tokens for one user (60s).
	Throttle time.Duration
}

// NewPasswordResetRepo builds the broker with the application key as hash key.
func NewPasswordResetRepo(d *sqlx.DB, hashKey []byte) *PasswordResetRepo {
	return &PasswordResetRepo{db: d, hashKey: hashKey, Expire: 7 * 24 * time.Hour, Throttle: 60 * time.Second}
}

// ErrResetToken is returned for an unknown / expired / throttled token.
var ErrResetToken = errors.New("password reset token is invalid")

// CreateToken issues a new reset token for a username (Laravel createToken()).
func (r *PasswordResetRepo) CreateToken(ctx context.Context, username string) (string, error) {
	var last *time.Time
	_ = r.db.GetContext(ctx, &last, "SELECT created_at FROM password_resets WHERE email = ? ORDER BY created_at DESC LIMIT 1", username)
	if last != nil && r.Throttle > 0 && time.Since(*last) < r.Throttle {
		return "", ErrResetToken
	}
	raw := make([]byte, 45)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw) // 60 chars like Str::random(60)
	if _, err := r.db.ExecContext(ctx, "DELETE FROM password_resets WHERE email = ?", username); err != nil {
		return "", err
	}
	if _, err := r.db.ExecContext(ctx, "INSERT INTO password_resets (email, token, created_at) VALUES (?,?,?)", username, r.hash(token), db.Now()); err != nil {
		return "", err
	}
	return token, nil
}

// Validate checks the token for a username (exists, HMAC matches, not expired).
func (r *PasswordResetRepo) Validate(ctx context.Context, username, token string) error {
	var stored string
	var created time.Time
	if err := r.db.GetContext(ctx, &stored, "SELECT token FROM password_resets WHERE email = ? ORDER BY created_at DESC LIMIT 1", username); err != nil {
		return ErrResetToken
	}
	if !hmac.Equal([]byte(stored), []byte(r.hash(token))) {
		return ErrResetToken
	}
	_ = r.db.GetContext(ctx, &created, "SELECT created_at FROM password_resets WHERE email = ? ORDER BY created_at DESC LIMIT 1", username)
	if r.Expire > 0 && time.Since(created) > r.Expire {
		_, _ = r.db.ExecContext(ctx, "DELETE FROM password_resets WHERE email = ?", username)
		return ErrResetToken
	}
	return nil
}

// Delete invalidates the tokens of a username.
func (r *PasswordResetRepo) Delete(ctx context.Context, username string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM password_resets WHERE email = ?", username)
	return err
}

func (r *PasswordResetRepo) hash(token string) string {
	m := hmac.New(sha256.New, r.hashKey)
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

// ResetURL builds the password reset link for an email (route login@reset-password).
func ResetURL(appURL, token, username string) string {
	return strings.TrimRight(appURL, "/") + "/password/reset/" + token + "?username=" + username
}
