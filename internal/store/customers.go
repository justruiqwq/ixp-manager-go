package store

import (
	"context"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// CustomerRepo handles `cust` and its scope logic.
type CustomerRepo struct {
	db         *sqlx.DB
	interfaces *InterfaceRepo
}

// GetByID loads a customer by primary key.
func (r *CustomerRepo) GetByID(ctx context.Context, id int64) (*models.Customer, error) {
	var c models.Customer
	if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.id = ?", id); err != nil {
		return nil, err
	}
	return &c, nil
}

// GetByASN loads a customer by ASN (first match).
func (r *CustomerRepo) GetByASN(ctx context.Context, asn int64) (*models.Customer, error) {
	var c models.Customer
	if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.autsys = ? ORDER BY c.id LIMIT 1", asn); err != nil {
		return nil, err
	}
	return &c, nil
}

// GetByShortname loads a customer by shortname.
func (r *CustomerRepo) GetByShortname(ctx context.Context, shortname string) (*models.Customer, error) {
	var c models.Customer
	if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.shortname = ? LIMIT 1", shortname); err != nil {
		return nil, err
	}
	return &c, nil
}

// ListAll returns every customer ordered by name.
func (r *CustomerRepo) ListAll(ctx context.Context) ([]models.Customer, error) {
	return scanCustomers(ctx, r.db, "SELECT "+customerCols+" FROM cust c ORDER BY c.name")
}

// Count returns the number of customers.
func (r *CustomerRepo) Count(ctx context.Context) (int, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM cust")
	return n, err
}

// CurrentActiveOptions mirrors Customer::currentActive().
type CurrentActiveOptions struct {
	Trafficking  bool
	ExternalOnly bool
	Connected    bool
}

// CurrentActive lists current + active customers with optional filters.
func (r *CustomerRepo) CurrentActive(ctx context.Context, opt CurrentActiveOptions) ([]models.Customer, error) {
	q := "SELECT " + customerCols + " FROM cust c WHERE " + models.CustScope(models.SQLCustCurrent, "c") + " AND " + models.CustScope(models.SQLCustActive, "c")
	if opt.Trafficking {
		q += " AND " + models.CustScope(models.SQLCustTrafficking, "c")
		if opt.Connected {
			q += " AND " + models.CustScope(models.SQLCustConnected, "c")
		}
	}
	if opt.ExternalOnly {
		q += " AND " + models.CustScope(models.SQLCustExternal, "c")
	}
	q += " ORDER BY c.name"
	return scanCustomers(ctx, r.db, q)
}

// TraffickingCurrent lists trafficking (type != associate) current customers.
func (r *CustomerRepo) TraffickingCurrent(ctx context.Context) ([]models.Customer, error) {
	return scanCustomers(ctx, r.db, "SELECT "+customerCols+" FROM cust c WHERE "+models.CustScope(models.SQLCustCurrent, "c")+" AND "+models.CustScope(models.SQLCustTrafficking, "c")+" ORDER BY c.name")
}

// SearchByNameOrASN mirrors customersViaNameOrASN(): ASN equality OR name
// LIKE, ordered by id.
func (r *CustomerRepo) SearchByNameOrASN(ctx context.Context, term string) ([]models.Customer, error) {
	return scanCustomers(ctx, r.db, "SELECT "+customerCols+" FROM cust c WHERE c.autsys = ? OR c.name LIKE ? ORDER BY c.id", term, "%"+term+"%")
}

// IsActiveOrNotDeleted reports whether the customer is active and not deleted
// (the auth middleware's check).
func (r *CustomerRepo) IsActiveOrNotDeleted(ctx context.Context, id int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM cust c WHERE c.id = ? AND c.status IN (1,2) AND (c.dateleave IS NULL OR c.dateleave >= ?)", id, time.Now().UTC().Format("2006-01-02"))
	return n > 0, err
}

// ---- Customer relationship queries ----

