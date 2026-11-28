package store

import (
	"context"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// ---------------------------------------------------------------------------
// IRRDB
// ---------------------------------------------------------------------------

// IrrdbRepo handles irrdbconfig, irrdb_asn, irrdb_prefix, irrdb_update_logs.
type IrrdbRepo struct {
	db *sqlx.DB
}

// IrrdbConfigByID loads an IRRDB config.
func (r *IrrdbRepo) IrrdbConfigByID(ctx context.Context, id int64) (*models.IrrdbConfig, error) {
	var c models.IrrdbConfig
	if err := get(ctx, r.db, &c, "SELECT * FROM irrdbconfig WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &c, nil
}

// IrrdbConfigs lists all IRRDB configs.
func (r *IrrdbRepo) IrrdbConfigs(ctx context.Context) ([]models.IrrdbConfig, error) {
	var out []models.IrrdbConfig
	err := selectRows(ctx, r.db, &out, "SELECT * FROM irrdbconfig ORDER BY id")
	return out, err
}

// CreateIrrdbConfig inserts a config (host defaults to whois.radb.net).
func (r *IrrdbRepo) CreateIrrdbConfig(ctx context.Context, c *models.IrrdbConfig) error {
	if !c.Host.Valid || c.Host.String == "" {
		c.Host = db.NullStringFrom("whois.radb.net")
	}
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO irrdbconfig (host, source, notes, created_at, updated_at) VALUES (?,?,?,?,?)", c.Host, c.Source, c.Notes, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.ID = id
	return nil
}

// UpdateIrrdbConfig persists a config.
func (r *IrrdbRepo) UpdateIrrdbConfig(ctx context.Context, c *models.IrrdbConfig) error {
	_, err := r.db.ExecContext(ctx, "UPDATE irrdbconfig SET host=?, source=?, notes=?, updated_at=? WHERE id=?", c.Host, c.Source, c.Notes, db.Now(), c.ID)
	return err
}

// DeleteIrrdbConfig removes a config.
func (r *IrrdbRepo) DeleteIrrdbConfig(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM irrdbconfig WHERE id = ?", id)
	return err
}

// ForCustomerAndProtocol mirrors IrrdbAggregator::forCustomerAndProtocol.
// typ is "asn" or "prefix". Returns the sorted values.
func (r *IrrdbRepo) ForCustomerAndProtocol(ctx context.Context, custID int64, protocol int, typ string) ([]string, error) {
	tbl, col := "irrdb_prefix", "prefix"
	if typ == "asn" {
		tbl, col = "irrdb_asn", "asn"
	}
	var out []string
	order := col + " ASC, id ASC"
	if typ == "prefix" {
		// Numeric IP order like IrrdbAggregator::forCustomerAndProtocol.
		aton := "INET_ATON(" + col + ")"
		if protocol == models.ProtoIPv6 {
			aton = "INET6_ATON(" + col + ")"
		}
		order = aton + " ASC, id ASC"
	}
	err := selectRows(ctx, r.db, &out, "SELECT CAST("+col+" AS CHAR) FROM "+tbl+" WHERE customer_id = ? AND protocol = ? ORDER BY "+order, custID, protocol)
	return out, err
}

// ASNsForCustomer lists the customer's IRRDB ASNs for a protocol.
func (r *IrrdbRepo) ASNsForCustomer(ctx context.Context, custID int64, protocol int) ([]int64, error) {
	var out []int64
	err := selectRows(ctx, r.db, &out, "SELECT asn FROM irrdb_asn WHERE customer_id = ? AND protocol = ? ORDER BY asn ASC, id ASC", custID, protocol)
	return out, err
}

// PrefixesForCustomer lists the customer's IRRDB prefixes for a protocol.
func (r *IrrdbRepo) PrefixesForCustomer(ctx context.Context, custID int64, protocol int) ([]models.IrrdbPrefix, error) {
	var out []models.IrrdbPrefix
	err := selectRows(ctx, r.db, &out, "SELECT * FROM irrdb_prefix WHERE customer_id = ? AND protocol = ? ORDER BY prefix", custID, protocol)
	return out, err
}

// DeleteForCustomer wipes a customer's entries of a type/protocol.
func (r *IrrdbRepo) DeleteForCustomer(ctx context.Context, custID int64, protocol int, typ string) error {
	tbl := "irrdb_prefix"
	if typ == "asn" {
		tbl = "irrdb_asn"
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM "+tbl+" WHERE customer_id = ? AND protocol = ?", custID, protocol)
	return err
}

// DiffResult reports the set difference between IRRDB and the database.
type DiffResult struct {
	Stale []string
	New   []string
}

// ApplySet inserts new entries, deletes stale ones and touches last_seen
// for the remainder, in one transaction. Values are strings (ASNs or
// prefixes). Returns whether the DB was updated.
func (r *IrrdbRepo) ApplySet(ctx context.Context, custID int64, protocol int, typ string, fromIRRDB []string) (DiffResult, bool, error) {
	tbl, col := "irrdb_prefix", "prefix"
	if typ == "asn" {
		tbl, col = "irrdb_asn", "asn"
	}
	fromDB, err := r.ForCustomerAndProtocol(ctx, custID, protocol, typ)
	if err != nil {
		return DiffResult{}, false, err
	}
	dbSet := map[string]bool{}
	for _, v := range fromDB {
		dbSet[v] = true
	}
	irrSet := map[string]bool{}
	for _, v := range fromIRRDB {
		irrSet[v] = true
	}
	var res DiffResult
	for _, v := range fromDB {
		if !irrSet[v] {
			res.Stale = append(res.Stale, v)
		}
	}
	for _, v := range fromIRRDB {
		if !dbSet[v] {
			res.New = append(res.New, v)
		}
	}
	if len(res.New) == 0 && len(res.Stale) == 0 {
		// Nothing to add/remove but refresh last_seen.
		_, err = r.db.ExecContext(ctx, "UPDATE "+tbl+" SET last_seen = ?, updated_at = ? WHERE customer_id = ? AND protocol = ?", db.Now(), db.Now(), custID, protocol)
		return res, false, err
	}
	now := db.Now()
	for _, v := range res.Stale {
		if _, err = r.db.ExecContext(ctx, "DELETE FROM "+tbl+" WHERE customer_id = ? AND protocol = ? AND "+col+" = ?", custID, protocol, v); err != nil {
			return res, false, err
		}
	}
	for _, v := range res.New {
		if _, err = r.db.ExecContext(ctx, "INSERT INTO "+tbl+" (customer_id, "+col+", protocol, first_seen, last_seen, created_at, updated_at) VALUES (?,?,?,?,?,?,?)", custID, v, protocol, now, now, now, now); err != nil {
			return res, false, err
		}
	}
	_, err = r.db.ExecContext(ctx, "UPDATE "+tbl+" SET last_seen = ?, updated_at = ? WHERE customer_id = ? AND protocol = ?", now, now, custID, protocol)
	return res, err == nil, err
}

// UpdateLog records the update timestamp for a type/protocol.
func (r *IrrdbRepo) UpdateLog(ctx context.Context, custID int64, typ string, protocol int) error {
	col := "prefix_v4"
	if typ == "asn" {
		col = "asn_v4"
	}
	if protocol == models.ProtoIPv6 {
		col = strings.Replace(col, "v4", "v6", 1)
	}
	now := db.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO irrdb_update_logs (cust_id, `+col+`, created_at, updated_at) VALUES (?,?,?,?)
		ON DUPLICATE KEY UPDATE `+col+` = VALUES(`+col+`), updated_at = VALUES(updated_at)`, custID, now, now, now)
	return err
}

// UpdateLogFor loads the update log of a customer.
func (r *IrrdbRepo) UpdateLogFor(ctx context.Context, custID int64) (*models.IrrdbUpdateLog, error) {
	var l models.IrrdbUpdateLog
	if err := get(ctx, r.db, &l, "SELECT * FROM irrdb_update_logs WHERE cust_id = ?", custID); err != nil {
		return nil, err
	}
	return &l, nil
}

// ---------------------------------------------------------------------------
// Patch panels
// ---------------------------------------------------------------------------

// PatchPanelRepo handles patch_panel*, using InterfaceRepo for switch ports.
type PatchPanelRepo struct {
	db *sqlx.DB
}

// PanelByID loads a patch panel with cabinet.
func (r *PatchPanelRepo) PanelByID(ctx context.Context, id int64) (*models.PatchPanel, error) {
	var p models.PatchPanel
	if err := get(ctx, r.db, &p, "SELECT * FROM patch_panel WHERE id = ?", id); err != nil {
		return nil, err
	}
	if p.CabinetID.Valid {
		var c models.Cabinet
		if err := get(ctx, r.db, &c, "SELECT * FROM cabinet WHERE id = ?", p.CabinetID.Int64); err == nil {
			if c.LocationID.Valid {
				var l models.Location
				if err := get(ctx, r.db, &l, "SELECT * FROM location WHERE id = ?", c.LocationID.Int64); err == nil {
					c.Location = &l
				}
			}
			p.Cabinet = &c
		}
	}
	return &p, nil
}

// PanelsActive lists active panels.
func (r *PatchPanelRepo) PanelsActive(ctx context.Context) ([]models.PatchPanel, error) {
	var out []models.PatchPanel
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel WHERE active = 1 ORDER BY name")
	return out, err
}

// PanelsAll lists all panels.
func (r *PatchPanelRepo) PanelsAll(ctx context.Context) ([]models.PatchPanel, error) {
	var out []models.PatchPanel
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel ORDER BY name")
	return out, err
}

// PortByID loads a patch panel port.
func (r *PatchPanelRepo) PortByID(ctx context.Context, id int64) (*models.PatchPanelPort, error) {
	var p models.PatchPanelPort
	if err := get(ctx, r.db, &p, "SELECT * FROM patch_panel_port WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &p, nil
}

// PortFull loads a port with panel, switch port (+PI) and customer.
func (r *PatchPanelRepo) PortFull(ctx context.Context, id int64) (*models.PatchPanelPort, error) {
	p, err := r.PortByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.PatchPanelID.Valid {
		p.PatchPanel, _ = r.PanelByID(ctx, p.PatchPanelID.Int64)
	}
	if p.CustomerID.Valid {
		var c models.Customer
		if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.id = ?", p.CustomerID.Int64); err == nil {
			p.Customer = &c
		}
	}
	if p.SwitchPortID.Valid {
		var sp models.SwitchPort
		if err := get(ctx, r.db, &sp, "SELECT * FROM switchport WHERE id = ?", p.SwitchPortID.Int64); err == nil {
			p.SwitchPort = &sp
			var pi models.PhysicalInterface
			if err := get(ctx, r.db, &pi, "SELECT * FROM physicalinterface WHERE switchportid = ? LIMIT 1", sp.ID); err == nil {
				sp.PhysicalInterface = &pi
			}
		}
	}
	if p.DuplexMasterID.Valid {
		p.DuplexMaster, _ = r.PortByID(ctx, p.DuplexMasterID.Int64)
	}
	return p, nil
}

// PortFiles lists files attached to a port.
func (r *PatchPanelRepo) PortFiles(ctx context.Context, portID int64) ([]models.PatchPanelPortFile, error) {
	var out []models.PatchPanelPortFile
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port_file WHERE patch_panel_port_id = ? ORDER BY id", portID)
	return out, err
}

// AvailablePort is a free port option for allocation.
type AvailablePort struct {
	ID             int64         `db:"id" json:"id"`
	Number         int64         `db:"number" json:"number"`
	PatchPanelID   int64         `db:"patch_panel_id" json:"patch_panel_id"`
	DuplexMasterID db.NullInt64  `db:"duplex_master_id" json:"duplex_master_id"`
	Name           db.NullString `db:"name" json:"name"`
}

// AvailablePorts mirrors PatchPanelPortAggregator::getAvailablePorts().
func (r *PatchPanelRepo) AvailablePorts(ctx context.Context, panelID int64, excludeIDs []int64, includeSlave int64, excludeDuplex bool) ([]AvailablePort, error) {
	q := `SELECT ppp.id, ppp.number, ppp.patch_panel_id, ppp.duplex_master_id, GROUP_CONCAT(pp.port_prefix, ppp.number) AS name
		FROM patch_panel_port ppp JOIN patch_panel pp ON ppp.patch_panel_id = pp.id
		WHERE ppp.patch_panel_id = ? AND ppp.state IN (1,8)`
	args := []any{panelID}
	if excludeDuplex {
		q += " AND ppp.duplex_master_id IS NULL"
	}
	if includeSlave != 0 {
		q += " AND (ppp.duplex_master_id IS NULL OR ppp.duplex_master_id = ?)"
		args = append(args, includeSlave)
	}
	if len(excludeIDs) > 0 {
		q += " AND ppp.id NOT IN (" + placeholders(len(excludeIDs)) + ")"
		args = append(args, intArgs(excludeIDs)...)
	}
	q += " GROUP BY ppp.id ORDER BY ppp.number"
	var out []AvailablePort
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// PortsForPanel lists ports of a panel.
func (r *PatchPanelRepo) PortsForPanel(ctx context.Context, panelID int64) ([]models.PatchPanelPort, error) {
	var out []models.PatchPanelPort
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port WHERE patch_panel_id = ? ORDER BY number", panelID)
	return out, err
}

// CreatePort inserts a patch panel port.
func (r *PatchPanelRepo) CreatePort(ctx context.Context, p *models.PatchPanelPort) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO patch_panel_port (switch_port_id, patch_panel_id, customer_id, state, notes, assigned_at, connected_at,
		cease_requested_at, ceased_at, last_state_change, internal_use, chargeable, duplex_master_id, number, colo_circuit_ref, ticket_ref,
		private_notes, owned_by, loa_code, description, colo_billing_ref, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.SwitchPortID, p.PatchPanelID, p.CustomerID, p.State, p.Notes, p.AssignedAt, p.ConnectedAt, p.CeaseRequestedAt, p.CeasedAt,
		p.LastStateChange, p.InternalUse, p.Chargeable, p.DuplexMasterID, p.Number, p.ColoCircuitRef, p.TicketRef, p.PrivateNotes,
		p.OwnedBy, p.LoaCode, p.Description, p.ColoBillingRef, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	p.ID = id
	return nil
}

// UpdatePort persists a patch panel port.
func (r *PatchPanelRepo) UpdatePort(ctx context.Context, p *models.PatchPanelPort) error {
	_, err := r.db.ExecContext(ctx, `UPDATE patch_panel_port SET switch_port_id=?, patch_panel_id=?, customer_id=?, state=?, notes=?, assigned_at=?,
		connected_at=?, cease_requested_at=?, ceased_at=?, last_state_change=?, internal_use=?, chargeable=?, duplex_master_id=?, number=?,
		colo_circuit_ref=?, ticket_ref=?, private_notes=?, owned_by=?, loa_code=?, description=?, colo_billing_ref=?, updated_at=? WHERE id=?`,
		p.SwitchPortID, p.PatchPanelID, p.CustomerID, p.State, p.Notes, p.AssignedAt, p.ConnectedAt, p.CeaseRequestedAt, p.CeasedAt,
		p.LastStateChange, p.InternalUse, p.Chargeable, p.DuplexMasterID, p.Number, p.ColoCircuitRef, p.TicketRef, p.PrivateNotes,
		p.OwnedBy, p.LoaCode, p.Description, p.ColoBillingRef, db.Now(), p.ID)
	return err
}

// DeletePort removes a port.
func (r *PatchPanelRepo) DeletePort(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel_port WHERE id = ?", id)
	return err
}

// CreatePanel inserts a patch panel.
func (r *PatchPanelRepo) CreatePanel(ctx context.Context, p *models.PatchPanel) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO patch_panel (cabinet_id, name, colo_reference, cable_type, connector_type, installation_date, port_prefix,
		active, colo_pp_type, chargeable, location_notes, u_position, mounted_at, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.CabinetID, p.Name, p.ColoReference, p.CableType, p.ConnectorType, p.InstallationDate, p.PortPrefix, p.Active, p.ColoPPType,
		p.Chargeable, p.LocationNotes, p.UPosition, p.MountedAt, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	p.ID = id
	return nil
}

// UpdatePanel persists a patch panel.
func (r *PatchPanelRepo) UpdatePanel(ctx context.Context, p *models.PatchPanel) error {
	_, err := r.db.ExecContext(ctx, `UPDATE patch_panel SET cabinet_id=?, name=?, colo_reference=?, cable_type=?, connector_type=?, installation_date=?,
		port_prefix=?, active=?, colo_pp_type=?, chargeable=?, location_notes=?, u_position=?, mounted_at=?, updated_at=? WHERE id=?`,
		p.CabinetID, p.Name, p.ColoReference, p.CableType, p.ConnectorType, p.InstallationDate, p.PortPrefix, p.Active, p.ColoPPType,
		p.Chargeable, p.LocationNotes, p.UPosition, p.MountedAt, db.Now(), p.ID)
	return err
}

// SetUnusedPortsState sets the state of all unallocated ports on a panel.
func (r *PatchPanelRepo) SetUnusedPortsState(ctx context.Context, panelID int64, state int) (int64, error) {
	res, err := r.db.ExecContext(ctx, "UPDATE patch_panel_port SET state = ?, last_state_change = ?, updated_at = ? WHERE patch_panel_id = ? AND customer_id IS NULL AND switch_port_id IS NULL", state, db.Now(), db.Now(), panelID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PairUnusedPortsAsDuplex pairs odd/even unallocated ports.
func (r *PatchPanelRepo) PairUnusedPortsAsDuplex(ctx context.Context, panelID int64) (int64, error) {
	_, err := r.db.ExecContext(ctx, `UPDATE patch_panel_port slave JOIN patch_panel_port master ON master.patch_panel_id = slave.patch_panel_id
		AND master.number = slave.number - 1 AND master.number % 2 = 1
		SET slave.duplex_master_id = master.id, slave.updated_at = ?
		WHERE slave.patch_panel_id = ? AND slave.duplex_master_id IS NULL AND master.duplex_master_id IS NULL
		AND slave.customer_id IS NULL AND slave.switch_port_id IS NULL AND master.customer_id IS NULL AND master.switch_port_id IS NULL`, db.Now(), panelID)
	if err != nil {
		return 0, err
	}
	var n int64
	_ = get(ctx, r.db, &n, "SELECT COUNT(*) FROM patch_panel_port WHERE patch_panel_id = ? AND duplex_master_id IS NOT NULL", panelID)
	return n, nil
}

// SetUnusedPortsAsSimplex clears duplex pairing on unallocated ports.
func (r *PatchPanelRepo) SetUnusedPortsAsSimplex(ctx context.Context, panelID int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, "UPDATE patch_panel_port SET duplex_master_id = NULL, updated_at = ? WHERE patch_panel_id = ? AND duplex_master_id IS NOT NULL AND customer_id IS NULL AND switch_port_id IS NULL", db.Now(), panelID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// CreatePortFile inserts a port file record.
func (r *PatchPanelRepo) CreatePortFile(ctx context.Context, f *models.PatchPanelPortFile) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO patch_panel_port_file (patch_panel_port_id, name, type, uploaded_at, uploaded_by, size, is_private, storage_location, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)",
		f.PatchPanelPortID, f.Name, f.Type, now, f.UploadedBy, f.Size, f.IsPrivate, f.StorageLocation, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	f.ID = id
	return nil
}

// PortFileByID loads a port file.
func (r *PatchPanelRepo) PortFileByID(ctx context.Context, id int64) (*models.PatchPanelPortFile, error) {
	var f models.PatchPanelPortFile
	if err := get(ctx, r.db, &f, "SELECT * FROM patch_panel_port_file WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &f, nil
}

// DeletePortFile removes a port file record.
func (r *PatchPanelRepo) DeletePortFile(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel_port_file WHERE id = ?", id)
	return err
}

// TogglePortFilePrivacy flips is_private.
func (r *PatchPanelRepo) TogglePortFilePrivacy(ctx context.Context, id int64) (bool, error) {
	if _, err := r.db.ExecContext(ctx, "UPDATE patch_panel_port_file SET is_private = NOT is_private, updated_at = ? WHERE id = ?", db.Now(), id); err != nil {
		return false, err
	}
	var f models.PatchPanelPortFile
	if err := get(ctx, r.db, &f, "SELECT * FROM patch_panel_port_file WHERE id = ?", id); err != nil {
		return false, err
	}
	return f.IsPrivate, nil
}

// FileStorageLocationExists reports whether a storage location is referenced.
func (r *PatchPanelRepo) FileStorageLocationExists(ctx context.Context, loc string) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT (SELECT COUNT(*) FROM patch_panel_port_file WHERE storage_location = ?) + (SELECT COUNT(*) FROM patch_panel_port_history_file WHERE storage_location = ?)", loc, loc)
	return n > 0, err
}

// HistoriesForPort lists a port's history rows.
func (r *PatchPanelRepo) HistoriesForPort(ctx context.Context, portID int64) ([]models.PatchPanelPortHistory, error) {
	var out []models.PatchPanelPortHistory
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port_history WHERE patch_panel_port_id = ? ORDER BY id DESC", portID)
	return out, err
}

// CreateHistory archives a port into history.
func (r *PatchPanelRepo) CreateHistory(ctx context.Context, h *models.PatchPanelPortHistory) error {
	now := db.Now()
	if !h.CeasedAt.Valid {
		h.CeasedAt = db.Date{Time: now, Valid: true}
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO patch_panel_port_history (patch_panel_port_id, state, notes, assigned_at, connected_at, cease_requested_at,
		ceased_at, internal_use, chargeable, customer, switchport, duplex_master_id, number, colo_circuit_ref, ticket_ref, private_notes, owned_by,
		description, colo_billing_ref, cust_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.PatchPanelPortID, h.State, h.Notes, h.AssignedAt, h.ConnectedAt, h.CeaseRequestedAt, h.CeasedAt, h.InternalUse, h.Chargeable,
		h.Customer, h.Switchport, h.DuplexMasterID, h.Number, h.ColoCircuitRef, h.TicketRef, h.PrivateNotes, h.OwnedBy, h.Description,
		h.ColoBillingRef, h.CustID, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	h.ID = id
	return nil
}

// ---------------------------------------------------------------------------
// Traffic / ASN
// ---------------------------------------------------------------------------

// TrafficRepo handles traffic_daily*, p2p_daily_stats and asns.
type TrafficRepo struct {
	db *sqlx.DB
}

// TrafficDailyForDay lists traffic_daily rows for a day & category joined to cust.
type TrafficDailyRow struct {
	Traffic  models.TrafficDaily
	Customer models.Customer
}

// TrafficDailyForDay mirrors TrafficDaily::loadTraffic().
func (r *TrafficRepo) TrafficDailyForDay(ctx context.Context, day time.Time, category string) ([]TrafficDailyRow, error) {
	// sqlx cannot scan two embedded structs from one row with overlapping
	// column names (id etc.), so select explicitly.
	var td []models.TrafficDaily
	if err := selectRows(ctx, r.db, &td, "SELECT td.* FROM traffic_daily td LEFT JOIN cust c ON c.id = td.cust_id WHERE td.day = ? AND td.category = ?", day.UTC().Format("2006-01-02"), category); err != nil {
		return nil, err
	}
	out := make([]TrafficDailyRow, 0, len(td))
	for _, t := range td {
		var c models.Customer
		if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.id = ?", t.CustID); err != nil {
			return nil, err
		}
		out = append(out, TrafficDailyRow{Traffic: t, Customer: c})
	}
	return out, nil
}

// TrafficDailyByCustomer returns recent same-weekday samples for the stddev report.
func (r *TrafficRepo) TrafficDailySameWeekday(ctx context.Context, custID int64, day time.Time, limit int) ([]models.TrafficDaily, error) {
	var out []models.TrafficDaily
	err := selectRows(ctx, r.db, &out, `SELECT * FROM traffic_daily WHERE cust_id = ? AND category = 'bits' AND day <= ?
		AND DATE_FORMAT(day,'%w') = DATE_FORMAT(?,'%w') ORDER BY day DESC LIMIT ?`, custID, day.UTC().Format("2006-01-02"), day.UTC().Format("2006-01-02"), limit)
	return out, err
}

// DeleteTrafficDailyForDay clears a day's customer stats.
func (r *TrafficRepo) DeleteTrafficDailyForDay(ctx context.Context, day time.Time) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily WHERE day = ?", day.UTC().Format("2006-01-02"))
	return err
}

// DeleteTrafficDailyPhysIntForDay clears a day's PI stats.
func (r *TrafficRepo) DeleteTrafficDailyPhysIntForDay(ctx context.Context, day time.Time) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily_phys_ints WHERE day = ?", day.UTC().Format("2006-01-02"))
	return err
}

// ReplaceTrafficDaily deletes any existing (cust,day,category) row then inserts.
func (r *TrafficRepo) ReplaceTrafficDaily(ctx context.Context, t *models.TrafficDaily) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily WHERE cust_id = ? AND day = ? AND category = ?", t.CustID, t.Day, t.Category); err != nil {
		return err
	}
	cols := []string{"day", "week", "month", "year"}
	q := "INSERT INTO traffic_daily (cust_id, day, category"
	vals := "?,?,?"
	args := []any{t.CustID, t.Day, t.Category}
	for _, c := range cols {
		for _, m := range []string{"avg_in", "avg_out", "max_in", "max_out", "tot_in", "tot_out"} {
			q += ", " + c + "_" + m
			vals += ",?"
			args = append(args, trafficField(t, c, m))
		}
	}
	now := db.Now()
	q += ", created_at, updated_at) VALUES (" + vals + ",?,?)"
	args = append(args, now, now)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	t.ID = id
	return nil
}

// ReplaceTrafficDailyPhysInt deletes any existing (pi,day,category) row then inserts.
func (r *TrafficRepo) ReplaceTrafficDailyPhysInt(ctx context.Context, t *models.TrafficDailyPhysInt) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily_phys_ints WHERE physicalinterface_id = ? AND day = ? AND category = ?", t.PhysicalInterfaceID, t.Day, t.Category); err != nil {
		return err
	}
	cols := []string{"day", "week", "month", "year"}
	q := "INSERT INTO traffic_daily_phys_ints (physicalinterface_id, day, category"
	vals := "?,?,?"
	args := []any{t.PhysicalInterfaceID, t.Day, t.Category}
	for _, c := range cols {
		for _, m := range []string{"avg_in", "avg_out", "max_in", "max_out", "max_in_at", "max_out_at", "tot_in", "tot_out"} {
			q += ", " + c + "_" + m
			vals += ",?"
			args = append(args, trafficPhysField(t, c, m))
		}
	}
	now := db.Now()
	q += ", created_at, updated_at) VALUES (" + vals + ",?,?)"
	args = append(args, now, now)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	t.ID = id
	return nil
}

// DeleteOldTraffic removes rows older than n days (both tables).
func (r *TrafficRepo) DeleteOldTraffic(ctx context.Context, days int) error {
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	if _, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily WHERE day < ?", cutoff); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM traffic_daily_phys_ints WHERE day < ?", cutoff)
	return err
}

// trafficField uses reflection-free accessors via a small switch.
func trafficField(t *models.TrafficDaily, period, metric string) any {
	switch period + "_" + metric {
	case "day_avg_in":
		return t.DayAvgIn
	case "day_avg_out":
		return t.DayAvgOut
	case "day_max_in":
		return t.DayMaxIn
	case "day_max_out":
		return t.DayMaxOut
	case "day_tot_in":
		return t.DayTotIn
	case "day_tot_out":
		return t.DayTotOut
	case "week_avg_in":
		return t.WeekAvgIn
	case "week_avg_out":
		return t.WeekAvgOut
	case "week_max_in":
		return t.WeekMaxIn
	case "week_max_out":
		return t.WeekMaxOut
	case "week_tot_in":
		return t.WeekTotIn
	case "week_tot_out":
		return t.WeekTotOut
	case "month_avg_in":
		return t.MonthAvgIn
	case "month_avg_out":
		return t.MonthAvgOut
	case "month_max_in":
		return t.MonthMaxIn
	case "month_max_out":
		return t.MonthMaxOut
	case "month_tot_in":
		return t.MonthTotIn
	case "month_tot_out":
		return t.MonthTotOut
	case "year_avg_in":
		return t.YearAvgIn
	case "year_avg_out":
		return t.YearAvgOut
	case "year_max_in":
		return t.YearMaxIn
	case "year_max_out":
		return t.YearMaxOut
	case "year_tot_in":
		return t.YearTotIn
	case "year_tot_out":
		return t.YearTotOut
	}
	return nil
}

func trafficPhysField(t *models.TrafficDailyPhysInt, period, metric string) any {
	switch period + "_" + metric {
	case "day_avg_in":
		return t.DayAvgIn
	case "day_avg_out":
		return t.DayAvgOut
	case "day_max_in":
		return t.DayMaxIn
	case "day_max_out":
		return t.DayMaxOut
	case "day_max_in_at":
		return t.DayMaxInAt
	case "day_max_out_at":
		return t.DayMaxOutAt
	case "day_tot_in":
		return t.DayTotIn
	case "day_tot_out":
		return t.DayTotOut
	case "week_avg_in":
		return t.WeekAvgIn
	case "week_avg_out":
		return t.WeekAvgOut
	case "week_max_in":
		return t.WeekMaxIn
	case "week_max_out":
		return t.WeekMaxOut
	case "week_max_in_at":
		return t.WeekMaxInAt
	case "week_max_out_at":
		return t.WeekMaxOutAt
	case "week_tot_in":
		return t.WeekTotIn
	case "week_tot_out":
		return t.WeekTotOut
	case "month_avg_in":
		return t.MonthAvgIn
	case "month_avg_out":
		return t.MonthAvgOut
	case "month_max_in":
		return t.MonthMaxIn
	case "month_max_out":
		return t.MonthMaxOut
	case "month_max_in_at":
		return t.MonthMaxInAt
	case "month_max_out_at":
		return t.MonthMaxOutAt
	case "month_tot_in":
		return t.MonthTotIn
	case "month_tot_out":
		return t.MonthTotOut
	case "year_avg_in":
		return t.YearAvgIn
	case "year_avg_out":
		return t.YearAvgOut
	case "year_max_in":
		return t.YearMaxIn
	case "year_max_out":
		return t.YearMaxOut
	case "year_max_in_at":
		return t.YearMaxInAt
	case "year_max_out_at":
		return t.YearMaxOutAt
	case "year_tot_in":
		return t.YearTotIn
	case "year_tot_out":
		return t.YearTotOut
	}
	return nil
}

// UpsertP2pDaily inserts or updates a p2p_daily_stats row.
func (r *TrafficRepo) UpsertP2pDaily(ctx context.Context, p *models.P2pDailyStats) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO p2p_daily_stats (day, cust_id, peer_id, ipv4_total_in, ipv4_total_out, ipv6_total_in, ipv6_total_out,
		ipv4_max_in, ipv4_max_out, ipv6_max_in, ipv6_max_out, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE ipv4_total_in=VALUES(ipv4_total_in), ipv4_total_out=VALUES(ipv4_total_out), ipv6_total_in=VALUES(ipv6_total_in),
		ipv6_total_out=VALUES(ipv6_total_out), ipv4_max_in=VALUES(ipv4_max_in), ipv4_max_out=VALUES(ipv4_max_out), ipv6_max_in=VALUES(ipv6_max_in),
		ipv6_max_out=VALUES(ipv6_max_out), updated_at=VALUES(updated_at)`,
		p.Day, p.CustID, p.PeerID, p.IPv4TotalIn, p.IPv4TotalOut, p.IPv6TotalIn, p.IPv6TotalOut, p.IPv4MaxIn, p.IPv4MaxOut, p.IPv6MaxIn, p.IPv6MaxOut, now, now)
	return err
}

// PruneP2pDaily deletes rows older than a date.
func (r *TrafficRepo) PruneP2pDaily(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM p2p_daily_stats WHERE day < ?", before.UTC().Format("2006-01-02"))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// LatestP2pTotals returns peer_id => total traffic for the latest day.
func (r *TrafficRepo) LatestP2pTotals(ctx context.Context, custID int64) (map[int64]int64, error) {
	var rows []struct {
		PeerID int64 `db:"peer_id"`
		Total  int64 `db:"total"`
	}
	err := selectRows(ctx, r.db, &rows, `SELECT peer_id, (ipv4_total_in + ipv4_total_out + ipv6_total_in + ipv6_total_out) AS total
		FROM p2p_daily_stats WHERE cust_id = ? AND day = (SELECT MAX(day) FROM p2p_daily_stats WHERE cust_id = ?)`, custID, custID)
	out := map[int64]int64{}
	for _, r := range rows {
		out[r.PeerID] = r.Total
	}
	return out, err
}

// ASNLookup finds an ASN in the asns table.
func (r *TrafficRepo) ASNLookup(ctx context.Context, asn int64) (*models.Asn, error) {
	var a models.Asn
	if err := get(ctx, r.db, &a, "SELECT * FROM asns WHERE asn = ?", asn); err != nil {
		return nil, err
	}
	return &a, nil
}

// ReplaceASNs wipes and reloads the asns table in one transaction.
func (r *TrafficRepo) ReplaceASNs(ctx context.Context, asns []models.Asn) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM asns"); err != nil {
		return err
	}
	for _, a := range asns {
		if _, err := tx.ExecContext(ctx, "INSERT INTO asns (asn, name, class, country_code) VALUES (?,?,?,?)", a.ASN, a.Name, a.Class, a.CountryCode); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---------------------------------------------------------------------------
// Atlas
// ---------------------------------------------------------------------------

// AtlasRepo handles atlas_* tables.
type AtlasRepo struct {
	db *sqlx.DB
}

// OpenRuns lists runs not yet started.
func (r *AtlasRepo) OpenRuns(ctx context.Context, started bool) ([]models.AtlasRun, error) {
	var out []models.AtlasRun
	col := "started_at"
	if !started {
		col = "completed_at"
	}
	err := selectRows(ctx, r.db, &out, "SELECT * FROM atlas_runs WHERE "+col+" IS NULL ORDER BY id")
	return out, err
}

// RunMeasurements lists measurements of a run.
func (r *AtlasRepo) RunMeasurements(ctx context.Context, runID int64) ([]models.AtlasMeasurement, error) {
	var out []models.AtlasMeasurement
	err := selectRows(ctx, r.db, &out, "SELECT * FROM atlas_measurements WHERE run_id = ? ORDER BY id", runID)
	return out, err
}

// PendingMeasurements lists measurements with atlas_stop null.
func (r *AtlasRepo) PendingMeasurements(ctx context.Context) ([]models.AtlasMeasurement, error) {
	var out []models.AtlasMeasurement
	err := selectRows(ctx, r.db, &out, "SELECT * FROM atlas_measurements WHERE atlas_stop IS NULL ORDER BY id")
	return out, err
}

// QueuedMeasurements lists measurements whose run is due and with no atlas_id.
func (r *AtlasRepo) QueuedMeasurements(ctx context.Context) ([]models.AtlasMeasurement, error) {
	var out []models.AtlasMeasurement
	err := selectRows(ctx, r.db, &out, `SELECT am.* FROM atlas_measurements am LEFT JOIN atlas_runs ar ON am.run_id = ar.id
		WHERE ar.scheduled_at <= ? AND am.atlas_id IS NULL ORDER BY am.id`, db.Now())
	return out, err
}

// CreateMeasurement inserts a measurement.
func (r *AtlasRepo) CreateMeasurement(ctx context.Context, m *models.AtlasMeasurement) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO atlas_measurements (run_id, cust_source, cust_dest, created_at, updated_at) VALUES (?,?,?,?,?)", m.RunID, m.CustSource, m.CustDest, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	m.ID = id
	return nil
}

// UpdateMeasurement persists measurement fields.
func (r *AtlasRepo) UpdateMeasurement(ctx context.Context, m *models.AtlasMeasurement) error {
	_, err := r.db.ExecContext(ctx, `UPDATE atlas_measurements SET atlas_id=?, atlas_create=?, atlas_start=?, atlas_stop=?, atlas_data=?, atlas_request=?, atlas_state=?, updated_at=? WHERE id=?`,
		m.AtlasID, m.AtlasCreate, m.AtlasStart, m.AtlasStop, m.AtlasData.String(), m.AtlasRequest.String(), m.AtlasState, db.Now(), m.ID)
	return err
}

// MarkRunStarted / MarkRunComplete set the timestamps.
func (r *AtlasRepo) MarkRunStarted(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE atlas_runs SET started_at = ?, updated_at = ? WHERE id = ?", db.Now(), db.Now(), id)
	return err
}

func (r *AtlasRepo) MarkRunComplete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE atlas_runs SET completed_at = ?, updated_at = ? WHERE id = ?", db.Now(), db.Now(), id)
	return err
}

// ProbesForCustomer lists probes of a customer.
func (r *AtlasRepo) ProbesForCustomer(ctx context.Context, custID int64) ([]models.AtlasProbe, error) {
	var out []models.AtlasProbe
	err := selectRows(ctx, r.db, &out, "SELECT * FROM atlas_probes WHERE cust_id = ? ORDER BY id", custID)
	return out, err
}

// ProbeByAtlasID finds a probe by its Atlas id.
func (r *AtlasRepo) ProbeByAtlasID(ctx context.Context, atlasID int64) (*models.AtlasProbe, error) {
	var p models.AtlasProbe
	if err := get(ctx, r.db, &p, "SELECT * FROM atlas_probes WHERE atlas_id = ? LIMIT 1", atlasID); err != nil {
		return nil, err
	}
	return &p, nil
}

// UpsertProbe inserts or updates a probe keyed on atlas_id.
func (r *AtlasRepo) UpsertProbe(ctx context.Context, p *models.AtlasProbe) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO atlas_probes (cust_id, address_v4, address_v6, v4_enabled, v6_enabled, asn, atlas_id, is_anchor, is_public,
		last_connected, status, api_data, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE cust_id=VALUES(cust_id), address_v4=VALUES(address_v4), address_v6=VALUES(address_v6), v4_enabled=VALUES(v4_enabled),
		v6_enabled=VALUES(v6_enabled), asn=VALUES(asn), is_anchor=VALUES(is_anchor), is_public=VALUES(is_public), last_connected=VALUES(last_connected),
		status=VALUES(status), api_data=VALUES(api_data), updated_at=VALUES(updated_at)`,
		p.CustID, p.AddressV4, p.AddressV6, p.V4Enabled, p.V6Enabled, p.ASN, p.AtlasID, p.IsAnchor, p.IsPublic, p.LastConnected, p.Status, p.APIData.String(), now, now)
	return err
}

// DeleteProbe removes a probe.
func (r *AtlasRepo) DeleteProbe(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM atlas_probes WHERE id = ?", id)
	return err
}

// UpsertResult stores the interpreted result for a measurement.
func (r *AtlasRepo) UpsertResult(ctx context.Context, res *models.AtlasResult) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO atlas_results (measurement_id, routing, path, created_at, updated_at) VALUES (?,?,?,?,?)
		ON DUPLICATE KEY UPDATE routing=VALUES(routing), path=VALUES(path), updated_at=VALUES(updated_at)`,
		res.MeasurementID, res.Routing, res.Path, now, now)
	return err
}

