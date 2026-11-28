package store

import (
	"context"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// UserRepo handles the `user`, `customer_to_users`, `user_2fa`,
// `user_remember_tokens`, `user_logins` and `unknown_user_login_attempts`
// tables.
type UserRepo struct {
	db *sqlx.DB
}

const userCols = `u.id, u.custid, u.username, u.password, u.email, u.authorisedMobile, u.uid, u.disabled,
	u.lastupdatedby, u.creator, u.name, u.peeringdb_id, u.extra_attributes, u.prefs, u.password_fail_count,
	u.no_login_until, u.password_last_fail_at, u.logins_throttled_notified_at, u.created_at, u.updated_at`

// GetByID loads a user by primary key.
func (r *UserRepo) GetByID(ctx context.Context, id int64) (*models.User, error) {
	var u models.User
	if err := get(ctx, r.db, &u, "SELECT "+userCols+" FROM user u WHERE u.id = ?", id); err != nil {
		return nil, err
	}
	return &u, nil
}

// GetByUsername loads a user by (lowercased) username.
func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*models.User, error) {
	var u models.User
	if err := get(ctx, r.db, &u, "SELECT "+userCols+" FROM user u WHERE u.username = ?", strings.ToLower(strings.TrimSpace(username))); err != nil {
		return nil, err
	}
	return &u, nil
}

// GetByEmail loads the first user with the given email.
func (r *UserRepo) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	var u models.User
	if err := get(ctx, r.db, &u, "SELECT "+userCols+" FROM user u WHERE u.email = ? ORDER BY u.id LIMIT 1", strings.ToLower(strings.TrimSpace(email))); err != nil {
		return nil, err
	}
	return &u, nil
}

// EmailExists reports whether any user has the email.
func (r *UserRepo) EmailExists(ctx context.Context, email string) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM user WHERE email = ?", strings.ToLower(strings.TrimSpace(email)))
	return n > 0, err
}

// UsernameExists reports whether any user has the username.
func (r *UserRepo) UsernameExists(ctx context.Context, username string, excludeID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM user WHERE username = ? AND id != ?", strings.ToLower(strings.TrimSpace(username)), excludeID)
	return n > 0, err
}

// LoadPrivs populates u.CurrentCustomerToUser from customer_to_users for
// the user's current customer (user.custid). If the user has no current
// customer but exactly one membership, that one is used.
func (r *UserRepo) LoadPrivs(ctx context.Context, u *models.User) error {
	var c2u models.CustomerToUser
	if u.CustID.Valid {
		err := get(ctx, r.db, &c2u, "SELECT * FROM customer_to_users WHERE user_id = ? AND customer_id = ?", u.ID, u.CustID.Int64)
		if err == nil {
			u.CurrentCustomerToUser = &c2u
			return nil
		}
		if !IsNotFound(err) {
			return err
		}
	}
	// Fall back to the highest privilege membership (superuser accounts
	// created by the setup wizard may have no custid set until login).
	var all []models.CustomerToUser
	if err := selectRows(ctx, r.db, &all, "SELECT * FROM customer_to_users WHERE user_id = ? ORDER BY privs DESC, id ASC", u.ID); err != nil {
		return err
	}
	if len(all) == 0 {
		u.CurrentCustomerToUser = nil
		return nil
	}
	if !u.CustID.Valid {
		u.CustID = db.Int64From(all[0].CustomerID)
		u.CurrentCustomerToUser = &all[0]
		return nil
	}
	u.CurrentCustomerToUser = nil
	return nil
}

// Memberships lists all customer_to_users rows for a user.
func (r *UserRepo) Memberships(ctx context.Context, userID int64) ([]models.CustomerToUser, error) {
	var out []models.CustomerToUser
	err := selectRows(ctx, r.db, &out, "SELECT * FROM customer_to_users WHERE user_id = ? ORDER BY id", userID)
	return out, err
}