// RouteServerClient reports whether the customer has any VLI that is an
// enabled route server client on the protocol (0 = any).
func (r *CustomerRepo) RouteServerClient(ctx context.Context, custID int64, protocol int) (bool, error) {
	q := `SELECT COUNT(*) FROM cust c
		JOIN virtualinterface vi ON vi.custid = c.id
		JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		WHERE c.id = ? AND vli.rsclient = 1`
	args := []any{custID}
	if protocol != 0 {
		q += " AND vli.ipv" + protocolStr(protocol) + "enabled = 1"
	}
	var n int
	err := get(ctx, r.db, &n, q, args...)
	return n > 0, err
}

// IRRDBFiltered reports whether any VLI is an RS client with IRRDB filtering.
func (r *CustomerRepo) IRRDBFiltered(ctx context.Context, custID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM cust c JOIN virtualinterface vi ON vi.custid = c.id
		JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id WHERE c.id = ? AND vli.rsclient = 1 AND vli.irrdbfilter = 1`, custID)
	return n > 0, err
}

// FullyIRRDBFiltered reports whether every RS client VLI is IRRDB filtered.
func (r *CustomerRepo) FullyIRRDBFiltered(ctx context.Context, custID int64) (bool, error) {
	var total, filtered int
	if err := get(ctx, r.db, &total, `SELECT COUNT(*) FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id WHERE vi.custid = ? AND vli.rsclient = 1`, custID); err != nil {
		return false, err
	}
	if total == 0 {
		return false, nil
	}
	if err := get(ctx, r.db, &filtered, `SELECT COUNT(*) FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id WHERE vi.custid = ? AND vli.rsclient = 1 AND vli.irrdbfilter = 1`, custID); err != nil {
		return false, err
	}
	return filtered == total, nil
}

// IRRDBMoreSpecificsAllowed reports whether any filtered RS client VLI allows more specifics.
func (r *CustomerRepo) IRRDBMoreSpecificsAllowed(ctx context.Context, custID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		WHERE vi.custid = ? AND vli.rsclient = 1 AND vli.irrdbfilter = 1 AND vli.rsmorespecifics = 1`, custID)
	return n > 0, err
}

// IsAS112Client reports whether any VLI is an AS112 client.
func (r *CustomerRepo) IsAS112Client(ctx context.Context, custID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		WHERE vi.custid = ? AND vli.as112client = 1`, custID)
	return n > 0, err
}

// IsIPvXEnabled reports whether any VLI has the protocol enabled.
func (r *CustomerRepo) IsIPvXEnabled(ctx context.Context, custID int64, protocol int) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		WHERE vi.custid = ? AND vli.ipv`+protocolStr(protocol)+`enabled = 1`, custID)
	return n > 0, err
}

