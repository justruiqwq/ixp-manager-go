package models

import (
	"encoding/json"
	"strings"

	"ixpm/internal/db"
)

// User maps table `user`. Privileges are not stored here: they live in
// customer_to_users (one row per user/customer pair) since v7.x.
type User struct {
	ID                        int64         `db:"id" json:"id"`
	CustID                    db.NullInt64  `db:"custid" json:"custid"`
	Username                  db.NullString `db:"username" json:"username"`
	Password                  db.NullString `db:"password" json:"password"`
	Email                     db.NullString `db:"email" json:"email"`
	AuthorisedMobile          db.NullString `db:"authorisedMobile" json:"authorisedMobile"`
	UID                       db.NullInt64  `db:"uid" json:"uid"`
	Disabled                  db.NullInt64  `db:"disabled" json:"disabled"`
	LastUpdatedBy             db.NullInt64  `db:"lastupdatedby" json:"lastupdatedby"`
	Creator                   db.NullString `db:"creator" json:"creator"`
	Name                      db.NullString `db:"name" json:"name"`
	PeeringDBID               db.NullInt64  `db:"peeringdb_id" json:"peeringdb_id"`
	ExtraAttributes           JSON          `db:"extra_attributes" json:"extra_attributes"`
	Prefs                     JSON          `db:"prefs" json:"prefs"`
	PasswordFailCount         int64         `db:"password_fail_count" json:"password_fail_count"`
	NoLoginUntil              db.NullTime   `db:"no_login_until" json:"no_login_until"`
	PasswordLastFailAt        db.NullTime   `db:"password_last_fail_at" json:"password_last_fail_at"`
	LoginsThrottledNotifiedAt db.NullTime   `db:"logins_throttled_notified_at" json:"logins_throttled_notified_at"`
	CreatedAt                 db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt                 db.NullTime   `db:"updated_at" json:"updated_at"`

	// CurrentCustomerToUser is the privilege record for the customer the
	// user is currently "logged in as" (user.custid). Loaded on demand by
	// the repository; not a column.
	CurrentCustomerToUser *CustomerToUser `db:"-" json:"-"`
}

// TableName returns the table name.
func (User) TableName() string { return "user" }

// Privs returns the privilege level for the current customer (0 = public
// when no record is loaded).
func (u *User) Privs() int {
	if u.CurrentCustomerToUser == nil {
		return AuthPublic
	}
	return int(u.CurrentCustomerToUser.Privs)
}

// IsCustUser reports whether the user has exactly customer-user privilege.
func (u *User) IsCustUser() bool { return u.Privs() == AuthCustUser }

// IsCustAdmin reports whether the user has exactly customer-admin privilege.
func (u *User) IsCustAdmin() bool { return u.Privs() == AuthCustAdmin }

// IsSuperUser reports whether the user is a superuser.
func (u *User) IsSuperUser() bool { return u.Privs() == AuthSuperuser }

// IsDisabled reports whether the account is disabled.
func (u *User) IsDisabled() bool { return u.Disabled.Valid && u.Disabled.Int64 != 0 }

// Pref returns a nested preference value (e.g. "notes.read_upto").
func (u *User) Pref(path string) any {
	if u.Prefs == nil {
		return nil
	}
	parts := strings.Split(path, ".")
	var cur any = map[string]any(u.Prefs)
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[p]
		if !ok {
			return nil
		}
	}
	return cur
}

