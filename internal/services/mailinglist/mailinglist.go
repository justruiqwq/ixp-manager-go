// Package mailinglist ports IXP\Utils\MailingList: per-user mailing list
// subscription preferences (user.prefs.mailinglist.<list> = "1"/"0") used by
// the mailing-list:* commands and the API v4 endpoints.
package mailinglist

import (
	"context"
	"fmt"
	"github.com/jmoiron/sqlx"
	"sort"
	"strings"

	"ixpm/internal/config"
	"ixpm/internal/models"
)

// MailingList is one configured list.
type MailingList struct {
	Key string
	Cfg config.MailingList
	db  *sqlx.DB
}

// New returns the list named key (error when not configured).
func New(cfg *config.Config, db *sqlx.DB, key string) (*MailingList, error) {
	ml, ok := cfg.MailLists.Lists[key]
	if !ok {
		return nil, fmt.Errorf("mailing list not defined in config/mailinglist.php")
	}
	return &MailingList{Key: key, Cfg: ml, db: db}, nil
}

// SubscriberEmails returns the (unique, lower-cased, valid) email addresses of
// users subscribed (or unsubscribed) to the list.
func (m *MailingList) SubscriberEmails(ctx context.Context, subscribed bool) []string {
	var users []models.User
	_ = m.db.SelectContext(ctx, &users, "SELECT * FROM user ORDER BY email")
	seen := map[string]bool{}
	out := []string{}
	for _, u := range users {
		v, _ := u.Pref("mailinglist." + m.Key).(string)
		want := "0"
		if subscribed {
			want = "1"
		}
		if v != want {
			continue
		}
		e := strings.ToLower(strings.TrimSpace(u.Email.String))
		if e == "" || seen[e] || !validEmail(e) {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

// InitResult reports the mailing-list:init outcome.
type InitResult struct {
	Skipped      []string `json:"skipped"`
	Subscribed   []string `json:"subscribed"`
	Unsubscribed []string `json:"unsubscribed"`
	Unknown      []string `json:"unknown"`
}

// Init sets the subscription preference for every user without one: users
// whose address is in addresses become subscribed, others unsubscribed.
func (m *MailingList) Init(ctx context.Context, addresses []string) InitResult {
	res := InitResult{Skipped: []string{}, Subscribed: []string{}, Unsubscribed: []string{}, Unknown: []string{}}
	remaining := map[string]bool{}
	for _, a := range addresses {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" {
			remaining[a] = true
		}
	}
	var users []models.User
	_ = m.db.SelectContext(ctx, &users, "SELECT * FROM user ORDER BY id")
	for i := range users {
		u := &users[i]
		e := strings.ToLower(strings.TrimSpace(u.Email.String))
		if v, _ := u.Pref("mailinglist." + m.Key).(string); v == "1" {
			if remaining[e] {
				res.Skipped = append(res.Skipped, e)
				delete(remaining, e)
			}
			continue
		}
		if remaining[e] {
			u.SetPref("mailinglist."+m.Key, "1")
			res.Subscribed = append(res.Subscribed, e)
			delete(remaining, e)
		} else if validEmail(e) {
			u.SetPref("mailinglist."+m.Key, "0")
			res.Unsubscribed = append(res.Unsubscribed, e)
		} else {
			continue
		}
		_, _ = m.db.ExecContext(ctx, "UPDATE user SET prefs = ?, updated_at = NOW() WHERE id = ?", u.Prefs.String(), u.ID)
	}
	for a := range remaining {
		res.Unknown = append(res.Unknown, a)
	}
	sort.Strings(res.Unknown)
	return res
}

func validEmail(e string) bool {
	return strings.Contains(e, "@") && strings.Contains(e, ".") && !strings.ContainsAny(e, " \t")
}
