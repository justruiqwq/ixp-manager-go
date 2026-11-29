package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"

	"ixpm/internal/db"
)

// Customer maps table `cust`.
type Customer struct {
	ID                        int64         `db:"id" json:"id"`
	Name                      db.NullString `db:"name" json:"name"`
	Type                      db.NullInt64  `db:"type" json:"type"`
	Shortname                 db.NullString `db:"shortname" json:"shortname"`
	Autsys                    db.NullInt64  `db:"autsys" json:"autsys"`
	MaxPrefixes               db.NullInt64  `db:"maxprefixes" json:"maxprefixes"`
	MaxPrefixesV6             db.NullInt64  `db:"maxprefixesv6" json:"maxprefixesv6"`
	PeeringEmail              db.NullString `db:"peeringemail" json:"peeringemail"`
	NocPhone                  db.NullString `db:"nocphone" json:"nocphone"`
	Noc24hPhone               db.NullString `db:"noc24hphone" json:"noc24hphone"`
	NocFax                    db.NullString `db:"nocfax" json:"nocfax"`
	NocEmail                  db.NullString `db:"nocemail" json:"nocemail"`
	NocHours                  db.NullString `db:"nochours" json:"nochours"`
	NocWWW                    db.NullString `db:"nocwww" json:"nocwww"`
	IrrdbID                   db.NullInt64  `db:"irrdb" json:"irrdb"`
	PeeringMacro              db.NullString `db:"peeringmacro" json:"peeringmacro"`
	PeeringPolicy             db.NullString `db:"peeringpolicy" json:"peeringpolicy"`
	CorpWWW                   db.NullString `db:"corpwww" json:"corpwww"`
	DateJoin                  db.Date       `db:"datejoin" json:"datejoin"`
	DateLeave                 db.Date       `db:"dateleave" json:"dateleave"`
	Status                    db.NullInt64  `db:"status" json:"status"`
	ActivePeeringMatrix       db.NullBool   `db:"activepeeringmatrix" json:"activepeeringmatrix"`
	LastUpdatedBy             db.NullInt64  `db:"lastupdatedby" json:"lastupdatedby"`
	Creator                   db.NullString `db:"creator" json:"creator"`
	CompanyRegisteredDetailID db.NullInt64  `db:"company_registered_detail_id" json:"company_registered_detail_id"`
	CompanyBillingDetailsID   db.NullInt64  `db:"company_billing_details_id" json:"company_billing_details_id"`
	PeeringMacroV6            db.NullString `db:"peeringmacrov6" json:"peeringmacrov6"`
	AbbreviatedName           db.NullString `db:"abbreviatedName" json:"abbreviatedName"`
	MD5Support                db.NullString `db:"MD5Support" json:"MD5Support"`
	Reseller                  db.NullInt64  `db:"reseller" json:"reseller"`
	IsReseller                bool          `db:"isReseller" json:"isReseller"`
	InManrs                   bool          `db:"in_manrs" json:"in_manrs"`
	InPeeringDB               bool          `db:"in_peeringdb" json:"in_peeringdb"`
	PeeringDBOAuth            bool          `db:"peeringdb_oauth" json:"peeringdb_oauth"`
	CreatedAt                 db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt                 db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Customer) TableName() string { return "cust" }

// TypeText returns the human readable customer type.
func (c *Customer) TypeText() string {
	if !c.Type.Valid {
		return "Unknown"
	}
	return CustTypesText[int(c.Type.Int64)]
}

// StatusText returns the human readable customer status.
func (c *Customer) StatusText() string {
	if !c.Status.Valid {
		return "Unknown"
	}
	return CustStatusText[int(c.Status.Int64)]
}

// IsType reports whether the customer is of the given type.
func (c *Customer) IsType(t int) bool { return c.Type.Valid && c.Type.Int64 == int64(t) }

// HasLeft reports whether the customer has a dateleave in the past.
func (c *Customer) HasLeft() bool {
	return c.DateLeave.Valid && !c.DateLeave.Time.IsZero()
}

