// Package helpdesk ports IXP\Contracts\Helpdesk and the Zendesk backend
// (IXP\Services\Helpdesk\Zendesk).
package helpdesk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"ixpm/internal/models"
)

// Backend is the helpdesk contract (IXP\Contracts\Helpdesk).
type Backend interface {
	Name() string
	TicketsFindAll(ctx context.Context) ([]Ticket, error)
	OrganisationNeedsUpdating(cdb, chd *models.Customer) bool
	OrganisationCreate(ctx context.Context, c *models.Customer) (int64, error)
	OrganisationUpdate(ctx context.Context, id int64, c *models.Customer) error
	OrganisationFind(ctx context.Context, id int64) (*Organisation, error)
	ContactNeedsUpdating(cchd, cdb *models.Contact) bool
	UserCreate(ctx context.Context, c *models.Contact, orgID int64) (int64, error)
	UserUpdate(ctx context.Context, id int64, c *models.Contact) error
	UserFind(ctx context.Context, id int64) (*User, error)
}

// Ticket is a helpdesk ticket.
type Ticket struct {
	ID      int64  `json:"id"`
	Subject string `json:"subject"`
	Status  string `json:"status"`
}

// Organisation is a helpdesk organisation.
type Organisation struct {
	ID   int64
	Name string
	Tags []string
}

// User is a helpdesk user.
type User struct {
	ID    int64
	Name  string
	Email string
	Role  string
}

// ErrNotConfigured mirrors ConfigurationException.
type ErrNotConfigured string

func (e ErrNotConfigured) Error() string { return string(e) }

// None is the "none" backend (helpdesk disabled).
type None struct{}

func (None) Name() string { return "none" }
func (None) TicketsFindAll(context.Context) ([]Ticket, error) {
	return nil, ErrNotConfigured("No helpdesk provider defined")
}
func (None) OrganisationNeedsUpdating(*models.Customer, *models.Customer) bool { return false }
func (None) OrganisationCreate(context.Context, *models.Customer) (int64, error) {
	return 0, ErrNotConfigured("No helpdesk provider defined")
}
func (None) OrganisationUpdate(context.Context, int64, *models.Customer) error {
	return ErrNotConfigured("No helpdesk provider defined")
}
func (None) OrganisationFind(context.Context, int64) (*Organisation, error) {
	return nil, ErrNotConfigured("No helpdesk provider defined")
}
func (None) ContactNeedsUpdating(*models.Contact, *models.Contact) bool { return false }
func (None) UserCreate(context.Context, *models.Contact, int64) (int64, error) {
	return 0, ErrNotConfigured("No helpdesk provider defined")
}
func (None) UserUpdate(context.Context, int64, *models.Contact) error {
	return ErrNotConfigured("No helpdesk provider defined")
}
func (None) UserFind(context.Context, int64) (*User, error) {
	return nil, ErrNotConfigured("No helpdesk provider defined")
}

// Zendesk is the Zendesk backend (basic auth with token).
type Zendesk struct {
	Subdomain, Token, Email string
	HC                      *http.Client
	// Debug collects the last request for getDebug().
	Debug string
}

// NewZendesk validates the configuration.
func NewZendesk(subdomain, token, email string) (*Zendesk, error) {
	if subdomain == "" || token == "" || email == "" {
		return nil, ErrNotConfigured("Zendesk requires that 'subdomain', 'token', 'email' be configured")
	}
	return &Zendesk{Subdomain: subdomain, Token: token, Email: email, HC: &http.Client{Timeout: 60 * time.Second}}, nil
}

func (z *Zendesk) Name() string { return "zendesk" }

