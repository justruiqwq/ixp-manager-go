package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Customer create / edit (CustomerController@store/update + Customer\Store)
// ---------------------------------------------------------------------------

var (
	peeringMacroRe = regexp.MustCompile(`(?i)^(AS-[A-Z0-9]+(?:-[A-Z0-9]+)*|AS[1-9][0-9]*(?::AS-[A-Z0-9]+(?:-[A-Z0-9]+)*)?)$`)
	shortnameRe    = regexp.MustCompile(`[a-z0-9]+`)
	emailRe        = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	urlRe          = regexp.MustCompile(`^(https?|ftp)://[^\s/$.?#].[^\s]*$`)
)

// isPhone mirrors IXP\Rules\IsPhone.
func isPhone(s string) bool {
	if s == "" {
		return true
	}
	digits := 0
	for _, r := range s {
		switch {
		case unicode.IsNumber(r):
			digits++
		case r == '+' || r == '-' || r == '(' || r == ')' || r == '.' || unicode.IsSpace(r):
		default:
			return false
		}
	}
	return digits >= 7 && len(s) <= 25
}

// customerForm is the CustomerController edit form payload.
type customerForm struct {
	Name                string `json:"name"`
	Type                int64  `json:"type"`
	Shortname           string `json:"shortname"`
	CorpWWW             string `json:"corpwww"`
	DateJoin            string `json:"datejoin"`
	DateLeave           string `json:"dateleave"`
	Status              int64  `json:"status"`
	MD5Support          string `json:"MD5Support"`
	AbbreviatedName     string `json:"abbreviatedName"`
	Autsys              int64  `json:"autsys"`
	MaxPrefixes         int64  `json:"maxprefixes"`
	MaxPrefixesV6       int64  `json:"maxprefixesv6"`
	PeeringEmail        string `json:"peeringemail"`
	PeeringMacro        string `json:"peeringmacro"`
	PeeringMacroV6      string `json:"peeringmacrov6"`
	PeeringPolicy       string `json:"peeringpolicy"`
	Irrdb               int64  `json:"irrdb"`
	NocPhone            string `json:"nocphone"`
	Noc24hPhone         string `json:"noc24hphone"`
	NocFax              string `json:"nocfax"`
	NocEmail            string `json:"nocemail"`
	NocHours            string `json:"nochours"`
	NocWWW              string `json:"nocwww"`
	Reseller            int64  `json:"reseller"`
	IsResold            bool   `json:"isResold"`
	IsReseller          bool   `json:"isReseller"`
	ActivePeeringMatrix bool   `json:"activepeeringmatrix"`
	InManrs             bool   `json:"in_manrs"`
	InPeeringDB         bool   `json:"in_peeringdb"`
	PeeringDBOAuth      bool   `json:"peeringdb_oauth"`
}

