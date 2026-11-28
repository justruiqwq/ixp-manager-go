package store

import (
	"context"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// PortListRow is a row of PatchPanelPortAggregator::list().
type PortListRow struct {
	models.PatchPanelPort
	Files           int64         `db:"files" json:"files"`
	Histories       int64         `db:"histories" json:"histories"`
	PPName          string        `db:"ppname" json:"ppname"`
	PPColoReference string        `db:"ppcolo_reference" json:"ppcolo_reference"`
	Prefix          string        `db:"prefix" json:"prefix"`
	PPCableType     int64         `db:"ppcable_type" json:"ppcable_type"`
	PPColoPPType    int64         `db:"pp_colo_pp_type" json:"colo_pp_type"`
	SPName          db.NullString `db:"spname" json:"spname"`
	SName           db.NullString `db:"sname" json:"sname"`
	CName           db.NullString `db:"cname" json:"cname"`
	NbSlave         int64         `db:"nbslave" json:"nbslave"`
	SlaveNumber     db.NullInt64  `db:"slavenumber" json:"slavenumber"`
	CabinetName     db.NullString `db:"cabinet_name" json:"cabinet_name"`
	LocationName    db.NullString `db:"location_name" json:"location_name"`
	LocationID      db.NullInt64  `db:"locationid" json:"locationid"`
}

// PortListOptions are the advanced-list filters.
type PortListOptions struct {
	Panel           int64
	Advanced        bool
	Location        int64
	Cabinet         int64
	CableType       int64
	AvailableForUse bool
	PrewiredOnly    bool
}

// PortList mirrors PatchPanelPortAggregator::list().
func (r *PatchPanelRepo) PortList(ctx context.Context, o PortListOptions) ([]PortListRow, error) {
	q := `SELECT ppp.*, COUNT(pppf.id) AS files, COUNT(ppph.id) AS histories,
			pp.name AS ppname, pp.colo_reference AS ppcolo_reference, pp.port_prefix AS prefix,
			pp.cable_type AS ppcable_type, pp.colo_pp_type AS pp_colo_pp_type,
			sp.name AS spname, s.name AS sname, c.abbreviatedName AS cname,
			COUNT(ppps.id) AS nbslave, MAX(ppps.number) AS slavenumber,
			cab.name AS cabinet_name, cab.locationid AS locationid, loc.name AS location_name
		FROM patch_panel_port ppp
		JOIN patch_panel pp ON pp.id = ppp.patch_panel_id
		LEFT JOIN switchport sp ON sp.id = ppp.switch_port_id
		LEFT JOIN switch s ON s.id = sp.switchid
		LEFT JOIN cust c ON c.id = ppp.customer_id
		LEFT JOIN patch_panel_port_file pppf ON pppf.patch_panel_port_id = ppp.id
		LEFT JOIN patch_panel_port_history ppph ON ppph.patch_panel_port_id = ppp.id
		LEFT JOIN patch_panel_port ppps ON ppps.duplex_master_id = ppp.id
		LEFT JOIN cabinet cab ON cab.id = pp.cabinet_id
		LEFT JOIN location loc ON loc.id = cab.locationid`
	args := []any{}
	if !o.Advanced {
		q += " WHERE ppp.duplex_master_id IS NULL"
	} else {
		q += " WHERE 1 = 1"
	}
	if o.Panel != 0 {
		q += " AND ppp.patch_panel_id = ?"
		args = append(args, o.Panel)
	}
	if o.Cabinet != 0 {
		q += " AND pp.cabinet_id = ?"
		args = append(args, o.Cabinet)
	}
	if o.Location != 0 {
		q += " AND cab.locationid = ?"
		args = append(args, o.Location)
	}
	if o.CableType != 0 {
		q += " AND pp.cable_type = ?"
		args = append(args, o.CableType)
	}
	if o.PrewiredOnly {
		q += " AND ppp.state = ?"
		args = append(args, models.PPPPrewired)
	}
	if o.AvailableForUse {
		q += " AND ppp.state IN (1,8,4,5)"
	}
	q += " GROUP BY ppp.id, ppp.number ORDER BY ppp.number"
	var out []PortListRow
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// DuplexSlaves lists the slave ports of a master.
func (r *PatchPanelRepo) DuplexSlaves(ctx context.Context, portID int64) ([]models.PatchPanelPort, error) {
	var out []models.PatchPanelPort
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port WHERE duplex_master_id = ? ORDER BY number", portID)
	return out, err
}

// SetDuplexMaster links/unlinks a slave port.
func (r *PatchPanelRepo) SetDuplexMaster(ctx context.Context, portID int64, masterID int64) error {
	var m any
	if masterID != 0 {
		m = masterID
	}
	_, err := r.db.ExecContext(ctx, "UPDATE patch_panel_port SET duplex_master_id = ?, updated_at = ? WHERE id = ?", m, db.Now(), portID)
	return err
}

// ResetPort restores a port's defaults (PatchPanelPort::reset()), keeping id,
// panel, number, owned_by and colo_billing_ref.
func (r *PatchPanelRepo) ResetPort(ctx context.Context, portID int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE patch_panel_port SET switch_port_id = NULL, customer_id = NULL, state = ?, notes = '', assigned_at = NULL,
		connected_at = NULL, cease_requested_at = NULL, ceased_at = NULL, last_state_change = ?, internal_use = 0, chargeable = 2,
		duplex_master_id = NULL, colo_circuit_ref = '', ticket_ref = '', private_notes = '', loa_code = '', description = '', updated_at = ?
		WHERE id = ?`, models.PPPAvailable, db.Date{Time: db.Now(), Valid: true}, db.Now(), portID)
	return err
}

// PortSwitchPortInUse reports whether a switch port is already linked to another port.
func (r *PatchPanelRepo) PortSwitchPortInUse(ctx context.Context, spID int64, excludePort int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM patch_panel_port WHERE switch_port_id = ? AND id != ?", spID, excludePort)
	return n > 0, err
}

// SwitchPortCustomer returns the customer owning the PI on a switch port (0 when none).
func (r *PatchPanelRepo) SwitchPortCustomer(ctx context.Context, spID int64) (int64, error) {
	var custID *int64
	if err := r.db.GetContext(ctx, &custID, "SELECT vi.custid FROM switchport sp LEFT JOIN physicalinterface pi ON pi.switchportid = sp.id LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid WHERE sp.id = ? LIMIT 1", spID); err != nil {
		return 0, err
	}
	if custID == nil {
		return 0, nil
	}
	return *custID, nil
}

// PortsForCustomer lists a customer's patch panel ports.
func (r *PatchPanelRepo) PortsForCustomer(ctx context.Context, custID int64) ([]models.PatchPanelPort, error) {
	var out []models.PatchPanelPort
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port WHERE customer_id = ? ORDER BY patch_panel_id, number", custID)
	return out, err
}

// HistoryFiles lists a history row's files.
func (r *PatchPanelRepo) HistoryFiles(ctx context.Context, historyID int64) ([]models.PatchPanelPortHistoryFile, error) {
	var out []models.PatchPanelPortHistoryFile
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port_history_file WHERE patch_panel_port_history_id = ? ORDER BY id", historyID)
	return out, err
}

// HistoriesForCustomer lists history rows for a customer (cust_id).
func (r *PatchPanelRepo) HistoriesForCustomer(ctx context.Context, custID int64) ([]models.PatchPanelPortHistory, error) {
	var out []models.PatchPanelPortHistory
	err := selectRows(ctx, r.db, &out, "SELECT * FROM patch_panel_port_history WHERE cust_id = ? ORDER BY id DESC", custID)
	return out, err
}

// HistoryFileByID loads a history file.
func (r *PatchPanelRepo) HistoryFileByID(ctx context.Context, id int64) (*models.PatchPanelPortHistoryFile, error) {
	var f models.PatchPanelPortHistoryFile
	if err := get(ctx, r.db, &f, "SELECT * FROM patch_panel_port_history_file WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &f, nil
}

// CreateHistoryFile archives a port file into a history row.
func (r *PatchPanelRepo) CreateHistoryFile(ctx context.Context, f *models.PatchPanelPortHistoryFile) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO patch_panel_port_history_file (patch_panel_port_history_id, name, type, uploaded_at, uploaded_by, size, is_private, storage_location, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)",
		f.PatchPanelPortHistoryID, f.Name, f.Type, f.UploadedAt, f.UploadedBy, f.Size, f.IsPrivate, f.StorageLocation, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	f.ID = id
	return nil
}

// DeleteHistoryFile removes a history file record.
func (r *PatchPanelRepo) DeleteHistoryFile(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel_port_history_file WHERE id = ?", id)
	return err
}

// ToggleHistoryFilePrivacy flips is_private on a history file.
func (r *PatchPanelRepo) ToggleHistoryFilePrivacy(ctx context.Context, id int64) (bool, error) {
	if _, err := r.db.ExecContext(ctx, "UPDATE patch_panel_port_history_file SET is_private = NOT is_private, updated_at = ? WHERE id = ?", db.Now(), id); err != nil {
		return false, err
	}
	var f models.PatchPanelPortHistoryFile
	if err := get(ctx, r.db, &f, "SELECT * FROM patch_panel_port_history_file WHERE id = ?", id); err != nil {
		return false, err
	}
	return f.IsPrivate, nil
}

// DeleteHistory removes a history row and its files.
func (r *PatchPanelRepo) DeleteHistory(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel_port_history_file WHERE patch_panel_port_history_id = ?", id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel_port_history WHERE id = ?", id)
	return err
}

// PanelsForLocationAndCable lists panels usable as move targets.
func (r *PatchPanelRepo) PanelsForLocationAndCable(ctx context.Context, locationID, cableType int64) ([]models.PatchPanel, error) {
	var out []models.PatchPanel
	err := selectRows(ctx, r.db, &out, "SELECT pp.* FROM patch_panel pp LEFT JOIN cabinet cab ON cab.id = pp.cabinet_id WHERE cab.locationid = ? AND pp.cable_type = ? ORDER BY pp.id", locationID, cableType)
	return out, err
}

// PanelLocationAndCable returns (location id, cable type) of a panel's cabinet.
func (r *PatchPanelRepo) PanelLocationID(ctx context.Context, panelID int64) (int64, error) {
	var loc *int64
	if err := r.db.GetContext(ctx, &loc, "SELECT cab.locationid FROM patch_panel pp LEFT JOIN cabinet cab ON cab.id = pp.cabinet_id WHERE pp.id = ?", panelID); err != nil {
		return 0, err
	}
	if loc == nil {
		return 0, nil
	}
	return *loc, nil
}

// CreatePanelPorts adds n ports numbered after the panel's current max (PatchPanel::createPorts).
func (r *PatchPanelRepo) CreatePanelPorts(ctx context.Context, panelID int64, n int, chargeable int64) error {
	if n <= 0 {
		return nil
	}
	var max *int64
	if err := r.db.GetContext(ctx, &max, "SELECT MAX(number) FROM patch_panel_port WHERE patch_panel_id = ?", panelID); err != nil {
		return err
	}
	base := int64(0)
	if max != nil {
		base = *max
	}
	now := db.Now()
	for i := 1; i <= n; i++ {
		p := &models.PatchPanelPort{PatchPanelID: db.Int64From(panelID), Number: base + int64(i), State: models.PPPAvailable, Chargeable: chargeable, LastStateChange: db.Date{Time: now, Valid: true}}
		if err := r.CreatePort(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// SetUnusedPortsStateScoped mirrors PatchPanel::setUnusedPortsState(state, include, exclude).
func (r *PatchPanelRepo) SetUnusedPortsStateScoped(ctx context.Context, panelID int64, state int, include, exclude []int) (int64, error) {
	q := "UPDATE patch_panel_port SET state = ?, last_state_change = ?, updated_at = ? WHERE patch_panel_id = ? AND customer_id IS NULL AND switch_port_id IS NULL"
	args := []any{state, db.Date{Time: db.Now(), Valid: true}, db.Now(), panelID}
	if len(include) > 0 {
		q += " AND state IN (" + placeholders(len(include)) + ")"
		args = append(args, intArgs(include)...)
	}
	if len(exclude) > 0 {
		q += " AND state NOT IN (" + placeholders(len(exclude)) + ")"
		args = append(args, intArgs(exclude)...)
	}
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PanelPortCounts returns (ports, available-for-use) counts for a panel
// (PatchPanel::availableForUsePortCount).
func (r *PatchPanelRepo) PanelPortCounts(ctx context.Context, panelID int64) (int64, int64, error) {
	var total, avail int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM patch_panel_port WHERE patch_panel_id = ?", panelID); err != nil {
		return 0, 0, err
	}
	err := r.db.GetContext(ctx, &avail, `SELECT
		(SELECT COUNT(*) FROM patch_panel pp LEFT JOIN patch_panel_port ppp ON ppp.patch_panel_id = pp.id
			LEFT JOIN patch_panel_port pppm ON pppm.id = ppp.duplex_master_id WHERE pppm.state IN (1,8,4,5) AND pp.id = ?)
		+ (SELECT COUNT(*) FROM patch_panel pp LEFT JOIN patch_panel_port ppp ON ppp.patch_panel_id = pp.id
			WHERE ppp.state IN (1,8,4,5) AND ppp.duplex_master_id IS NULL AND pp.id = ?)`, panelID, panelID)
	return total, avail, err
}

// PanelExpungeCounts returns the numbers shown on the expunge confirmation.
type PanelExpungeCounts struct {
	Ports        int64 `json:"numPorts"`
	Files        int64 `json:"numFiles"`
	Histories    int64 `json:"numHistories"`
	HistoryFiles int64 `json:"numHistoryFiles"`
}

// PanelExpungeStats computes the expunge counts for a panel.
func (r *PatchPanelRepo) PanelExpungeStats(ctx context.Context, panelID int64) (PanelExpungeCounts, error) {
	var c PanelExpungeCounts
	err := r.db.GetContext(ctx, &c.Ports, "SELECT COUNT(*) FROM patch_panel_port WHERE patch_panel_id = ?", panelID)
	if err != nil {
		return c, err
	}
	_ = r.db.GetContext(ctx, &c.Files, "SELECT COUNT(*) FROM patch_panel_port_file WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)", panelID)
	_ = r.db.GetContext(ctx, &c.Histories, "SELECT COUNT(*) FROM patch_panel_port_history WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)", panelID)
	_ = r.db.GetContext(ctx, &c.HistoryFiles, "SELECT COUNT(*) FROM patch_panel_port_history_file WHERE patch_panel_port_history_id IN (SELECT id FROM patch_panel_port_history WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?))", panelID)
	return c, nil
}

// PanelFileLocations lists the storage locations of all files of a panel.
func (r *PatchPanelRepo) PanelFileLocations(ctx context.Context, panelID int64) ([]string, error) {
	var out []string
	err := selectRows(ctx, r.db, &out, `SELECT storage_location FROM patch_panel_port_file WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)
		UNION SELECT storage_location FROM patch_panel_port_history_file WHERE patch_panel_port_history_id IN (SELECT id FROM patch_panel_port_history WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?))`, panelID, panelID)
	return out, err
}

// ExpungePanel deletes a panel and all of its ports, files, histories and
// history files (PatchPanelController@doExpunge).
func (r *PatchPanelRepo) ExpungePanel(ctx context.Context, panelID int64) (PanelExpungeCounts, error) {
	var c PanelExpungeCounts
	c.Files, _ = r.execCount(ctx, "DELETE FROM patch_panel_port_file WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)", panelID)
	c.HistoryFiles, _ = r.execCount(ctx, "DELETE FROM patch_panel_port_history_file WHERE patch_panel_port_history_id IN (SELECT id FROM patch_panel_port_history WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?))", panelID)
	c.Histories, _ = r.execCount(ctx, "DELETE FROM patch_panel_port_history WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)", panelID)
	c.Ports, _ = r.execCount(ctx, "DELETE FROM patch_panel_port WHERE patch_panel_id = ?", panelID)
	_, err := r.db.ExecContext(ctx, "DELETE FROM patch_panel WHERE id = ?", panelID)
	return c, err
}

func (r *PatchPanelRepo) execCount(ctx context.Context, q string, args ...any) (int64, error) {
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Cabinets lists cabinets with their location (for the panel form).
func (r *PatchPanelRepo) Cabinets(ctx context.Context) ([]models.Cabinet, error) {
	var out []models.Cabinet
	err := selectRows(ctx, r.db, &out, "SELECT * FROM cabinet ORDER BY name")
	if err != nil {
		return nil, err
	}
	for i := range out {
		var loc models.Location
		if out[i].LocationID.Valid {
			if err := get(ctx, r.db, &loc, "SELECT * FROM location WHERE id = ?", out[i].LocationID.Int64); err == nil {
				out[i].Location = &loc
			}
		}
	}
	return out, nil
}