// ASN returns the ASN (0 when unset).
func (c *Customer) ASN() int64 { return c.Autsys.Or(0) }

// AsMacro mirrors Customer::asMacro(). Returns the AS-SET / routing macro
// for the protocol, falling back to asnPrefix + ASN when none is set.
func (c *Customer) AsMacro(protocol int, asnPrefix string, nullIfNoMacro bool) (string, error) {
	if protocol != ProtoIPv4 && protocol != ProtoIPv6 {
		return "", fmt.Errorf("invalid protocol: %d", protocol)
	}
	if protocol == ProtoIPv6 && c.PeeringMacroV6.Valid && len(c.PeeringMacroV6.String) > 3 {
		return c.PeeringMacroV6.String, nil
	}
	if c.PeeringMacro.Valid && len(c.PeeringMacro.String) > 3 {
		return c.PeeringMacro.String, nil
	}
	if nullIfNoMacro {
		return "", nil
	}
	return fmt.Sprintf("%s%d", asnPrefix, c.ASN()), nil
}

// FormattedName renders the customer name using the configured format
// (%n name, %a abbreviated, %s shortname, %i ASN, %j "[ASn]", %k "ASn",
// %l " - ASn"). Associates always use abbreviatedName / name.
func (c *Customer) FormattedName(format string) string {
	if c.IsType(CustTypeAssociate) {
		if c.AbbreviatedName.Valid && c.AbbreviatedName.String != "" {
			return c.AbbreviatedName.String
		}
		return c.Name.String
	}
	if format == "" {
		format = "%a %j"
	}
	name := c.Name.String
	abbrev := c.AbbreviatedName.String
	if abbrev == "" {
		abbrev = name
	}
	asn := fmt.Sprintf("%d", c.ASN())
	r := strings.NewReplacer(
		"%n", name,
		"%a", abbrev,
		"%s", c.Shortname.String,
		"%i", asn,
		"%j", "[AS"+asn+"]",
		"%k", "AS"+asn,
		"%l", " - AS"+asn,
	)
	return r.Replace(format)
}

// CompanyBillingDetail maps table `company_billing_detail`.
type CompanyBillingDetail struct {
	ID                    int64         `db:"id" json:"id"`
	BillingContactName    db.NullString `db:"billingContactName" json:"billingContactName"`
	BillingAddress1       db.NullString `db:"billingAddress1" json:"billingAddress1"`
	BillingAddress2       db.NullString `db:"billingAddress2" json:"billingAddress2"`
	BillingAddress3       db.NullString `db:"billingAddress3" json:"billingAddress3"`
	BillingTownCity       db.NullString `db:"billingTownCity" json:"billingTownCity"`
	BillingPostcode       db.NullString `db:"billingPostcode" json:"billingPostcode"`
	BillingCountry        db.NullString `db:"billingCountry" json:"billingCountry"`
	BillingEmail          db.NullString `db:"billingEmail" json:"billingEmail"`
	BillingTelephone      db.NullString `db:"billingTelephone" json:"billingTelephone"`
	VatNumber             db.NullString `db:"vatNumber" json:"vatNumber"`
	VatRate               db.NullString `db:"vatRate" json:"vatRate"`
	PurchaseOrderRequired bool          `db:"purchaseOrderRequired" json:"purchaseOrderRequired"`
	PurchaseOrderNumber   db.NullString `db:"purchaseOrderNumber" json:"purchaseOrderNumber"`
	InvoiceMethod         db.NullString `db:"invoiceMethod" json:"invoiceMethod"`
	InvoiceEmail          db.NullString `db:"invoiceEmail" json:"invoiceEmail"`
	BillingFrequency      db.NullString `db:"billingFrequency" json:"billingFrequency"`
	Notes                 db.NullString `db:"notes" json:"notes"`
	CreatedAt             db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt             db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CompanyBillingDetail) TableName() string { return "company_billing_detail" }