// validateCustomerForm mirrors Customer\Store::rules(). cust may be nil (create).
func (h *Handler) validateCustomerForm(r *http.Request, in *customerForm, cust *models.Customer) map[string][]string {
	errs := map[string][]string{}
	add := func(k, m string) { errs[k] = append(errs[k], m) }
	str := func(s string) string { return strings.TrimSpace(s) }

	if str(in.Name) == "" {
		add("name", "The name field is required.")
	} else if len(in.Name) > 255 {
		add("name", "The name may not be greater than 255 characters.")
	}
	if _, ok := models.CustTypesText[int(in.Type)]; !ok {
		add("type", "The selected type is invalid.")
	}
	sn := str(in.Shortname)
	if sn == "" {
		add("shortname", "The shortname field is required.")
	} else {
		if len(sn) > 30 {
			add("shortname", "The shortname may not be greater than 30 characters.")
		}
		if !shortnameRe.MatchString(strings.ToLower(sn)) || strings.ToLower(sn) != sn {
			add("shortname", "The shortname format is invalid. Only a-z, 0-9 allowed.")
		}
		var n int
		if cust != nil {
			_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT COUNT(*) FROM cust WHERE shortname = ? AND id != ?", strings.ToLower(sn), cust.ID)
		} else {
			_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT COUNT(*) FROM cust WHERE shortname = ?", strings.ToLower(sn))
		}
		if n > 0 {
			add("shortname", "The shortname has already been taken.")
		}
	}
	if in.CorpWWW != "" && (len(in.CorpWWW) > 255 || !urlRe.MatchString(in.CorpWWW)) {
		add("corpwww", "The corpwww format is invalid.")
	}
	if in.DateJoin == "" {
		add("datejoin", "The datejoin field is required.")
	} else if _, err := db.ParseDate(in.DateJoin); err != nil {
		add("datejoin", "The datejoin is not a valid date.")
	}
	if in.DateLeave != "" {
		if _, err := db.ParseDate(in.DateLeave); err != nil {
			add("dateleave", "The dateleave is not a valid date.")
		}
	}
	if _, ok := models.CustStatusText[int(in.Status)]; !ok {
		add("status", "The selected status is invalid.")
	}
	if in.MD5Support != "" && !support.Contains(models.MD5SupportList, in.MD5Support) {
		add("MD5Support", "The selected m d5 support is invalid.")
	}
	if str(in.AbbreviatedName) == "" {
		add("abbreviatedName", "The abbreviated name field is required.")
	} else if len(in.AbbreviatedName) > 30 {
		add("abbreviatedName", "The abbreviated name may not be greater than 30 characters.")
	}
	// Other details do not apply to associates.
	if in.Type == models.CustTypeAssociate {
		return errs
	}
	if in.Autsys != 0 && in.Autsys < 1 {
		add("autsys", "The autsys must be at least 1.")
	}
	if in.MaxPrefixes < 0 {
		add("maxprefixes", "The maxprefixes must be at least 0.")
	}
	if in.MaxPrefixesV6 < 0 {
		add("maxprefixesv6", "The maxprefixesv6 must be at least 0.")
	}
	if in.PeeringEmail != "" && !emailRe.MatchString(in.PeeringEmail) {
		add("peeringemail", "The peeringemail must be a valid email address.")
	}
	for k, v := range map[string]string{"peeringmacro": in.PeeringMacro, "peeringmacrov6": in.PeeringMacroV6} {
		if v != "" && (len(v) > 255 || !peeringMacroRe.MatchString(v)) {
			add(k, "The "+k+" format is invalid.")
		}
	}
	if in.PeeringPolicy != "" && !support.Contains(models.PeeringPolicies, in.PeeringPolicy) {
		add("peeringpolicy", "The selected peeringpolicy is invalid.")
	}
	if in.Irrdb != 0 {
		if _, err := h.App.Store.Irrdb.IrrdbConfigByID(r.Context(), in.Irrdb); err != nil {
			add("irrdb", "The selected irrdb is invalid.")
		}
	}
	for k, v := range map[string]string{"nocphone": in.NocPhone, "noc24hphone": in.Noc24hPhone} {
		if len(v) > 25 || !isPhone(v) {
			add(k, "The "+k+" format is invalid. Allowed characters besides digits are: +, -, (, ), .")
		}
	}
	if in.NocEmail != "" && (len(in.NocEmail) > 255 || !emailRe.MatchString(in.NocEmail)) {
		add("nocemail", "The nocemail must be a valid email address.")
	}
	if in.NocHours != "" && !support.Contains(models.NocHoursList, in.NocHours) {
		add("nochours", "The selected nochours is invalid.")
	}
	if in.NocWWW != "" && (len(in.NocWWW) > 255 || !urlRe.MatchString(in.NocWWW)) {
		add("nocwww", "The nocwww format is invalid.")
	}
	if in.IsResold && in.Reseller != 0 {
		if _, err := h.App.Store.Customers.GetByID(r.Context(), in.Reseller); err != nil {
			add("reseller", "The selected reseller is invalid.")
		}
		if cust != nil && in.Reseller == cust.ID {
			add("reseller", "A customer cannot be its own reseller.")
		}
	} else if in.IsResold {
		add("reseller", "The reseller field is required.")
	}
	return errs
}