// MembershipsForCustomer lists the customer_to_users rows of a customer.
func (r *UserRepo) MembershipsForCustomer(ctx context.Context, custID int64) ([]models.CustomerToUser, error) {
	var out []models.CustomerToUser
	err := selectRows(ctx, r.db, &out, "SELECT * FROM customer_to_users WHERE customer_id = ? ORDER BY id", custID)
	return out, err
}

// MembershipFor loads the customer_to_users row for (user, customer).
func (r *UserRepo) MembershipFor(ctx context.Context, userID, custID int64) (*models.CustomerToUser, error) {
	var c2u models.CustomerToUser
	if err := get(ctx, r.db, &c2u, "SELECT * FROM customer_to_users WHERE user_id = ? AND customer_id = ?", userID, custID); err != nil {
		return nil, err
	}
	return &c2u, nil
}

// SwitchCustomer sets user.custid and reloads privileges.
func (r *UserRepo) SwitchCustomer(ctx context.Context, u *models.User, custID int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user SET custid = ? WHERE id = ?", custID, u.ID)
	if err != nil {
		return err
	}
	u.CustID = db.Int64From(custID)
	return r.LoadPrivs(ctx, u)
}

// UpdateLastLogin records login time/IP/via on the membership.
func (r *UserRepo) UpdateLastLogin(ctx context.Context, c2uID int64, ip, via string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE customer_to_users SET last_login_date = ?, last_login_from = ?, last_login_via = ? WHERE id = ?",
		db.Now(), ip, via, c2uID)
	return err
}

// RecordLogin writes a user_logins row (when login history is enabled).
func (r *UserRepo) RecordLogin(ctx context.Context, userID, c2uID int64, ip, via string) error {
	_, err := r.db.ExecContext(ctx, "INSERT INTO user_logins (user_id, ip, at, customer_to_user_id, via, created_at, updated_at) VALUES (?,?,?,?,?,?,?)",
		userID, ip, db.Now(), c2uID, via, db.Now(), db.Now())
	return err
}

// Create inserts a new user and returns it with the ID set.
func (r *UserRepo) Create(ctx context.Context, u *models.User) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO user (custid, username, password, email, authorisedMobile, uid, disabled, lastupdatedby, creator, name,
		peeringdb_id, extra_attributes, prefs, password_fail_count, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.CustID, strings.ToLower(u.Username.String), u.Password, strings.ToLower(u.Email.String), u.AuthorisedMobile, u.UID, u.Disabled,
		u.LastUpdatedBy, u.Creator, u.Name, u.PeeringDBID, u.ExtraAttributes.String(), u.Prefs.String(), 0, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	u.ID = id
	u.CreatedAt = db.Time{Time: now}
	return nil
}