// CompanyRegisteredDetail maps table `company_registration_detail`.
type CompanyRegisteredDetail struct {
	ID             int64         `db:"id" json:"id"`
	RegisteredName db.NullString `db:"registeredName" json:"registeredName"`
	CompanyNumber  db.NullString `db:"companyNumber" json:"companyNumber"`
	Jurisdiction   db.NullString `db:"jurisdiction" json:"jurisdiction"`
	Address1       db.NullString `db:"address1" json:"address1"`
	Address2       db.NullString `db:"address2" json:"address2"`
	Address3       db.NullString `db:"address3" json:"address3"`
	TownCity       db.NullString `db:"townCity" json:"townCity"`
	Postcode       db.NullString `db:"postcode" json:"postcode"`
	Country        db.NullString `db:"country" json:"country"`
	Notes          db.NullString `db:"notes" json:"notes"`
	CreatedAt      db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt      db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CompanyRegisteredDetail) TableName() string { return "company_registration_detail" }

// Contact maps table `contact`.
type Contact struct {
	ID            int64         `db:"id" json:"id"`
	CustID        db.NullInt64  `db:"custid" json:"custid"`
	Name          string        `db:"name" json:"name"`
	Email         db.NullString `db:"email" json:"email"`
	Phone         db.NullString `db:"phone" json:"phone"`
	Mobile        db.NullString `db:"mobile" json:"mobile"`
	UpdatedAt     db.NullTime   `db:"updated_at" json:"updated_at"`
	LastUpdatedBy db.NullInt64  `db:"lastupdatedby" json:"lastupdatedby"`
	Creator       db.NullString `db:"creator" json:"creator"`
	CreatedAt     db.NullTime   `db:"created_at" json:"created_at"`
	Position      db.NullString `db:"position" json:"position"`
	Notes         db.NullString `db:"notes" json:"notes"`
}

// TableName returns the table name.
func (Contact) TableName() string { return "contact" }