// applyCustomerForm copies the validated form onto the model.
func applyCustomerForm(in *customerForm, c *models.Customer, userID int64, resellerMode bool) error {
	c.Name = db.NullStringFrom(in.Name)
	c.Type = db.Int64From(in.Type)
	c.Shortname = db.NullStringFrom(in.Shortname)
	c.CorpWWW = db.StringOrNull(in.CorpWWW)
	c.AbbreviatedName = db.NullStringFrom(in.AbbreviatedName)
	c.Status = db.Int64From(in.Status)
	c.LastUpdatedBy = db.Int64From(userID)
	if in.MD5Support != "" {
		c.MD5Support = db.NullStringFrom(in.MD5Support)
	} else {
		c.MD5Support = db.NullString{}
	}
	if t, err := db.ParseDate(in.DateJoin); err == nil {
		c.DateJoin = db.Date{Time: t, Valid: true}
	} else {
		c.DateJoin = db.Date{}
	}
	c.DateLeave = db.Date{}
	if in.DateLeave != "" {
		if t, err := db.ParseDate(in.DateLeave); err == nil {
			c.DateLeave = db.Date{Time: t, Valid: true}
		}
	}
	if in.Type != models.CustTypeAssociate {
		if in.Autsys != 0 {
			c.Autsys = db.Int64From(in.Autsys)
		} else {
			c.Autsys = db.NullInt64{}
		}
		c.MaxPrefixes, c.MaxPrefixesV6 = db.Int64OrNull(in.MaxPrefixes), db.Int64OrNull(in.MaxPrefixesV6)
		c.PeeringEmail = db.StringOrNull(in.PeeringEmail)
		c.PeeringMacro, c.PeeringMacroV6 = db.StringOrNull(in.PeeringMacro), db.StringOrNull(in.PeeringMacroV6)
		c.PeeringPolicy = db.StringOrNull(in.PeeringPolicy)
		c.IrrdbID = db.Int64OrNull(in.Irrdb)
		c.NocPhone, c.Noc24hPhone, c.NocFax = db.StringOrNull(in.NocPhone), db.StringOrNull(in.Noc24hPhone), db.StringOrNull(in.NocFax)
		c.NocEmail, c.NocHours, c.NocWWW = db.StringOrNull(in.NocEmail), db.StringOrNull(in.NocHours), db.StringOrNull(in.NocWWW)
	}
	c.IsReseller = in.IsReseller
	c.ActivePeeringMatrix = db.NullBool{Bool: in.ActivePeeringMatrix, Valid: true}
	c.InManrs, c.InPeeringDB, c.PeeringDBOAuth = in.InManrs, in.InPeeringDB, in.PeeringDBOAuth
	if in.IsResold && resellerMode {
		c.Reseller = db.Int64From(in.Reseller)
	} else {
		c.Reseller = db.NullInt64{}
	}
	return nil
}

// UICustomerForm is GET /api/v4/ui/customers/form — option lists for the edit form.
func (h *Handler) UICustomerForm(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"types": models.CustTypesText, "statuses": models.CustStatusText, "md5": models.MD5SupportText, "md5_list": models.MD5SupportList,
		"nochours": models.NocHoursList, "peering_policies": models.PeeringPolicies, "countries": support.CountryNames, "country_codes": support.CountryCodes,
		"billing_frequencies": BillingFrequencies, "invoice_methods": InvoiceMethods, "reseller_mode": h.App.Config.IXP.Reseller.Enabled,
		"jurisdictions": []string{}, "dateformat": "Y-m-d",
	}
	irrdbs, _ := h.App.Store.Irrdb.IrrdbConfigs(r.Context())
	if irrdbs == nil {
		irrdbs = []models.IrrdbConfig{}
	}
	out["irrdbs"] = irrdbs
	resellers, _ := h.App.Store.Customers.Resellers(r.Context())
	if resellers == nil {
		resellers = []models.Customer{}
	}
	out["resellers"] = resellers
	var js []string
	_ = h.App.Store.DB().SelectContext(r.Context(), &js, "SELECT DISTINCT jurisdiction FROM company_registration_detail WHERE jurisdiction != ''")
	out["jurisdictions"] = js
	app.JSON(w, http.StatusOK, out, false)
}