// SetPref sets a nested preference value, creating intermediate maps.
func (u *User) SetPref(path string, value any) {
	if u.Prefs == nil {
		u.Prefs = JSON{}
	}
	parts := strings.Split(path, ".")
	cur := map[string]any(u.Prefs)
	for i, p := range parts {
		if i == len(parts)-1 {
			if value == nil {
				delete(cur, p)
			} else {
				cur[p] = value
			}
			return
		}
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
}

// MailingListPref returns the mailing list subscription "1"/"0"/"" for a list.
func (u *User) MailingListPref(list string) string {
	v := u.Pref("mailinglist." + list)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// CustomerToUser maps table `customer_to_users`.
type CustomerToUser struct {
	ID              int64         `db:"id" json:"id"`
	CustomerID      int64         `db:"customer_id" json:"customer_id"`
	UserID          int64         `db:"user_id" json:"user_id"`
	Privs           int64         `db:"privs" json:"privs"`
	ExtraAttributes JSON          `db:"extra_attributes" json:"extra_attributes"`
	LastLoginDate   db.NullTime   `db:"last_login_date" json:"last_login_date"`
	LastLoginFrom   db.NullString `db:"last_login_from" json:"last_login_from"`
	LastLoginVia    db.NullString `db:"last_login_via" json:"last_login_via"`
	CreatedAt       db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt       db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CustomerToUser) TableName() string { return "customer_to_users" }

// PrivsText returns the privilege label.
func (c *CustomerToUser) PrivsText() string { return PrivilegesText[int(c.Privs)] }

// User2FA maps table `user_2fa`.
type User2FA struct {
	ID        int64         `db:"id" json:"id"`
	UserID    int64         `db:"user_id" json:"user_id"`
	Enabled   bool          `db:"enabled" json:"enabled"`
	Secret    db.NullString `db:"secret" json:"secret"`
	FailCount int64         `db:"fail_count" json:"fail_count"`
	CreatedAt db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (User2FA) TableName() string { return "user_2fa" }

// UserRememberToken maps table `user_remember_tokens`.
type UserRememberToken struct {
	ID            int64       `db:"id" json:"id"`
	UserID        int64       `db:"user_id" json:"user_id"`
	Token         string      `db:"token" json:"token"`
	Device        string      `db:"device" json:"device"`
	IP            string      `db:"ip" json:"ip"`
	Expires       db.Time     `db:"expires" json:"expires"`
	Is2FAComplete bool        `db:"is_2fa_complete" json:"is_2fa_complete"`
	CreatedAt     db.Time     `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (UserRememberToken) TableName() string { return "user_remember_tokens" }

// UserLoginHistory maps table `user_logins`.
type UserLoginHistory struct {
	ID               int64         `db:"id" json:"id"`
	UserID           db.NullInt64  `db:"user_id" json:"user_id"`
	IP               string        `db:"ip" json:"ip"`
	At               db.Time       `db:"at" json:"at"`
	CustomerToUserID db.NullInt64  `db:"customer_to_user_id" json:"customer_to_user_id"`
	Via              db.NullString `db:"via" json:"via"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (UserLoginHistory) TableName() string { return "user_logins" }

// ApiKey maps table `api_keys`.
type ApiKey struct {
	ID              int64         `db:"id" json:"id"`
	UserID          int64         `db:"user_id" json:"user_id"`
	TokenIdentifier db.NullString `db:"token_identifier" json:"token_identifier"`
	TokenHash       db.NullString `db:"token_hash" json:"token_hash"`
	APIKey          db.NullString `db:"api_key" json:"api_key"`
	Expires         db.Time       `db:"expires" json:"expires"`
	AllowedIPs      db.NullString `db:"allowed_ips" json:"allowed_ips"`
	LastSeenAt      db.NullTime   `db:"last_seen_at" json:"last_seen_at"`
	LastSeenFrom    db.NullString `db:"last_seen_from" json:"last_seen_from"`
	Description     db.NullString `db:"description" json:"description"`
	CreatedAt       db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt       db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (ApiKey) TableName() string { return "api_keys" }

// AppPassword maps table `app_passwords`.
type AppPassword struct {
	ID           int64         `db:"id" json:"id"`
	UserID       int64         `db:"user_id" json:"user_id"`
	Password     string        `db:"password" json:"password"`
	Salt         db.NullString `db:"salt" json:"salt"`
	Expires      db.Time       `db:"expires" json:"expires"`
	LastSeenAt   db.NullTime   `db:"last_seen_at" json:"last_seen_at"`
	LastSeenFrom db.NullString `db:"last_seen_from" json:"last_seen_from"`
	Description  db.NullString `db:"description" json:"description"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (AppPassword) TableName() string { return "app_passwords" }

// UnknownUserLoginAttempt maps table `unknown_user_login_attempts`.
type UnknownUserLoginAttempt struct {
	ID                 int64       `db:"id" json:"id"`
	Username           string      `db:"username" json:"username"`
	PasswordFailCount  int64       `db:"password_fail_count" json:"password_fail_count"`
	NoLoginUntil       db.NullTime `db:"no_login_until" json:"no_login_until"`
	PasswordLastFailAt db.NullTime `db:"password_last_fail_at" json:"password_last_fail_at"`
}

// TableName returns the table name.
func (UnknownUserLoginAttempt) TableName() string { return "unknown_user_login_attempts" }

// marshalCompact is a helper for logging structs.
func marshalCompact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var _ = marshalCompact