// ContactGroup maps table `contact_group`.
type ContactGroup struct {
	ID          int64       `db:"id" json:"id"`
	Name        string      `db:"name" json:"name"`
	Description string      `db:"description" json:"description"`
	Type        string      `db:"type" json:"type"`
	Active      bool        `db:"active" json:"active"`
	LimitedTo   int64       `db:"limited_to" json:"limited_to"`
	CreatedAt   db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (ContactGroup) TableName() string { return "contact_group" }

// ContactToGroup maps table `contact_to_group` (pivot, no PK).
type ContactToGroup struct {
	ContactID      int64       `db:"contact_id" json:"contact_id"`
	ContactGroupID int64       `db:"contact_group_id" json:"contact_group_id"`
	CreatedAt      db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt      db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (ContactToGroup) TableName() string { return "contact_to_group" }

// CustomerTag maps table `cust_tag`.
type CustomerTag struct {
	ID           int64         `db:"id" json:"id"`
	Tag          string        `db:"tag" json:"tag"`
	DisplayAs    string        `db:"display_as" json:"display_as"`
	Description  db.NullString `db:"description" json:"description"`
	InternalOnly bool          `db:"internal_only" json:"internal_only"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CustomerTag) TableName() string { return "cust_tag" }

// CustomerToCustomerTag maps table `cust_to_cust_tag` (pivot, no PK).
type CustomerToCustomerTag struct {
	CustomerTagID int64       `db:"customer_tag_id" json:"customer_tag_id"`
	CustomerID    int64       `db:"customer_id" json:"customer_id"`
	CreatedAt     db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CustomerToCustomerTag) TableName() string { return "cust_to_cust_tag" }

// CustomerNote maps table `cust_notes`.
type CustomerNote struct {
	ID         int64       `db:"id" json:"id"`
	CustomerID int64       `db:"customer_id" json:"customer_id"`
	Private    bool        `db:"private" json:"private"`
	Title      string      `db:"title" json:"title"`
	Note       string      `db:"note" json:"note"`
	CreatedAt  db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt  db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CustomerNote) TableName() string { return "cust_notes" }

// CustomerEquipment maps table `custkit`.
type CustomerEquipment struct {
	ID        int64         `db:"id" json:"id"`
	CustID    db.NullInt64  `db:"custid" json:"custid"`
	CabinetID db.NullInt64  `db:"cabinetid" json:"cabinetid"`
	Name      db.NullString `db:"name" json:"name"`
	Descr     db.NullString `db:"descr" json:"descr"`
	CreatedAt db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CustomerEquipment) TableName() string { return "custkit" }

// Logo maps table `logos`.
type Logo struct {
	ID           int64        `db:"id" json:"id"`
	CustomerID   db.NullInt64 `db:"customer_id" json:"customer_id"`
	Type         string       `db:"type" json:"type"`
	OriginalName string       `db:"original_name" json:"original_name"`
	StoredName   string       `db:"stored_name" json:"stored_name"`
	UploadedBy   string       `db:"uploaded_by" json:"uploaded_by"`
	Width        int64        `db:"width" json:"width"`
	Height       int64        `db:"height" json:"height"`
	CreatedAt    db.Time      `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Logo) TableName() string { return "logos" }

// ShardedPath returns stored_name[0]/[1]/stored_name.
func (l *Logo) ShardedPath() string {
	s := l.StoredName
	if len(s) < 2 {
		return s
	}
	return string(s[0]) + "/" + string(s[1]) + "/" + s
}

// PeeringManager maps table `peering_manager`.
type PeeringManager struct {
	ID            int64         `db:"id" json:"id"`
	CustID        db.NullInt64  `db:"custid" json:"custid"`
	PeerID        db.NullInt64  `db:"peerid" json:"peerid"`
	EmailLastSent db.NullTime   `db:"email_last_sent" json:"email_last_sent"`
	EmailsSent    db.NullInt64  `db:"emails_sent" json:"emails_sent"`
	Peered        db.NullBool   `db:"peered" json:"peered"`
	Rejected      db.NullBool   `db:"rejected" json:"rejected"`
	Notes         db.NullString `db:"notes" json:"notes"`
	CreatedAt     db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (PeeringManager) TableName() string { return "peering_manager" }

// JSON is a longtext column holding JSON that must round trip as raw JSON
// (never as an escaped string) in API responses.
type JSON map[string]any

// Value implements driver.Valuer.
func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	return json.Marshal(j)
}

// Scan implements sql.Scanner.
func (j *JSON) Scan(v any) error {
	if v == nil {
		*j = nil
		return nil
	}
	var b []byte
	switch t := v.(type) {
	case []byte:
		b = t
	case string:
		b = []byte(t)
	default:
		return fmt.Errorf("models.JSON: cannot scan %T", v)
	}
	m := map[string]any{}
	if len(strings.TrimSpace(string(b))) == 0 {
		*j = m
		return nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("models.JSON: %w", err)
	}
	*j = m
	return nil
}

// MarshalJSON emits the raw object. An empty object encodes as [] exactly like
// PHP's array cast (json_encode of an empty array) so API v4 output matches.
func (j JSON) MarshalJSON() ([]byte, error) {
	if j == nil {
		return []byte("null"), nil
	}
	if len(j) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(phpEmptyObjects(map[string]any(j)))
}

// phpEmptyObjects rewrites empty maps to empty slices recursively, matching
// PHP's json_encode of arrays decoded with assoc=true (Laravel array casts).
func phpEmptyObjects(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			return []any{}
		}
		for k, e := range x {
			x[k] = phpEmptyObjects(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = phpEmptyObjects(e)
		}
		return x
	}
	return v
}

// UnmarshalJSON parses the raw object.
func (j *JSON) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*j = nil
		return nil
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*j = m
	return nil
}

// String renders the JSON compactly.
func (j JSON) String() string {
	if j == nil {
		return ""
	}
	b, _ := json.Marshal(j)
	return string(b)
}