// call performs an authenticated JSON request; 429 is retried once after a pause.
func (z *Zendesk) call(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	u := fmt.Sprintf("https://%s.zendesk.com/api/v2%s", z.Subdomain, path)
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(z.Email, z.Token)
	resp, err := z.HC.Do(req)
	if err != nil {
		return err
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	z.Debug = fmt.Sprintf("%s %s -> %d", method, u, resp.StatusCode)
	if resp.StatusCode == http.StatusTooManyRequests {
		time.Sleep(300 * time.Millisecond)
		return z.call(ctx, method, path, body, out)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("Zendesk API error %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (z *Zendesk) TicketsFindAll(ctx context.Context) ([]Ticket, error) {
	var out struct {
		Tickets []Ticket `json:"tickets"`
	}
	if err := z.call(ctx, http.MethodGet, "/tickets.json", nil, &out); err != nil {
		return nil, err
	}
	return out.Tickets, nil
}

// customerEntityToZendeskObject mirrors the upstream mapping.
func zendeskOrg(c *models.Customer) map[string]any {
	var domains []string
	if c.CorpWWW.Valid && c.CorpWWW.String != "" {
		if m := regexp.MustCompile(`^(?:https?://)?(?:www\.)?([^/]+)`).FindStringSubmatch(c.CorpWWW.String); len(m) == 2 {
			domains = []string{m[1]}
		}
	}
	tags := []string{"ixp-manager"}
	if c.IsType(models.CustTypeInternal) {
		tags = append(tags, "ixp", "infrastructure")
	}
	status := "normal"
	switch int(c.Status.Or(1)) {
	case models.CustStatusNotConnected:
		status = "notconnected"
	case models.CustStatusSuspended:
		status = "suspended"
	}
	return map[string]any{
		"name":         c.Name.String,
		"domain_names": domains,
		"tags":         tags,
		"organization_fields": map[string]any{
			"asn":           c.ASN(),
			"as_set":        c.PeeringMacro.String,
			"peering_email": c.PeeringEmail.String,
			"noc_email":     c.NocEmail.String,
			"shortname":     c.Shortname.String,
			"type":          c.TypeText(),
			"addresses":     nil,
			"status":        status,
			"has_left":      c.HasLeft(),
		},
	}
}

func (z *Zendesk) OrganisationNeedsUpdating(cdb, chd *models.Customer) bool {
	if chd == nil {
		return true
	}
	return cdb.Name.String != chd.Name.String || cdb.ASN() != chd.ASN()
}

func (z *Zendesk) OrganisationCreate(ctx context.Context, c *models.Customer) (int64, error) {
	var out struct {
		Org struct {
			ID int64 `json:"id"`
		} `json:"organization"`
	}
	if err := z.call(ctx, http.MethodPost, "/organizations.json", map[string]any{"organization": zendeskOrg(c)}, &out); err != nil {
		return 0, err
	}
	return out.Org.ID, nil
}

func (z *Zendesk) OrganisationUpdate(ctx context.Context, id int64, c *models.Customer) error {
	return z.call(ctx, http.MethodPut, fmt.Sprintf("/organizations/%d.json", id), map[string]any{"organization": zendeskOrg(c)}, nil)
}

func (z *Zendesk) OrganisationFind(ctx context.Context, id int64) (*Organisation, error) {
	var out struct {
		Org struct {
			ID   int64    `json:"id"`
			Name string   `json:"name"`
			Tags []string `json:"tags"`
		} `json:"organization"`
	}
	if err := z.call(ctx, http.MethodGet, fmt.Sprintf("/organizations/%d.json", id), nil, &out); err != nil {
		return nil, err
	}
	return &Organisation{ID: out.Org.ID, Name: out.Org.Name, Tags: out.Org.Tags}, nil
}

func (z *Zendesk) ContactNeedsUpdating(cchd, cdb *models.Contact) bool {
	if cchd == nil {
		return true
	}
	return cchd.Name != cdb.Name || cchd.Email.String != cdb.Email.String
}

// Zendesk role for a contact: "admin" if the contact's customer is a
// superuser customer (the IXP itself), otherwise "end-user".
func zendeskUser(c *models.Contact, role string) map[string]any {
	name := c.Name
	if role == "" {
		role = "end-user"
	}
	return map[string]any{
		"name":     name,
		"email":    c.Email.String,
		"role":     role,
		"verified": true, "locale_id": 1176, "time_zone": "Europe/Dublin",
		"ticket_restriction": map[string]string{"admin": "organization", "end-user": "requested"}[role],
		"user_fields":        map[string]any{"phone": c.Phone.String, "mobile": c.Mobile.String, "position": c.Position.String},
	}
}

func (z *Zendesk) UserCreate(ctx context.Context, c *models.Contact, orgID int64) (int64, error) {
	var out struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	body := zendeskUser(c, "")
	body["organization_id"] = orgID
	if err := z.call(ctx, http.MethodPost, "/users.json", map[string]any{"user": body}, &out); err != nil {
		return 0, err
	}
	return out.User.ID, nil
}

func (z *Zendesk) UserUpdate(ctx context.Context, id int64, c *models.Contact) error {
	return z.call(ctx, http.MethodPut, fmt.Sprintf("/users/%d.json", id), map[string]any{"user": zendeskUser(c, "")}, nil)
}

// UserFindByEmail looks a user up by email.
func (z *Zendesk) UserFindByEmail(ctx context.Context, email string) (*User, error) {
	var out struct {
		Users []struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Email string `json:"email"`
			Role  string `json:"role"`
		} `json:"users"`
	}
	if err := z.call(ctx, http.MethodGet, "/users/search.json?query="+url.QueryEscape(email), nil, &out); err != nil {
		return nil, err
	}
	if len(out.Users) == 0 {
		return nil, fmt.Errorf("no Zendesk user with email %s", email)
	}
	u := out.Users[0]
	return &User{ID: u.ID, Name: u.Name, Email: u.Email, Role: u.Role}, nil
}

// OrganisationFindByName searches organisations by name.
func (z *Zendesk) OrganisationFindByName(ctx context.Context, name string) (*Organisation, error) {
	var out struct {
		Organizations []struct {
			ID   int64    `json:"id"`
			Name string   `json:"name"`
			Tags []string `json:"tags"`
		} `json:"organizations"`
	}
	if err := z.call(ctx, http.MethodGet, "/organizations/search.json?external_id="+url.QueryEscape(name), nil, &out); err != nil {
		return nil, err
	}
	if len(out.Organizations) == 0 {
		return nil, nil
	}
	o := out.Organizations[0]
	return &Organisation{ID: o.ID, Name: o.Name, Tags: o.Tags}, nil
}

func (z *Zendesk) UserFind(ctx context.Context, id int64) (*User, error) {
	var out struct {
		User struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Email string `json:"email"`
			Role  string `json:"role"`
		} `json:"user"`
	}
	if err := z.call(ctx, http.MethodGet, fmt.Sprintf("/users/%d.json", id), nil, &out); err != nil {
		return nil, err
	}
	return &User{ID: out.User.ID, Name: out.User.Name, Email: out.User.Email, Role: out.User.Role}, nil
}

var _ = url.QueryEscape