// HasInterfacesConnectedOrInQuarantine reports PI status 1 or 5 on any VI.
func (r *CustomerRepo) HasInterfacesConnectedOrInQuarantine(ctx context.Context, custID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM virtualinterface vi JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
		WHERE vi.custid = ? AND pi.status IN (1,5)`, custID)
	return n > 0, err
}

// AddressesForVlan lists the enabled protocol addresses of a customer on a VLAN.
func (r *CustomerRepo) AddressesForVlan(ctx context.Context, vlanID, custID int64, protocol int) ([]string, error) {
	tbl := models.AddressTable(protocol)
	col := models.AddressColumn(protocol)
	var out []string
	err := selectRows(ctx, r.db, &out, `SELECT `+tbl+`.address FROM cust c
		JOIN virtualinterface vi ON vi.custid = c.id
		JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		JOIN `+tbl+` ON vli.`+col+` = `+tbl+`.id
		WHERE vli.vlanid = ? AND vi.custid = ? AND vli.ipv`+protocolStr(protocol)+`enabled = 1`, vlanID, custID)
	return out, err
}

// PrivateVlanDetails returns [vlanid] => members for private VLANs the
// customer has VLIs on.
func (r *CustomerRepo) PrivateVlanDetails(ctx context.Context, custID int64) (map[int64][]models.Customer, error) {
	var rows []struct {
		VlanID int64 `db:"vlanid"`
		models.Customer
	}
	err := selectRows(ctx, r.db, &rows, `SELECT vli.vlanid, `+customerCols+` FROM vlaninterface vli
		JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id
		JOIN vlan v ON vli.vlanid = v.id
		JOIN virtualinterface vi2 ON vi2.custid = c.id
		JOIN cust c ON c.id = vi2.custid
		JOIN vlaninterface vli2 ON vli2.virtualinterfaceid = vi2.id AND vli2.vlanid = vli.vlanid
		WHERE vi.custid = ? AND v.private = 1 GROUP BY vli.vlanid, c.id`, custID)
	if err != nil {
		return nil, err
	}
	out := map[int64][]models.Customer{}
	for _, row := range rows {
		out[row.VlanID] = append(out[row.VlanID], row.Customer)
	}
	return out, nil
}

func protocolStr(p int) string {
	if p == models.ProtoIPv6 {
		return "6"
	}
	return "4"
}

// ConnectedCustomer is a customer with at least one connected PI, plus the
// eager-loaded relations the IXF export and router templates need.
type ConnectedCustomer struct {
	models.Customer
	Tags              []models.CustomerTag
	VirtualInterfaces []VirtualInterfaceFull
}

// MaxPrefixesFor returns the customer's global max prefixes for a protocol.
func (c *ConnectedCustomer) MaxPrefixesFor(proto int) int64 {
	if proto == models.ProtoIPv6 {
		return c.MaxPrefixesV6.Or(0)
	}
	return c.MaxPrefixes.Or(0)
}

// VIGraph is a VI plus the customer fields the provisioner needs.
type VIGraph struct {
	models.VirtualInterface
	AbbreviatedName string
	CustomerID      int64
}

// VIGraph loads a VI (with customer) and its PIs/VLIs.
func (r *CustomerRepo) VIGraph(ctx context.Context, viID int64) (*VIGraph, []PhysicalInterfaceFull, []VlanInterfaceFull, bool) {
	var vi models.VirtualInterface
	if err := get(ctx, r.db, &vi, "SELECT * FROM virtualinterface WHERE id = ?", viID); err != nil {
		return nil, nil, nil, false
	}
	g := &VIGraph{VirtualInterface: vi, CustomerID: vi.CustID.Int64}
	if vi.CustID.Valid {
		if c, err := r.GetByID(ctx, vi.CustID.Int64); err == nil {
			g.AbbreviatedName = c.AbbreviatedName.String
		}
	}
	pis, err := r.interfaces.PhysicalInterfacesFor(ctx, viID)
	if err != nil {
		return nil, nil, nil, false
	}
	vlis, err := r.interfaces.VlanInterfacesFor(ctx, viID)
	if err != nil {
		return nil, nil, nil, false
	}
	return g, pis, vlis, true
}

// VirtualInterfaceFull is a VI with its PIs (and switch ports / switches)
// and VLIs (and addresses / L2 addresses) fully loaded.
type VirtualInterfaceFull struct {
	models.VirtualInterface
	PhysicalInterfaces []PhysicalInterfaceFull
	VlanInterfaces     []VlanInterfaceFull
}

// PhysicalInterfaceFull is a PI with its switch port, switch, cabinet and
// location (relation fields on the embedded models.PhysicalInterface).
type PhysicalInterfaceFull struct {
	models.PhysicalInterface
	Switcher *models.Switcher
	Cabinet  *models.Cabinet
	Location *models.Location
}

// VlanInterfaceFull is a VLI with its VLAN, addresses and L2 addresses.
// The relation fields live on the embedded models.VlanInterface so that its
// helper methods (Address(), etc.) see them.
type VlanInterfaceFull struct {
	models.VlanInterface
	Layer2Addresses []models.Layer2Address
}

// GetConnected mirrors Customer::getConnected(): current, trafficking
// customers with ≥1 PI in connected state, with the full object graph.
func (r *CustomerRepo) GetConnected(ctx context.Context, externalOnly bool) ([]ConnectedCustomer, error) {
	q := `SELECT ` + customerCols + ` FROM cust c
		JOIN virtualinterface vi ON vi.custid = c.id
		JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
		WHERE ` + models.CustScope(models.SQLCustCurrent, "c") + ` AND ` + models.CustScope(models.SQLCustTrafficking, "c") + ` AND pi.status = 1`
	if externalOnly {
		q += " AND " + models.CustScope(models.SQLCustExternal, "c")
	}
	q += " GROUP BY c.id ORDER BY c.autsys"
	custs, err := scanCustomers(ctx, r.db, q)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectedCustomer, 0, len(custs))
	for _, c := range custs {
		cc := ConnectedCustomer{Customer: c}
		if cc.Tags, err = r.TagsFor(ctx, c.ID); err != nil {
			return nil, err
		}
		if cc.VirtualInterfaces, err = r.InterfacesFor(ctx, c.ID); err != nil {
			return nil, err
		}
		out = append(out, cc)
	}
	return out, nil
}

// TagsFor lists the customer's tags (pivot cust_to_cust_tag).
func (r *CustomerRepo) TagsFor(ctx context.Context, custID int64) ([]models.CustomerTag, error) {
	var out []models.CustomerTag
	err := selectRows(ctx, r.db, &out, `SELECT t.* FROM cust_tag t JOIN cust_to_cust_tag ct ON ct.customer_tag_id = t.id WHERE ct.customer_id = ?`, custID)
	return out, err
}

// InterfacesFor loads all VIs (with PIs/switches and VLIs/addresses) for a customer.
func (r *CustomerRepo) InterfacesFor(ctx context.Context, custID int64) ([]VirtualInterfaceFull, error) {
	var vis []models.VirtualInterface
	if err := selectRows(ctx, r.db, &vis, "SELECT * FROM virtualinterface WHERE custid = ? ORDER BY id", custID); err != nil {
		return nil, err
	}
	out := make([]VirtualInterfaceFull, 0, len(vis))
	for _, vi := range vis {
		vf := VirtualInterfaceFull{VirtualInterface: vi}
		pis, err := r.physicalInterfacesFor(ctx, vi.ID)
		if err != nil {
			return nil, err
		}
		vf.PhysicalInterfaces = pis
		vlis, err := r.interfaces.VlanInterfacesFor(ctx, vi.ID)
		if err != nil {
			return nil, err
		}
		vf.VlanInterfaces = vlis
		out = append(out, vf)
	}
	return out, nil
}

func (r *CustomerRepo) physicalInterfacesFor(ctx context.Context, viID int64) ([]PhysicalInterfaceFull, error) {
	var pis []models.PhysicalInterface
	if err := selectRows(ctx, r.db, &pis, "SELECT * FROM physicalinterface WHERE virtualinterfaceid = ? ORDER BY id", viID); err != nil {
		return nil, err
	}
	out := make([]PhysicalInterfaceFull, 0, len(pis))
	for _, pi := range pis {
		pf := PhysicalInterfaceFull{PhysicalInterface: pi}
		if pi.SwitchPortID.Valid {
			pf.PhysicalInterface.SwitchPort = nil
			if err := r.interfaces.hydratePI(ctx, &pf); err != nil {
				return nil, err
			}
		}
		out = append(out, pf)
	}
	return out, nil
}

// ResoldCustomers lists customers resold by the given customer.
func (r *CustomerRepo) ResoldCustomers(ctx context.Context, resellerID int64) ([]models.Customer, error) {
	return scanCustomers(ctx, r.db, "SELECT "+customerCols+" FROM cust c WHERE c.reseller = ? ORDER BY c.name", resellerID)
}

// Resellers lists customers flagged as resellers.
func (r *CustomerRepo) Resellers(ctx context.Context) ([]models.Customer, error) {
	return scanCustomers(ctx, r.db, "SELECT "+customerCols+" FROM cust c WHERE c.isReseller = 1 ORDER BY c.name")
}

// SwitchesInLocation lists the switches in a location the customer has PIs on.
func (r *CustomerRepo) SwitchesInLocation(ctx context.Context, custID, locationID int64) ([]models.Switcher, error) {
	var out []models.Switcher
	err := selectRows(ctx, r.db, &out, `SELECT s.* FROM cust c
		JOIN virtualinterface vi ON vi.custid = c.id
		JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
		JOIN switchport sp ON sp.id = pi.switchportid
		JOIN switch s ON s.id = sp.switchid
		JOIN cabinet cab ON cab.id = s.cabinetid
		WHERE cab.locationid = ? AND c.id = ? GROUP BY s.id ORDER BY s.name`, locationID, custID)
	return out, err
}

// UpdateInManrs / UpdateInPeeringDB helpers.
func (r *CustomerRepo) setFlagAll(ctx context.Context, col string, val bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE cust SET "+col+" = ?", val)
	return err
}

func (r *CustomerRepo) setFlag(ctx context.Context, id int64, col string, val bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE cust SET "+col+" = ? WHERE id = ?", val, id)
	return err
}

// UpdateMembershipFlags resets col to false for every customer and sets it
// to true for those whose ASN appears in asns. Returns (before, after,
// qualifying) counts like the PHP commands report.
func (r *CustomerRepo) UpdateMembershipFlags(ctx context.Context, col string, asns []int64) (before, after, qualifying int, err error) {
	asnSet := map[int64]bool{}
	for _, a := range asns {
		asnSet[a] = true
	}
	custs, err := r.TraffickingCurrent(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	qualifying = len(custs)
	for _, c := range custs {
		if c.InManrs && col == "in_manrs" || c.InPeeringDB && col == "in_peeringdb" {
			before++
		}
	}
	if err = r.setFlagAll(ctx, col, false); err != nil {
		return
	}
	for _, c := range custs {
		if c.Autsys.Valid && asnSet[c.Autsys.Int64] {
			if err = r.setFlag(ctx, c.ID, col, true); err != nil {
				return
			}
			after++
		}
	}
	return
}

// ---- Billing / registration ----

// BillingDetail loads company_billing_detail by id.
func (r *CustomerRepo) BillingDetail(ctx context.Context, id int64) (*models.CompanyBillingDetail, error) {
	var b models.CompanyBillingDetail
	if err := get(ctx, r.db, &b, "SELECT * FROM company_billing_detail WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &b, nil
}

// RegisteredDetail loads company_registration_detail by id.
func (r *CustomerRepo) RegisteredDetail(ctx context.Context, id int64) (*models.CompanyRegisteredDetail, error) {
	var b models.CompanyRegisteredDetail
	if err := get(ctx, r.db, &b, "SELECT * FROM company_registration_detail WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &b, nil
}

// CreateBillingDetail inserts a billing detail row.
func (r *CustomerRepo) CreateBillingDetail(ctx context.Context, b *models.CompanyBillingDetail) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO company_billing_detail (billingContactName, billingAddress1, billingAddress2, billingAddress3,
		billingTownCity, billingPostcode, billingCountry, billingEmail, billingTelephone, vatNumber, vatRate, purchaseOrderRequired, purchaseOrderNumber,
		invoiceMethod, invoiceEmail, billingFrequency, notes, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		b.BillingContactName, b.BillingAddress1, b.BillingAddress2, b.BillingAddress3, b.BillingTownCity, b.BillingPostcode, b.BillingCountry,
		b.BillingEmail, b.BillingTelephone, b.VatNumber, b.VatRate, b.PurchaseOrderRequired, b.PurchaseOrderNumber, b.InvoiceMethod,
		b.InvoiceEmail, b.BillingFrequency, b.Notes, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	b.ID = id
	return nil
}

// CreateRegisteredDetail inserts a registration detail row.
func (r *CustomerRepo) CreateRegisteredDetail(ctx context.Context, b *models.CompanyRegisteredDetail) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO company_registration_detail (registeredName, companyNumber, jurisdiction, address1, address2, address3,
		townCity, postcode, country, notes, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		b.RegisteredName, b.CompanyNumber, b.Jurisdiction, b.Address1, b.Address2, b.Address3, b.TownCity, b.Postcode, b.Country, b.Notes, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	b.ID = id
	return nil
}

// Create inserts a customer.
func (r *CustomerRepo) Create(ctx context.Context, c *models.Customer) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO cust (name, type, shortname, autsys, maxprefixes, maxprefixesv6, peeringemail, nocphone, noc24hphone,
		nocfax, nocemail, nochours, nocwww, irrdb, peeringmacro, peeringpolicy, corpwww, datejoin, dateleave, status, activepeeringmatrix,
		lastupdatedby, creator, company_registered_detail_id, company_billing_details_id, peeringmacrov6, abbreviatedName, MD5Support, reseller,
		isReseller, in_manrs, in_peeringdb, peeringdb_oauth, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.Name, c.Type, strings.ToLower(c.Shortname.String), c.Autsys, c.MaxPrefixes, c.MaxPrefixesV6, c.PeeringEmail, c.NocPhone, c.Noc24hPhone,
		c.NocFax, c.NocEmail, c.NocHours, c.NocWWW, c.IrrdbID, c.PeeringMacro, c.PeeringPolicy, c.CorpWWW, c.DateJoin, c.DateLeave, c.Status, c.ActivePeeringMatrix,
		c.LastUpdatedBy, c.Creator, c.CompanyRegisteredDetailID, c.CompanyBillingDetailsID, c.PeeringMacroV6, c.AbbreviatedName, c.MD5Support, c.Reseller,
		c.IsReseller, c.InManrs, c.InPeeringDB, c.PeeringDBOAuth, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.ID = id
	c.CreatedAt = db.NullTime{Time: now, Valid: true}
	return nil
}

// Update persists all editable customer fields.
func (r *CustomerRepo) Update(ctx context.Context, c *models.Customer) error {
	_, err := r.db.ExecContext(ctx, `UPDATE cust SET name=?, type=?, shortname=?, autsys=?, maxprefixes=?, maxprefixesv6=?, peeringemail=?, nocphone=?,
		noc24hphone=?, nocfax=?, nocemail=?, nochours=?, nocwww=?, irrdb=?, peeringmacro=?, peeringpolicy=?, corpwww=?, datejoin=?, dateleave=?,
		status=?, activepeeringmatrix=?, lastupdatedby=?, company_registered_detail_id=?, company_billing_details_id=?, peeringmacrov6=?,
		abbreviatedName=?, MD5Support=?, reseller=?, isReseller=?, updated_at=? WHERE id=?`,
		c.Name, c.Type, strings.ToLower(c.Shortname.String), c.Autsys, c.MaxPrefixes, c.MaxPrefixesV6, c.PeeringEmail, c.NocPhone,
		c.Noc24hPhone, c.NocFax, c.NocEmail, c.NocHours, c.NocWWW, c.IrrdbID, c.PeeringMacro, c.PeeringPolicy, c.CorpWWW, c.DateJoin, c.DateLeave,
		c.Status, c.ActivePeeringMatrix, c.LastUpdatedBy, c.CompanyRegisteredDetailID, c.CompanyBillingDetailsID, c.PeeringMacroV6,
		c.AbbreviatedName, c.MD5Support, c.Reseller, c.IsReseller, db.Now(), c.ID)
	return err
}

// Delete removes a customer row.
func (r *CustomerRepo) Delete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM cust WHERE id = ?", id)
	return err
}

// ResellerOf returns the reseller customer id of a customer (0 when none).
func (r *CustomerRepo) ResellerOf(ctx context.Context, custID int64) (int64, error) {
	var res *int64
	if err := r.db.GetContext(ctx, &res, "SELECT reseller FROM cust WHERE id = ?", custID); err != nil {
		return 0, err
	}
	if res == nil {
		return 0, nil
	}
	return *res, nil
}