// BillingFrequencies mirrors CompanyBillingDetail::$BILLING_FREQUENCIES.
var BillingFrequencies = map[string]string{"MONTHLY": "Monthly", "2MONTHLY": "Every 2 Months", "QUARTERLY": "Quarterly", "HALFYEARLY": "Half-Yearly", "ANNUALLY": "Annually", "NOBILLING": "No Billing"}

// InvoiceMethods mirrors CompanyBillingDetail::$INVOICE_METHODS.
var InvoiceMethods = map[string]string{"EMAIL": "Email", "POST": "Post"}

// UICustomerStore is POST /api/v4/ui/customers (create) and
// POST /api/v4/ui/customers/{id} (update).
func (h *Handler) UICustomerStore(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in customerForm
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	var cust *models.Customer
	if id := paramInt(r, "id"); id != 0 {
		c, err := h.App.Store.Customers.GetByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
		cust = c
	}
	errs := h.validateCustomerForm(r, &in, cust)
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	resellerMode := h.App.Config.IXP.Reseller.Enabled
	if cust == nil {
		// Create billing + registration detail rows first (as upstream does).
		bd := &models.CompanyBillingDetail{PurchaseOrderRequired: false}
		if err := h.App.Store.Customers.CreateBillingDetail(r.Context(), bd); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rd := &models.CompanyRegisteredDetail{RegisteredName: db.NullStringFrom(in.Name)}
		if err := h.App.Store.Customers.CreateRegisteredDetail(r.Context(), rd); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		c := &models.Customer{CompanyBillingDetailsID: db.Int64From(bd.ID), CompanyRegisteredDetailID: db.Int64From(rd.ID), Creator: db.NullStringFrom(strconv.FormatInt(u.ID, 10))}
		_ = applyCustomerForm(&in, c, u.ID, resellerMode)
		if in.DateJoin == "" {
			c.DateJoin = db.Date{Time: db.Now(), Valid: true}
		}
		if err := h.App.Store.Customers.Create(r.Context(), c); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "company_billing_detail", "CompanyBillingDetail", bd.ID)
		h.auditCreate(r, "company_registration_detail", "CompanyRegisteredDetail", rd.ID)
		h.auditCreate(r, "cust", "Customer", c.ID)
		h.App.Log.Info(fmt.Sprintf("Customer [%d|%s] created by %s", c.ID, c.Shortname.String, u.Username.String))
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Customer created.", "id": c.ID, "redirect": "/admin/customers/" + strconv.FormatInt(c.ID, 10) + "/billing"}, false)
		return
	}
	old := *cust
	before := h.rowAttrs(r.Context(), "cust", cust.ID)
	_ = applyCustomerForm(&in, cust, u.ID, resellerMode)
	// Preserve fields the form does not manage.
	cust.ID, cust.Creator, cust.CreatedAt, cust.UpdatedAt = old.ID, old.Creator, old.CreatedAt, old.UpdatedAt
	cust.CompanyBillingDetailsID, cust.CompanyRegisteredDetailID = old.CompanyBillingDetailsID, old.CompanyRegisteredDetailID
	if err := h.App.Store.Customers.Update(r.Context(), cust); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "cust", "Customer", cust.ID, before)
	// Keep the registered name in sync with the customer name (upstream observer).
	_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE company_registration_detail SET registeredName = ?, updated_at = ? WHERE id = ? AND (registeredName IS NULL OR registeredName = '')",
		cust.Name, db.Now(), cust.CompanyRegisteredDetailID)
	h.App.Log.Info(fmt.Sprintf("Customer [%d|%s] updated by %s", cust.ID, cust.Shortname.String, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Customer updated.", "id": cust.ID, "redirect": "/admin/customers/" + strconv.FormatInt(cust.ID, 10)}, false)
}

// billingForm is the BillingInformationRequest payload.
type billingForm struct {
	RegisteredName        string `json:"registeredName"`
	CompanyNumber         string `json:"companyNumber"`
	Jurisdiction          string `json:"jurisdiction"`
	Address1              string `json:"address1"`
	Address2              string `json:"address2"`
	Address3              string `json:"address3"`
	TownCity              string `json:"townCity"`
	Postcode              string `json:"postcode"`
	Country               string `json:"country"`
	Notes                 string `json:"notes"`
	BillingContactName    string `json:"billingContactName"`
	BillingFrequency      string `json:"billingFrequency"`
	BillingAddress1       string `json:"billingAddress1"`
	BillingAddress2       string `json:"billingAddress2"`
	BillingAddress3       string `json:"billingAddress3"`
	BillingTownCity       string `json:"billingTownCity"`
	BillingPostcode       string `json:"billingPostcode"`
	BillingCountry        string `json:"billingCountry"`
	BillingEmail          string `json:"billingEmail"`
	BillingTelephone      string `json:"billingTelephone"`
	InvoiceMethod         string `json:"invoiceMethod"`
	InvoiceEmail          string `json:"invoiceEmail"`
	VatRate               string `json:"vatRate"`
	VatNumber             string `json:"vatNumber"`
	PurchaseOrderNumber   string `json:"purchaseOrderNumber"`
	PurchaseOrderRequired bool   `json:"purchaseOrderRequired"`
	BillingNotes          string `json:"billingNotes"`
}

// UICustomerBilling is POST /api/v4/ui/customers/{id}/billing-registration
// (storeBillingAndRegDetails).
func (h *Handler) UICustomerBilling(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	cust, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in billingForm
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	errs := map[string][]string{}
	add := func(k, m string) { errs[k] = append(errs[k], m) }
	for k, v := range map[string]string{"registeredName": in.RegisteredName, "companyNumber": in.CompanyNumber, "jurisdiction": in.Jurisdiction, "address1": in.Address1,
		"address2": in.Address2, "address3": in.Address3, "townCity": in.TownCity, "postcode": in.Postcode, "country": in.Country,
		"billingContactName": in.BillingContactName, "billingAddress1": in.BillingAddress1, "billingAddress2": in.BillingAddress2, "billingAddress3": in.BillingAddress3,
		"billingTownCity": in.BillingTownCity, "billingPostcode": in.BillingPostcode, "billingCountry": in.BillingCountry, "invoiceEmail": in.InvoiceEmail, "vatRate": in.VatRate, "vatNumber": in.VatNumber} {
		if len(v) > 255 {
			add(k, "The "+strings.ReplaceAll(k, "_", " ")+" may not be greater than 255 characters.")
		}
	}
	if in.Country != "" && !support.IsCountryCode(in.Country) {
		add("country", "The country is invalid.")
	}
	if in.BillingFrequency != "" {
		if _, ok := BillingFrequencies[in.BillingFrequency]; !ok {
			add("billingFrequency", "The selected billing frequency is invalid.")
		}
	}
	if in.BillingCountry != "" && !support.IsCountryCode(in.BillingCountry) {
		add("billingCountry", "The selected billing country is invalid.")
	}
	if in.BillingEmail != "" && !emailRe.MatchString(in.BillingEmail) {
		add("billingEmail", "The billing email must be a valid email address.")
	}
	if len(in.BillingTelephone) > 25 || !isPhone(in.BillingTelephone) {
		add("billingTelephone", "The billing telephone format is invalid. Allowed characters besides digits are: +, -, (, ), .")
	}
	if in.InvoiceMethod != "" {
		if _, ok := InvoiceMethods[in.InvoiceMethod]; !ok {
			add("invoiceMethod", "The selected invoice method is invalid.")
		}
	}
	if len(in.PurchaseOrderNumber) > 50 {
		add("purchaseOrderNumber", "The purchase order number may not be greater than 50 characters.")
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	// Registration detail.
	if cust.CompanyRegisteredDetailID.Valid {
		rd, err := h.App.Store.Customers.RegisteredDetail(r.Context(), cust.CompanyRegisteredDetailID.Int64)
		if err == nil {
			rd.RegisteredName, rd.CompanyNumber, rd.Jurisdiction = db.StringOrNull(in.RegisteredName), db.StringOrNull(in.CompanyNumber), db.StringOrNull(in.Jurisdiction)
			rd.Address1, rd.Address2, rd.Address3 = db.StringOrNull(in.Address1), db.StringOrNull(in.Address2), db.StringOrNull(in.Address3)
			rd.TownCity, rd.Postcode, rd.Country, rd.Notes = db.StringOrNull(in.TownCity), db.StringOrNull(in.Postcode), db.StringOrNull(in.Country), db.StringOrNull(in.Notes)
			if err := h.updateRegisteredDetail(r, rd); err != nil {
				app.JSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	// Billing detail — not editable for resold customers in reseller mode.
	if cust.CompanyBillingDetailsID.Valid && !(cust.Reseller.Valid && h.App.Config.IXP.Reseller.Enabled) {
		bd, err := h.App.Store.Customers.BillingDetail(r.Context(), cust.CompanyBillingDetailsID.Int64)
		if err == nil {
			old := *bd
			bd.BillingContactName, bd.BillingFrequency = db.StringOrNull(in.BillingContactName), db.StringOrNull(in.BillingFrequency)
			bd.BillingAddress1, bd.BillingAddress2, bd.BillingAddress3 = db.StringOrNull(in.BillingAddress1), db.StringOrNull(in.BillingAddress2), db.StringOrNull(in.BillingAddress3)
			bd.BillingTownCity, bd.BillingPostcode, bd.BillingCountry = db.StringOrNull(in.BillingTownCity), db.StringOrNull(in.BillingPostcode), db.StringOrNull(in.BillingCountry)
			bd.BillingEmail, bd.BillingTelephone = db.StringOrNull(in.BillingEmail), db.StringOrNull(in.BillingTelephone)
			bd.PurchaseOrderRequired = in.PurchaseOrderRequired
			bd.PurchaseOrderNumber, bd.InvoiceMethod, bd.InvoiceEmail = db.StringOrNull(in.PurchaseOrderNumber), db.StringOrNull(in.InvoiceMethod), db.StringOrNull(in.InvoiceEmail)
			bd.VatRate, bd.VatNumber, bd.Notes = db.StringOrNull(in.VatRate), db.StringOrNull(in.VatNumber), db.StringOrNull(in.BillingNotes)
			if err := h.updateBillingDetail(r, bd); err != nil {
				app.JSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			h.App.Log.Info(fmt.Sprintf("Billing details for customer [%d] changed by %s", cust.ID, u.Username.String), "before", fmt.Sprintf("%+v", old.BillingAddress1), "after", bd.BillingAddress1)
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Billing and registration details updated.", "redirect": "/admin/customers/" + strconv.FormatInt(cust.ID, 10)}, false)
}

func (h *Handler) updateRegisteredDetail(r *http.Request, rd *models.CompanyRegisteredDetail) error {
	_, err := h.App.Store.DB().ExecContext(r.Context(), `UPDATE company_registration_detail SET registeredName=?, companyNumber=?, jurisdiction=?, address1=?, address2=?, address3=?,
		townCity=?, postcode=?, country=?, notes=?, updated_at=? WHERE id=?`, rd.RegisteredName, rd.CompanyNumber, rd.Jurisdiction, rd.Address1, rd.Address2, rd.Address3,
		rd.TownCity, rd.Postcode, rd.Country, rd.Notes, db.Now(), rd.ID)
	return err
}

func (h *Handler) updateBillingDetail(r *http.Request, bd *models.CompanyBillingDetail) error {
	_, err := h.App.Store.DB().ExecContext(r.Context(), `UPDATE company_billing_detail SET billingContactName=?, billingAddress1=?, billingAddress2=?, billingAddress3=?,
		billingTownCity=?, billingPostcode=?, billingCountry=?, billingEmail=?, billingTelephone=?, vatNumber=?, vatRate=?, purchaseOrderRequired=?, purchaseOrderNumber=?,
		invoiceMethod=?, invoiceEmail=?, billingFrequency=?, notes=?, updated_at=? WHERE id=?`, bd.BillingContactName, bd.BillingAddress1, bd.BillingAddress2, bd.BillingAddress3,
		bd.BillingTownCity, bd.BillingPostcode, bd.BillingCountry, bd.BillingEmail, bd.BillingTelephone, bd.VatNumber, bd.VatRate, bd.PurchaseOrderRequired, bd.PurchaseOrderNumber,
		bd.InvoiceMethod, bd.InvoiceEmail, bd.BillingFrequency, bd.Notes, db.Now(), bd.ID)
	return err
}