// ---------------------------------------------------------------------------
// Docstore
// ---------------------------------------------------------------------------

// DocstoreRepo handles docstore_* tables.
type DocstoreRepo struct {
	db *sqlx.DB
}

// Directories lists all docstore directories.
func (r *DocstoreRepo) Directories(ctx context.Context) ([]models.DocstoreDirectory, error) {
	var out []models.DocstoreDirectory
	err := selectRows(ctx, r.db, &out, "SELECT * FROM docstore_directories ORDER BY name")
	return out, err
}

// DirectoryByID loads a directory.
func (r *DocstoreRepo) DirectoryByID(ctx context.Context, id int64) (*models.DocstoreDirectory, error) {
	var d models.DocstoreDirectory
	if err := get(ctx, r.db, &d, "SELECT * FROM docstore_directories WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &d, nil
}

// FilesIn lists files of a directory (all when dirID == 0) with download counts.
func (r *DocstoreRepo) FilesIn(ctx context.Context, dirID int64) ([]models.DocstoreFile, error) {
	q := `SELECT f.*, (SELECT COUNT(*) FROM docstore_logs l WHERE l.docstore_file_id = f.id) AS downloads_count,
		(SELECT COUNT(DISTINCT l.downloaded_by) FROM docstore_logs l WHERE l.docstore_file_id = f.id) AS unique_downloads_count
		FROM docstore_files f`
	args := []any{}
	if dirID != 0 {
		q += " WHERE f.docstore_directory_id = ?"
		args = append(args, dirID)
	} else {
		q += " WHERE f.docstore_directory_id IS NULL"
	}
	q += " ORDER BY f.name"
	var out []models.DocstoreFile
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// FileByID loads a docstore file.
func (r *DocstoreRepo) FileByID(ctx context.Context, id int64) (*models.DocstoreFile, error) {
	var f models.DocstoreFile
	if err := get(ctx, r.db, &f, "SELECT * FROM docstore_files WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &f, nil
}

// LogDownload records a download.
func (r *DocstoreRepo) LogDownload(ctx context.Context, fileID int64, userID int64) error {
	now := db.Now()
	var u any
	if userID != 0 {
		u = userID
	}
	_, err := r.db.ExecContext(ctx, "INSERT INTO docstore_logs (docstore_file_id, downloaded_by, created_at, updated_at) VALUES (?,?,?,?)", fileID, u, now, now)
	return err
}

// DocstoreLogEntry is a log row joined with the downloading user (DocstoreLog::getListing).
type DocstoreLogEntry struct {
	models.DocstoreLog
	Name     db.NullString `db:"name" json:"name"`
	Username db.NullString `db:"username" json:"username"`
}

// LogsFor lists a file's download logs, newest first.
func (r *DocstoreRepo) LogsFor(ctx context.Context, fileID int64) ([]DocstoreLogEntry, error) {
	var out []DocstoreLogEntry
	err := selectRows(ctx, r.db, &out, `SELECT docstore_logs.*, user.name AS name, user.username AS username
		FROM docstore_logs LEFT JOIN user ON user.id = docstore_logs.downloaded_by
		WHERE docstore_logs.docstore_file_id = ? ORDER BY docstore_logs.created_at DESC`, fileID)
	return out, err
}

// DocstoreUniqueLogEntry aggregates downloads per user (DocstoreLog::getUniqueUserListing).
type DocstoreUniqueLogEntry struct {
	ID              int64         `db:"id" json:"id"`
	DownloadedBy    db.NullInt64  `db:"downloaded_by" json:"downloaded_by"`
	Downloads       int64         `db:"downloads" json:"downloads"`
	LastDownloaded  db.NullTime   `db:"last_downloaded" json:"last_downloaded"`
	FirstDownloaded db.NullTime   `db:"first_downloaded" json:"first_downloaded"`
	Name            db.NullString `db:"name" json:"name"`
	Username        db.NullString `db:"username" json:"username"`
}

// UniqueLogsFor lists a file's downloads grouped by user.
func (r *DocstoreRepo) UniqueLogsFor(ctx context.Context, fileID int64) ([]DocstoreUniqueLogEntry, error) {
	var out []DocstoreUniqueLogEntry
	err := selectRows(ctx, r.db, &out, `SELECT docstore_logs.id, docstore_logs.downloaded_by,
			COUNT(docstore_logs.downloaded_by) AS downloads,
			MAX(docstore_logs.created_at) AS last_downloaded,
			MIN(docstore_logs.created_at) AS first_downloaded,
			user.name AS name, user.username AS username
		FROM docstore_logs LEFT JOIN user ON user.id = docstore_logs.downloaded_by
		WHERE docstore_logs.docstore_file_id = ? GROUP BY docstore_logs.downloaded_by ORDER BY docstore_logs.downloaded_by`, fileID)
	return out, err
}

// PurgeLogs removes a file's download logs.
func (r *DocstoreRepo) PurgeLogs(ctx context.Context, fileID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_logs WHERE docstore_file_id = ?", fileID)
	return err
}

// CreateFile inserts a docstore file.
func (r *DocstoreRepo) CreateFile(ctx context.Context, f *models.DocstoreFile) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO docstore_files (docstore_directory_id, name, disk, path, sha256, description, min_privs, file_last_updated, created_by, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, f.DocstoreDirectoryID, f.Name, f.Disk, f.Path, f.Sha256, f.Description, f.MinPrivs, f.FileLastUpdated, f.CreatedBy, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	f.ID = id
	return nil
}

// UpdateFile persists a docstore file.
func (r *DocstoreRepo) UpdateFile(ctx context.Context, f *models.DocstoreFile) error {
	_, err := r.db.ExecContext(ctx, `UPDATE docstore_files SET docstore_directory_id=?, name=?, disk=?, path=?, sha256=?, description=?, min_privs=?, file_last_updated=?, updated_at=? WHERE id=?`,
		f.DocstoreDirectoryID, f.Name, f.Disk, f.Path, f.Sha256, f.Description, f.MinPrivs, f.FileLastUpdated, db.Now(), f.ID)
	return err
}

// DeleteFile removes a docstore file (and logs).
func (r *DocstoreRepo) DeleteFile(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM docstore_logs WHERE docstore_file_id = ?", id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_files WHERE id = ?", id)
	return err
}

// CreateDirectory inserts a directory.
func (r *DocstoreRepo) CreateDirectory(ctx context.Context, d *models.DocstoreDirectory) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO docstore_directories (parent_dir_id, name, description, created_at, updated_at) VALUES (?,?,?,?,?)", d.ParentDirID, d.Name, d.Description, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	d.ID = id
	return nil
}

// UpdateDirectory persists a directory.
func (r *DocstoreRepo) UpdateDirectory(ctx context.Context, d *models.DocstoreDirectory) error {
	_, err := r.db.ExecContext(ctx, "UPDATE docstore_directories SET parent_dir_id=?, name=?, description=?, updated_at=? WHERE id=?", d.ParentDirID, d.Name, d.Description, db.Now(), d.ID)
	return err
}

// DeleteDirectory removes a directory (files must have been moved/deleted).
func (r *DocstoreRepo) DeleteDirectory(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_directories WHERE id = ?", id)
	return err
}

// CustomerDirectories lists a customer's directories.
func (r *DocstoreRepo) CustomerDirectories(ctx context.Context, custID int64) ([]models.DocstoreCustomerDirectory, error) {
	var out []models.DocstoreCustomerDirectory
	err := selectRows(ctx, r.db, &out, "SELECT * FROM docstore_customer_directories WHERE cust_id = ? ORDER BY name", custID)
	return out, err
}

// CustomerDirectoryByID loads a customer directory.
func (r *DocstoreRepo) CustomerDirectoryByID(ctx context.Context, id int64) (*models.DocstoreCustomerDirectory, error) {
	var d models.DocstoreCustomerDirectory
	if err := get(ctx, r.db, &d, "SELECT * FROM docstore_customer_directories WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &d, nil
}

// CustomerFilesIn lists a customer's files in a directory.
func (r *DocstoreRepo) CustomerFilesIn(ctx context.Context, custID, dirID int64) ([]models.DocstoreCustomerFile, error) {
	q := "SELECT * FROM docstore_customer_files WHERE cust_id = ?"
	args := []any{custID}
	if dirID != 0 {
		q += " AND docstore_customer_directory_id = ?"
		args = append(args, dirID)
	} else {
		q += " AND docstore_customer_directory_id IS NULL"
	}
	q += " ORDER BY name"
	var out []models.DocstoreCustomerFile
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// CustomerFileByID loads a customer file.
func (r *DocstoreRepo) CustomerFileByID(ctx context.Context, id int64) (*models.DocstoreCustomerFile, error) {
	var f models.DocstoreCustomerFile
	if err := get(ctx, r.db, &f, "SELECT * FROM docstore_customer_files WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &f, nil
}

// CreateCustomerFile inserts a customer file.
func (r *DocstoreRepo) CreateCustomerFile(ctx context.Context, f *models.DocstoreCustomerFile) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO docstore_customer_files (cust_id, docstore_customer_directory_id, name, disk, path, sha256, description, min_privs, file_last_updated, created_by, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, f.CustID, f.DocstoreCustomerDirectoryID, f.Name, f.Disk, f.Path, f.Sha256, f.Description, f.MinPrivs, f.FileLastUpdated, f.CreatedBy, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	f.ID = id
	return nil
}

// UpdateCustomerFile persists a customer file.
func (r *DocstoreRepo) UpdateCustomerFile(ctx context.Context, f *models.DocstoreCustomerFile) error {
	_, err := r.db.ExecContext(ctx, `UPDATE docstore_customer_files SET docstore_customer_directory_id=?, name=?, disk=?, path=?, sha256=?, description=?, min_privs=?, file_last_updated=?, updated_at=? WHERE id=?`,
		f.DocstoreCustomerDirectoryID, f.Name, f.Disk, f.Path, f.Sha256, f.Description, f.MinPrivs, f.FileLastUpdated, db.Now(), f.ID)
	return err
}

// DeleteCustomerFile removes a customer file.
func (r *DocstoreRepo) DeleteCustomerFile(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_customer_files WHERE id = ?", id)
	return err
}

// CreateCustomerDirectory inserts a customer directory.
func (r *DocstoreRepo) CreateCustomerDirectory(ctx context.Context, d *models.DocstoreCustomerDirectory) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO docstore_customer_directories (cust_id, parent_dir_id, name, description, created_at, updated_at) VALUES (?,?,?,?,?,?)", d.CustID, d.ParentDirID, d.Name, d.Description, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	d.ID = id
	return nil
}

// UpdateCustomerDirectory persists a customer directory.
func (r *DocstoreRepo) UpdateCustomerDirectory(ctx context.Context, d *models.DocstoreCustomerDirectory) error {
	_, err := r.db.ExecContext(ctx, "UPDATE docstore_customer_directories SET parent_dir_id=?, name=?, description=?, updated_at=? WHERE id=?", d.ParentDirID, d.Name, d.Description, db.Now(), d.ID)
	return err
}

// DeleteCustomerDirectory removes a customer directory.
func (r *DocstoreRepo) DeleteCustomerDirectory(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_customer_directories WHERE id = ?", id)
	return err
}

// DeleteCustomerDirectoriesFor removes all of a customer's directories.
func (r *DocstoreRepo) DeleteCustomerDirectoriesFor(ctx context.Context, custID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM docstore_customer_directories WHERE cust_id = ?", custID)
	return err
}

// ---------------------------------------------------------------------------
// Logs / tasks / contacts
// ---------------------------------------------------------------------------

// LogRepo handles the `log` audit table.
type LogRepo struct {
	db *sqlx.DB
}

// Create writes an audit log entry.
func (r *LogRepo) Create(ctx context.Context, l *models.Log) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO log (user_id, model, model_id, action, message, models, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)",
		l.UserID, l.Model, l.ModelID, l.Action, l.Message, l.Models.String(), now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	l.ID = id
	return nil
}

// Entries lists log entries for a model.
func (r *LogRepo) Entries(ctx context.Context, model string, modelID int64, userID int64) ([]models.Log, error) {
	q := "SELECT * FROM log WHERE model = ? AND model_id = ?"
	args := []any{model, modelID}
	if userID != 0 {
		q += " AND user_id = ?"
		args = append(args, userID)
	}
	q += " ORDER BY id DESC"
	var out []models.Log
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// LogFilter filters log entries as the UI does.
type LogFilter struct {
	Search  string
	Model   string
	ModelID int64
	UserID  int64
}

// List returns log entries matching a filter.
func (r *LogRepo) List(ctx context.Context, f LogFilter, limit, offset int) ([]models.Log, error) {
	q := "SELECT * FROM log WHERE 1=1"
	args := []any{}
	if f.Search != "" {
		q += " AND (message LIKE ? OR models LIKE ?)"
		args = append(args, "%"+f.Search+"%", "%"+f.Search+"%")
	}
	if f.Model != "" {
		q += " AND model = ?"
		args = append(args, f.Model)
	}
	if f.ModelID != 0 {
		q += " AND model_id = ?"
		args = append(args, f.ModelID)
	}
	if f.UserID != 0 {
		q += " AND user_id = ?"
		args = append(args, f.UserID)
	}
	q += " ORDER BY id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var out []models.Log
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// ExpungeOlderThan deletes log rows before a cutoff.
func (r *LogRepo) ExpungeOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM log WHERE created_at < ?", cutoff.UTC())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// TaskRepo handles task_last_run.
type TaskRepo struct {
	db *sqlx.DB
}

// UpdateTaskLastRun upserts a task_last_run row.
func (r *TaskRepo) UpdateTaskLastRun(ctx context.Context, key, params string) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO task_last_run (task_key, parameters, last_run_at) VALUES (?,?,?)
		ON DUPLICATE KEY UPDATE last_run_at = VALUES(last_run_at)`, key, params, now)
	return err
}

// TaskLastRun loads the last run time for a task (params "").
func (r *TaskRepo) TaskLastRun(ctx context.Context, key string) (*models.TaskLastRun, error) {
	var t models.TaskLastRun
	if err := get(ctx, r.db, &t, "SELECT * FROM task_last_run WHERE task_key = ? AND parameters = ''", key); err != nil {
		return nil, err
	}
	return &t, nil
}

// ClearTaskHistory empties task_last_run.
func (r *TaskRepo) ClearTaskHistory(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM task_last_run")
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ContactRepo handles contact and contact_group.
type ContactRepo struct {
	db *sqlx.DB
}

// ContactsForCustomer lists a customer's contacts.
func (r *ContactRepo) ContactsForCustomer(ctx context.Context, custID int64) ([]models.Contact, error) {
	var out []models.Contact
	err := selectRows(ctx, r.db, &out, "SELECT * FROM contact WHERE custid = ? ORDER BY name", custID)
	return out, err
}

// ContactByID loads a contact.
func (r *ContactRepo) ContactByID(ctx context.Context, id int64) (*models.Contact, error) {
	var c models.Contact
	if err := get(ctx, r.db, &c, "SELECT * FROM contact WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &c, nil
}

// CreateContact inserts a contact.
func (r *ContactRepo) CreateContact(ctx context.Context, c *models.Contact) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO contact (custid, name, email, phone, mobile, position, notes, lastupdatedby, creator, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
		c.CustID, c.Name, c.Email, c.Phone, c.Mobile, c.Position, c.Notes, c.LastUpdatedBy, c.Creator, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.ID = id
	return nil
}

// UpdateContact persists a contact.
func (r *ContactRepo) UpdateContact(ctx context.Context, c *models.Contact) error {
	_, err := r.db.ExecContext(ctx, "UPDATE contact SET custid=?, name=?, email=?, phone=?, mobile=?, position=?, notes=?, lastupdatedby=?, updated_at=? WHERE id=?",
		c.CustID, c.Name, c.Email, c.Phone, c.Mobile, c.Position, c.Notes, c.LastUpdatedBy, db.Now(), c.ID)
	return err
}

// DeleteContact removes a contact (and group pivot rows).
func (r *ContactRepo) DeleteContact(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM contact_to_group WHERE contact_id = ?", id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM contact WHERE id = ?", id)
	return err
}

// ContactGroups lists all contact groups.
func (r *ContactRepo) ContactGroups(ctx context.Context) ([]models.ContactGroup, error) {
	var out []models.ContactGroup
	err := selectRows(ctx, r.db, &out, "SELECT * FROM contact_group ORDER BY type, name")
	return out, err
}

// ContactGroupsForContact lists groups a contact belongs to.
func (r *ContactRepo) ContactGroupsForContact(ctx context.Context, contactID int64) ([]models.ContactGroup, error) {
	var out []models.ContactGroup
	err := selectRows(ctx, r.db, &out, "SELECT cg.* FROM contact_group cg JOIN contact_to_group ctg ON ctg.contact_group_id = cg.id WHERE ctg.contact_id = ?", contactID)
	return out, err
}

// SyncContactGroups replaces a contact's group memberships.
func (r *ContactRepo) SyncContactGroups(ctx context.Context, contactID int64, groupIDs []int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM contact_to_group WHERE contact_id = ?", contactID); err != nil {
		return err
	}
	now := db.Now()
	for _, g := range groupIDs {
		if _, err := r.db.ExecContext(ctx, "INSERT INTO contact_to_group (contact_id, contact_group_id, created_at, updated_at) VALUES (?,?,?,?)", contactID, g, now, now); err != nil {
			return err
		}
	}
	return nil
}

// CreateContactGroup inserts a contact group.
func (r *ContactRepo) CreateContactGroup(ctx context.Context, g *models.ContactGroup) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO contact_group (name, description, type, active, limited_to, created_at, updated_at) VALUES (?,?,?,?,?,?,?)", g.Name, g.Description, g.Type, g.Active, g.LimitedTo, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	g.ID = id
	return nil
}

// UpdateContactGroup persists a contact group.
func (r *ContactRepo) UpdateContactGroup(ctx context.Context, g *models.ContactGroup) error {
	_, err := r.db.ExecContext(ctx, "UPDATE contact_group SET name=?, description=?, type=?, active=?, limited_to=?, updated_at=? WHERE id=?", g.Name, g.Description, g.Type, g.Active, g.LimitedTo, db.Now(), g.ID)
	return err
}

// DeleteContactGroup removes a contact group.
func (r *ContactRepo) DeleteContactGroup(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM contact_to_group WHERE contact_group_id = ?", id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM contact_group WHERE id = ?", id)
	return err
}

// ExportGroupContacts mirrors contact:export-group.
type ExportContact struct {
	Name       db.NullString `db:"name" json:"name"`
	Position   db.NullString `db:"position" json:"position"`
	Email      db.NullString `db:"email" json:"email"`
	Phone      db.NullString `db:"phone" json:"phone"`
	Mobile     db.NullString `db:"mobile" json:"mobile"`
	Notes      db.NullString `db:"notes" json:"notes"`
	CustStatus db.NullInt64  `db:"cust_status" json:"cust_status"`
}

// ExportGroup lists contacts of a group.
func (r *ContactRepo) ExportGroup(ctx context.Context, groupType, groupName string, custID int64) ([]ExportContact, error) {
	q := `SELECT c.name AS name, c.position as position, c.email AS email, c.phone AS phone, c.mobile AS mobile, c.notes as notes, cu.status AS cust_status
		FROM contact AS c
		LEFT JOIN contact_to_group AS ctg ON ctg.contact_id = c.id
		LEFT JOIN contact_group AS cg ON cg.id = ctg.contact_group_id
		LEFT JOIN cust AS cu ON cu.id = c.custid
		WHERE cu.datejoin <= CURRENT_DATE() AND ( cu.dateleave IS NULL OR cu.dateleave >= CURRENT_DATE() )`
	args := []any{}
	if groupType != "" {
		q += " AND cg.type = ?"
		args = append(args, groupType)
	} else {
		q += " AND cg.name = ?"
		args = append(args, groupName)
	}
	if custID != 0 {
		q += " AND cu.id = ?"
		args = append(args, custID)
	}
	q += " GROUP BY c.id ORDER BY c.name"
	var out []ExportContact
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// OuiRepo-like helpers live on InfraRepo for simplicity.

// OUIByPrefix finds the organisation for a 6-hex-digit OUI.
func (r *InfraRepo) OUIByPrefix(ctx context.Context, oui string) (*models.Oui, error) {
	var o models.Oui
	if err := get(ctx, r.db, &o, "SELECT * FROM oui WHERE oui = ?", strings.ToUpper(oui)); err != nil {
		return nil, err
	}
	return &o, nil
}

// UpsertOUI inserts or updates an OUI row.
func (r *InfraRepo) UpsertOUI(ctx context.Context, o *models.Oui) error {
	now := db.Now()
	_, err := r.db.ExecContext(ctx, "INSERT INTO oui (oui, organisation, created_at, updated_at) VALUES (?,?,?,?) ON DUPLICATE KEY UPDATE organisation = VALUES(organisation), updated_at = VALUES(updated_at)", o.OUI, o.Organisation, now, now)
	return err
}

// TruncateOUI empties the oui table.
func (r *InfraRepo) TruncateOUI(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM oui")
	return err
}

// CountOUI returns the number of OUI rows.
func (r *InfraRepo) CountOUI(ctx context.Context) (int, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM oui")
	return n, err
}

// NetworkInfoAll lists every networkinfo row.
func (r *InfraRepo) NetworkInfoAll(ctx context.Context) ([]models.NetworkInfo, error) {
	var out []models.NetworkInfo
	err := selectRows(ctx, r.db, &out, "SELECT * FROM networkinfo ORDER BY id")
	return out, err
}

// SflowReceivers lists all sFlow receivers with VI/MAC info.
type SflowReceiverFull struct {
	models.SflowReceiver
	VIID           int64
	MACsLearned    []string
	MACsConfigured []string
}

// SflowReceivers lists receivers (relations loaded separately by caller).
func (r *InfraRepo) SflowReceivers(ctx context.Context) ([]models.SflowReceiver, error) {
	var out []models.SflowReceiver
	err := selectRows(ctx, r.db, &out, "SELECT * FROM sflow_receiver ORDER BY id")
	return out, err
}

// ConsoleServers lists all console servers with vendor/cabinet.
func (r *InfraRepo) ConsoleServers(ctx context.Context) ([]models.ConsoleServer, error) {
	var out []models.ConsoleServer
	err := selectRows(ctx, r.db, &out, "SELECT * FROM console_server ORDER BY name")
	return out, err
}

// CustomerEquipments lists customer equipment.
func (r *InfraRepo) CustomerEquipments(ctx context.Context, custID int64) ([]models.CustomerEquipment, error) {
	var out []models.CustomerEquipment
	err := selectRows(ctx, r.db, &out, "SELECT * FROM custkit WHERE custid = ? ORDER BY name", custID)
	return out, err
}

// ConsoleConnections lists console server connections for a customer.
func (r *InfraRepo) ConsoleConnections(ctx context.Context, custID int64) ([]models.ConsoleServerConnection, error) {
	var out []models.ConsoleServerConnection
	err := selectRows(ctx, r.db, &out, "SELECT * FROM consoleserverconnection WHERE custid = ? ORDER BY id", custID)
	return out, err
}

// RunByID loads an atlas run.
func (r *AtlasRepo) RunByID(ctx context.Context, id int64) (*models.AtlasRun, error) {
	var run models.AtlasRun
	if err := get(ctx, r.db, &run, "SELECT * FROM atlas_runs WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &run, nil
}

// CreateRun inserts an atlas run.
func (r *AtlasRepo) CreateRun(ctx context.Context, run *models.AtlasRun) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO atlas_runs (vlan_id, protocol, scheduled_at, created_at, updated_at) VALUES (?,?,?,?,?)",
		run.VlanID, run.Protocol, run.ScheduledAt, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	run.ID = id
	return nil
}

// RunsAll lists every atlas run.
func (r *AtlasRepo) RunsAll(ctx context.Context) ([]models.AtlasRun, error) {
	var out []models.AtlasRun
	err := selectRows(ctx, r.db, &out, "SELECT * FROM atlas_runs ORDER BY id DESC")
	return out, err
}

// ResultFor loads the interpreted result of a measurement.
func (r *AtlasRepo) ResultFor(ctx context.Context, measurementID int64) (*models.AtlasResult, error) {
	var res models.AtlasResult
	if err := get(ctx, r.db, &res, "SELECT * FROM atlas_results WHERE measurement_id = ?", measurementID); err != nil {
		return nil, err
	}
	return &res, nil
}

// LogoFor returns a customer's logo (nil when none).
func (r *CustomerRepo) LogoFor(ctx context.Context, custID int64) (*models.Logo, error) {
	var l models.Logo
	if err := get(ctx, r.db, &l, "SELECT * FROM logos WHERE customer_id = ? ORDER BY id DESC LIMIT 1", custID); err != nil {
		return nil, err
	}
	return &l, nil
}

// CreateLogo inserts a logo row.
func (r *CustomerRepo) CreateLogo(ctx context.Context, l *models.Logo) error {
	res, err := r.db.ExecContext(ctx, "INSERT INTO logos (customer_id, type, original_name, stored_name, uploaded_by, width, height, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)",
		l.CustomerID, l.Type, l.OriginalName, l.StoredName, l.UploadedBy, l.Width, l.Height, db.Now(), db.Now())
	if err != nil {
		return err
	}
	l.ID, _ = res.LastInsertId()
	return nil
}

// DeleteLogo removes a logo row.
func (r *CustomerRepo) DeleteLogo(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM logos WHERE id = ?", id)
	return err
}

// CustomerFilesAll lists every docstore file of a customer (all directories).
func (r *DocstoreRepo) CustomerFilesAll(ctx context.Context, custID int64) ([]models.DocstoreCustomerFile, error) {
	var out []models.DocstoreCustomerFile
	err := selectRows(ctx, r.db, &out, "SELECT * FROM docstore_customer_files WHERE cust_id = ? ORDER BY id", custID)
	return out, err
}
