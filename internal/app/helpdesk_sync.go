package app

import (
	"context"
	"fmt"

	"ixpm/internal/models"
	"ixpm/internal/services/helpdesk"
)

// HelpdeskSyncResult reports what a helpdesk sync did.
type HelpdeskSyncResult struct {
	OrganisationsCreated, OrganisationsUpdated, UsersCreated, UsersUpdated, Errors int
	Messages                                                                       []string
}

// SyncHelpdesk pushes customers (as organisations) and their contacts (as
// users) to the configured helpdesk backend — the intended behaviour of
// the upstream helpdesk:update-organisations command.
func (a *App) SyncHelpdesk(ctx context.Context, h helpdesk.Backend, cust *models.Customer) (HelpdeskSyncResult, error) {
	var res HelpdeskSyncResult
	// Organisation lookup by external_id (= customer id, convention used upstream).
	org, _ := h.OrganisationFind(ctx, cust.ID)
	if org == nil {
		id, err := h.OrganisationCreate(ctx, cust)
		if err != nil {
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("organisation create for %s: %v", cust.Name.String, err))
			return res, err
		}
		res.OrganisationsCreated++
		org = &helpdesk.Organisation{ID: id, Name: cust.Name.String}
	} else {
		if err := h.OrganisationUpdate(ctx, org.ID, cust); err != nil {
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("organisation update for %s: %v", cust.Name.String, err))
		} else {
			res.OrganisationsUpdated++
		}
	}
	// Contacts → users.
	contacts, _ := a.Store.Contacts.ContactsForCustomer(ctx, cust.ID)
	for i := range contacts {
		c := &contacts[i]
		if c.Email.String == "" {
			continue
		}
		existing, _ := a.Store.Users.GetByEmail(ctx, c.Email.String)
		_ = existing
		uid, _ := a.helpdeskUserID(c)
		if uid != 0 {
			if err := h.UserUpdate(ctx, uid, c); err != nil {
				res.Errors++
				res.Messages = append(res.Messages, fmt.Sprintf("user update for %s: %v", c.Email.String, err))
			} else {
				res.UsersUpdated++
			}
			continue
		}
		if z, ok := h.(*helpdesk.Zendesk); ok {
			if u, err := z.UserFindByEmail(ctx, c.Email.String); err == nil && u != nil {
				_ = h.UserUpdate(ctx, u.ID, c)
				res.UsersUpdated++
				continue
			}
		}
		if _, err := h.UserCreate(ctx, c, org.ID); err != nil {
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("user create for %s: %v", c.Email.String, err))
			continue
		}
		res.UsersCreated++
	}
	return res, nil
}

// helpdeskUserID returns the helpdesk user id stored for a contact (none is
// stored by the upstream schema; 0 means unknown).
func (a *App) helpdeskUserID(c *models.Contact) (int64, error) { return 0, nil }