// Update persists editable user fields.
func (r *UserRepo) Update(ctx context.Context, u *models.User) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user SET custid=?, username=?, password=?, email=?, authorisedMobile=?, uid=?, disabled=?,
		lastupdatedby=?, name=?, peeringdb_id=?, extra_attributes=?, prefs=?, updated_at=? WHERE id=?`,
		u.CustID, strings.ToLower(u.Username.String), u.Password, strings.ToLower(u.Email.String), u.AuthorisedMobile, u.UID, u.Disabled,
		u.LastUpdatedBy, u.Name, u.PeeringDBID, u.ExtraAttributes.String(), u.Prefs.String(), db.Now(), u.ID)
	return err
}

// SavePrefs persists only the prefs JSON.
func (r *UserRepo) SavePrefs(ctx context.Context, u *models.User) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user SET prefs = ?, updated_at = ? WHERE id = ?", u.Prefs.String(), db.Now(), u.ID)
	return err
}

// SetPassword updates the bcrypt hash and clears lockout state.
func (r *UserRepo) SetPassword(ctx context.Context, userID int64, hash string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user SET password = ?, password_fail_count = 0, no_login_until = NULL, password_last_fail_at = NULL, logins_throttled_notified_at = NULL, updated_at = ? WHERE id = ?",
		hash, db.Now(), userID)
	return err
}

// ResetLockoutState zeroes the four lockout columns.
func (r *UserRepo) ResetLockoutState(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user SET password_fail_count = 0, no_login_until = NULL, password_last_fail_at = NULL, logins_throttled_notified_at = NULL WHERE id = ?", userID)
	return err
}

// Disable toggles the disabled flag.
func (r *UserRepo) Disable(ctx context.Context, userID int64, disabled bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user SET disabled = ?, updated_at = ? WHERE id = ?", disabled, db.Now(), userID)
	return err
}

// Delete removes the user (and memberships).
func (r *UserRepo) Delete(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM user WHERE id = ?", userID)
	return err
}

// AddMembership creates a customer_to_users row.
func (r *UserRepo) AddMembership(ctx context.Context, userID, custID, privs int64, extra models.JSON) (*models.CustomerToUser, error) {
	now := db.Now()
	ex := "{}"
	if extra != nil {
		ex = extra.String()
	}
	res, err := r.db.ExecContext(ctx, "INSERT INTO customer_to_users (customer_id, user_id, privs, extra_attributes, created_at, updated_at) VALUES (?,?,?,?,?,?)",
		custID, userID, privs, ex, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &models.CustomerToUser{ID: id, CustomerID: custID, UserID: userID, Privs: privs, ExtraAttributes: extra, CreatedAt: db.Time{Time: now}}, nil
}

// UpdateMembershipPrivs sets the privilege on a membership.
func (r *UserRepo) UpdateMembershipPrivs(ctx context.Context, c2uID, privs int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE customer_to_users SET privs = ?, updated_at = ? WHERE id = ?", privs, db.Now(), c2uID)
	return err
}

// RemoveMembership deletes a membership.
func (r *UserRepo) RemoveMembership(ctx context.Context, c2uID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM customer_to_users WHERE id = ?", c2uID)
	return err
}

// MembershipByID loads a membership by id.
func (r *UserRepo) MembershipByID(ctx context.Context, id int64) (*models.CustomerToUser, error) {
	var c2u models.CustomerToUser
	if err := get(ctx, r.db, &c2u, "SELECT * FROM customer_to_users WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &c2u, nil
}

// Search finds users by username/email fragment, returning rows with the
// GROUP_CONCAT'd customer names and privilege tags as the PHP CLI does.
type UserSearchRow struct {
	ID        int64         `db:"id" json:"id"`
	Name      db.NullString `db:"name" json:"name"`
	Username  db.NullString `db:"username" json:"username"`
	Email     db.NullString `db:"email" json:"email"`
	Customers db.NullString `db:"cname" json:"customers"`
	Privs     db.NullString `db:"privs" json:"privs"`
}

// Search mirrors usersViaUsernameOrEmail() used by user:find etc.
func (r *UserRepo) Search(ctx context.Context, term string) ([]UserSearchRow, error) {
	like := "%" + term + "%"
	var out []UserSearchRow
	err := selectRows(ctx, r.db, &out, `SELECT user.id AS id, user.name AS name, user.username AS username, user.email AS email,
		GROUP_CONCAT( c.name SEPARATOR "\n" ) AS cname,
		GROUP_CONCAT( CASE WHEN c2u.privs = 3 THEN "SU" WHEN c2u.privs = 2 THEN "CA" WHEN c2u.privs = 1 THEN "CU" END SEPARATOR "\n" ) AS privs
		FROM user LEFT JOIN customer_to_users AS c2u ON c2u.user_id = user.id LEFT JOIN cust AS c ON c.id = c2u.customer_id
		WHERE user.username LIKE ? OR user.email LIKE ?
		GROUP BY user.id, user.name, user.username, user.email ORDER BY user.id`, like, like)
	return out, err
}

// ListByPrivs lists users having a membership with the given privilege
// (or all users when privs < 0), distinct.
func (r *UserRepo) ListByPrivs(ctx context.Context, privs int64, activeOnly bool) ([]models.User, error) {
	q := "SELECT " + userCols + " FROM user u"
	if privs >= 0 {
		q += " LEFT JOIN customer_to_users AS c2u ON c2u.user_id = u.id"
	}
	q += " WHERE 1=1"
	if privs >= 0 {
		q += " AND c2u.privs = ?"
	}
	if activeOnly {
		q += " AND u.disabled = 0"
	}
	q += " GROUP BY u.id ORDER BY u.id"
	var out []models.User
	var args []any
	if privs >= 0 {
		args = append(args, privs)
	}
	if err := selectRows(ctx, r.db, &out, q, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByUsernames lists active users with the given usernames.
func (r *UserRepo) ListByUsernames(ctx context.Context, usernames []string) ([]models.User, error) {
	var out []models.User
	if len(usernames) == 0 {
		return out, nil
	}
	// MySQL satisfies the IN() via the username index, so upstream emits
	// users in username order; make that explicit.
	q := "SELECT " + userCols + " FROM user u WHERE u.disabled = 0 AND u.username IN (" + placeholders(len(usernames)) + ") ORDER BY u.username"
	if err := selectRows(ctx, r.db, &out, q, strArgs(usernames)...); err != nil {
		return nil, err
	}
	return out, nil
}

// All loads every user.
func (r *UserRepo) All(ctx context.Context) ([]models.User, error) {
	var out []models.User
	err := selectRows(ctx, r.db, &out, "SELECT "+userCols+" FROM user u ORDER BY u.id")
	return out, err
}

// ActiveCountWithPrivilege counts active users of a customer at a privilege.
func (r *UserRepo) ActiveCountWithPrivilege(ctx context.Context, custID, privs int64) (int, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM user u JOIN customer_to_users c2u ON c2u.user_id = u.id WHERE c2u.customer_id = ? AND c2u.privs = ? AND u.disabled = 0", custID, privs)
	return n, err
}

// ---- 2FA ----

// TwoFA loads the user_2fa row for a user.
func (r *UserRepo) TwoFA(ctx context.Context, userID int64) (*models.User2FA, error) {
	var t models.User2FA
	if err := get(ctx, r.db, &t, "SELECT * FROM user_2fa WHERE user_id = ?", userID); err != nil {
		return nil, err
	}
	return &t, nil
}

// TwoFASetup creates a disabled user_2fa row with the given secret.
func (r *UserRepo) TwoFASetup(ctx context.Context, userID int64, secret string) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, "INSERT INTO user_2fa (user_id, enabled, secret, fail_count, created_at, updated_at) VALUES (?,?,?,?,?,?) ON DUPLICATE KEY UPDATE secret = VALUES(secret)",
		userID, false, secret, 0, now, now)
	return err
}

// TwoFAEnable sets the enabled flag.
func (r *UserRepo) TwoFAEnable(ctx context.Context, userID int64, enabled bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user_2fa SET enabled = ?, fail_count = 0, updated_at = ? WHERE user_id = ?", enabled, db.Now(), userID)
	return err
}

// TwoFADelete removes the 2FA record.
func (r *UserRepo) TwoFADelete(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM user_2fa WHERE user_id = ?", userID)
	return err
}

// TwoFAIncrementFail bumps the fail counter and returns the new value.
func (r *UserRepo) TwoFAIncrementFail(ctx context.Context, userID int64) (int64, error) {
	if _, err := r.db.ExecContext(ctx, "UPDATE user_2fa SET fail_count = fail_count + 1, updated_at = ? WHERE user_id = ?", db.Now(), userID); err != nil {
		return 0, err
	}
	var t models.User2FA
	if err := get(ctx, r.db, &t, "SELECT * FROM user_2fa WHERE user_id = ?", userID); err != nil {
		return 0, err
	}
	return t.FailCount, nil
}

// TwoFAResetLockout zeroes the fail counter.
func (r *UserRepo) TwoFAResetLockout(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user_2fa SET fail_count = 0, updated_at = ? WHERE user_id = ?", db.Now(), userID)
	return err
}

// ---- Remember tokens ----

// RememberTokenCreate stores a new remember-me token.
func (r *UserRepo) RememberTokenCreate(ctx context.Context, userID int64, token, device, ip string, expires time.Time) (*models.UserRememberToken, error) {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO user_remember_tokens (user_id, token, device, ip, expires, is_2fa_complete, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)",
		userID, token, device, ip, expires.UTC(), false, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &models.UserRememberToken{ID: id, UserID: userID, Token: token, Device: device, IP: ip, Expires: db.Time{Time: expires.UTC()}}, nil
}

// RememberTokenFind loads a non-expired token.
func (r *UserRepo) RememberTokenFind(ctx context.Context, userID int64, token string) (*models.UserRememberToken, error) {
	var t models.UserRememberToken
	if err := get(ctx, r.db, &t, "SELECT * FROM user_remember_tokens WHERE user_id = ? AND token = ? AND expires > ?", userID, token, db.Now()); err != nil {
		return nil, err
	}
	return &t, nil
}

// RememberTokenDelete removes a token (logout).
func (r *UserRepo) RememberTokenDelete(ctx context.Context, userID int64, token string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM user_remember_tokens WHERE user_id = ? AND token = ?", userID, token)
	return err
}

// RememberTokenMark2FA records that 2FA was completed for this token.
func (r *UserRepo) RememberTokenMark2FA(ctx context.Context, userID int64, token string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user_remember_tokens SET is_2fa_complete = 1, updated_at = ? WHERE user_id = ? AND token = ?", db.Now(), userID, token)
	return err
}

// RememberTokenReset2FA clears the 2FA-complete flag for all of a user's tokens.
func (r *UserRepo) RememberTokenReset2FA(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user_remember_tokens SET is_2fa_complete = 0, updated_at = ? WHERE user_id = ?", db.Now(), userID)
	return err
}

// RememberTokensPurgeExpired deletes expired tokens.
func (r *UserRepo) RememberTokensPurgeExpired(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM user_remember_tokens WHERE expires < ?", db.Now())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// LoginHistory lists login history rows for a user.
func (r *UserRepo) LoginHistory(ctx context.Context, userID int64, limit int) ([]models.UserLoginHistory, error) {
	var out []models.UserLoginHistory
	err := selectRows(ctx, r.db, &out, "SELECT * FROM user_logins WHERE user_id = ? ORDER BY at DESC LIMIT ?", userID, limit)
	return out, err
}

// ---- Unknown user lockout ----

// UnknownUserLockout loads or creates the lockout row for a username.
func (r *UserRepo) UnknownUserLockout(ctx context.Context, username string) (*models.UnknownUserLoginAttempt, error) {
	var u models.UnknownUserLoginAttempt
	err := get(ctx, r.db, &u, "SELECT * FROM unknown_user_login_attempts WHERE username = ?", username)
	if err == nil {
		return &u, nil
	}
	if !IsNotFound(err) {
		return nil, err
	}
	res, ierr := r.db.ExecContext(ctx, "INSERT INTO unknown_user_login_attempts (username, password_fail_count) VALUES (?, 0)", username)
	if ierr != nil {
		return nil, ierr
	}
	id, _ := res.LastInsertId()
	return &models.UnknownUserLoginAttempt{ID: id, Username: username}, nil
}

// UnknownUserRecordFailure increments the fail count and sets the lockout window.
func (r *UserRepo) UnknownUserRecordFailure(ctx context.Context, id int64, failCount int64, noLoginUntil *time.Time) error {
	now := db.Now()
	var until any
	if noLoginUntil != nil {
		until = noLoginUntil.UTC()
	}
	_, err := r.db.ExecContext(ctx, "UPDATE unknown_user_login_attempts SET password_fail_count = ?, no_login_until = ?, password_last_fail_at = ? WHERE id = ?", failCount, until, now, id)
	return err
}

// RecordFailure records a failed password attempt and optional lockout.
func (r *UserRepo) RecordFailure(ctx context.Context, userID, attempts int64, noLoginUntil *time.Time) error {
	now := db.Now()
	var until any
	if noLoginUntil != nil {
		until = noLoginUntil.UTC()
	}
	_, err := r.db.ExecContext(ctx, "UPDATE user SET password_fail_count = ?, no_login_until = ?, password_last_fail_at = ? WHERE id = ?", attempts, until, now, userID)
	return err
}

// UnknownUserPrune deletes stale rows.
func (r *UserRepo) UnknownUserPrune(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM unknown_user_login_attempts WHERE password_last_fail_at IS NULL OR password_last_fail_at < ?", cutoff.UTC())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ---- API keys ----

// ApiKeyRepo handles `api_keys`.
type ApiKeyRepo struct {
	db *sqlx.DB
}

const apiKeyCols = `k.id, k.user_id, k.token_identifier, k.token_hash, k.api_key, k.expires, k.allowed_ips, k.last_seen_at, k.last_seen_from, k.description, k.created_at, k.updated_at`

// GetByLegacyKey looks up a plaintext (legacy) API key.
func (r *ApiKeyRepo) GetByLegacyKey(ctx context.Context, key string) (*models.ApiKey, error) {
	var k models.ApiKey
	if err := get(ctx, r.db, &k, "SELECT "+apiKeyCols+" FROM api_keys k WHERE k.api_key = ? LIMIT 1", key); err != nil {
		return nil, err
	}
	return &k, nil
}

// GetByIdentifier looks up a key by its token identifier.
func (r *ApiKeyRepo) GetByIdentifier(ctx context.Context, identifier string) (*models.ApiKey, error) {
	var k models.ApiKey
	if err := get(ctx, r.db, &k, "SELECT "+apiKeyCols+" FROM api_keys k WHERE k.token_identifier = ? LIMIT 1", identifier); err != nil {
		return nil, err
	}
	return &k, nil
}

// GetByID loads a key by primary key.
func (r *ApiKeyRepo) GetByID(ctx context.Context, id int64) (*models.ApiKey, error) {
	var k models.ApiKey
	if err := get(ctx, r.db, &k, "SELECT "+apiKeyCols+" FROM api_keys k WHERE k.id = ?", id); err != nil {
		return nil, err
	}
	return &k, nil
}

// ListForUser lists a user's keys, newest first.
func (r *ApiKeyRepo) ListForUser(ctx context.Context, userID int64) ([]models.ApiKey, error) {
	var out []models.ApiKey
	err := selectRows(ctx, r.db, &out, "SELECT "+apiKeyCols+" FROM api_keys k WHERE k.user_id = ? ORDER BY k.id DESC", userID)
	return out, err
}

// CountForUser counts a user's non-expired keys.
func (r *ApiKeyRepo) CountForUser(ctx context.Context, userID int64) (int, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM api_keys WHERE user_id = ? AND expires >= ?", userID, db.Now())
	return n, err
}

// UpdateLastSeen records last_seen_at / last_seen_from.
func (r *ApiKeyRepo) UpdateLastSeen(ctx context.Context, id int64, ip string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE api_keys SET last_seen_at = ?, last_seen_from = ? WHERE id = ?", db.Now(), ip, id)
	return err
}

// Create inserts a new API key.
func (r *ApiKeyRepo) Create(ctx context.Context, k *models.ApiKey) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO api_keys (user_id, token_identifier, token_hash, api_key, expires, allowed_ips, description, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, k.UserID, k.TokenIdentifier, k.TokenHash, k.APIKey, k.Expires.Time.UTC(), k.AllowedIPs, k.Description, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	k.ID = id
	k.CreatedAt = db.Time{Time: now}
	return nil
}

// Delete removes a key.
func (r *ApiKeyRepo) Delete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM api_keys WHERE id = ?", id)
	return err
}

// ExpiringOn returns keys whose expiry falls on the given day.
func (r *ApiKeyRepo) ExpiringOn(ctx context.Context, day time.Time) ([]models.ApiKey, error) {
	var out []models.ApiKey
	err := selectRows(ctx, r.db, &out, "SELECT "+apiKeyCols+" FROM api_keys k WHERE DATE(k.expires) = ? ORDER BY k.user_id", day.UTC().Format("2006-01-02"))
	return out, err
}

// ExpungeOlderThan deletes keys expired more than the given duration ago.
func (r *ApiKeyRepo) ExpungeOlderThan(ctx context.Context, olderThan time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM api_keys WHERE expires IS NOT NULL AND expires < ?", olderThan.UTC())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
