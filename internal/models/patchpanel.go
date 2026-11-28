package models

import (
	"fmt"
	"strings"

	"ixpm/internal/db"
)

// PatchPanel maps table `patch_panel`.
type PatchPanel struct {
	ID               int64        `db:"id" json:"id"`
	CabinetID        db.NullInt64 `db:"cabinet_id" json:"cabinet_id"`
	Name             string       `db:"name" json:"name"`
	ColoReference    string       `db:"colo_reference" json:"colo_reference"`
	CableType        int64        `db:"cable_type" json:"cable_type"`
	ConnectorType    int64        `db:"connector_type" json:"connector_type"`
	InstallationDate db.Date      `db:"installation_date" json:"installation_date"`
	PortPrefix       string       `db:"port_prefix" json:"port_prefix"`
	Active           bool         `db:"active" json:"active"`
	ColoPPType       int64        `db:"colo_pp_type" json:"colo_pp_type"`
	Chargeable       db.NullInt64 `db:"chargeable" json:"chargeable"`
	LocationNotes    string       `db:"location_notes" json:"location_notes"`
	UPosition        db.NullInt64 `db:"u_position" json:"u_position"`
	MountedAt        db.NullInt64 `db:"mounted_at" json:"mounted_at"`
	CreatedAt        db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime  `db:"updated_at" json:"updated_at"`

	Cabinet *Cabinet `db:"-" json:"-"`
}

// TableName returns the table name.
func (PatchPanel) TableName() string { return "patch_panel" }

// IsFibre reports whether the panel uses fibre cabling.
func (p *PatchPanel) IsFibre() bool {
	return p.CableType == CableTypeSMF || p.CableType == CableTypeMMF
}

// CableTypeText returns the cable type label.
func (p *PatchPanel) CableTypeText() string { return CableTypes[int(p.CableType)] }

// ConnectorTypeText returns the connector type label.
func (p *PatchPanel) ConnectorTypeText() string { return ConnectorTypes[int(p.ConnectorType)] }

// MountedAtText returns the mounted-at label.
func (p *PatchPanel) MountedAtText() string { return MountedAtOptions[int(p.MountedAt.Or(0))] }

// IsDuplex reports whether ports on this panel are duplex.
func (p *PatchPanel) IsDuplex() bool { return p.ColoPPType == ColoPPTypeDuplex }

// PatchPanelPort maps table `patch_panel_port`.
type PatchPanelPort struct {
	ID               int64         `db:"id" json:"id"`
	SwitchPortID     db.NullInt64  `db:"switch_port_id" json:"switch_port_id"`
	PatchPanelID     db.NullInt64  `db:"patch_panel_id" json:"patch_panel_id"`
	CustomerID       db.NullInt64  `db:"customer_id" json:"customer_id"`
	State            int64         `db:"state" json:"state"`
	Notes            db.NullString `db:"notes" json:"notes"`
	AssignedAt       db.Date       `db:"assigned_at" json:"assigned_at"`
	ConnectedAt      db.Date       `db:"connected_at" json:"connected_at"`
	CeaseRequestedAt db.Date       `db:"cease_requested_at" json:"cease_requested_at"`
	CeasedAt         db.Date       `db:"ceased_at" json:"ceased_at"`
	LastStateChange  db.Date       `db:"last_state_change" json:"last_state_change"`
	InternalUse      bool          `db:"internal_use" json:"internal_use"`
	Chargeable       int64         `db:"chargeable" json:"chargeable"`
	DuplexMasterID   db.NullInt64  `db:"duplex_master_id" json:"duplex_master_id"`
	Number           int64         `db:"number" json:"number"`
	ColoCircuitRef   db.NullString `db:"colo_circuit_ref" json:"colo_circuit_ref"`
	TicketRef        db.NullString `db:"ticket_ref" json:"ticket_ref"`
	PrivateNotes     db.NullString `db:"private_notes" json:"private_notes"`
	OwnedBy          int64         `db:"owned_by" json:"owned_by"`
	LoaCode          db.NullString `db:"loa_code" json:"loa_code"`
	Description      db.NullString `db:"description" json:"description"`
	ColoBillingRef   db.NullString `db:"colo_billing_ref" json:"colo_billing_ref"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`

	PatchPanel   *PatchPanel       `db:"-" json:"-"`
	SwitchPort   *SwitchPort       `db:"-" json:"-"`
	Customer     *Customer         `db:"-" json:"-"`
	DuplexMaster *PatchPanelPort   `db:"-" json:"-"`
	DuplexSlaves []*PatchPanelPort `db:"-" json:"-"`
}

// TableName returns the table name.
func (PatchPanelPort) TableName() string { return "patch_panel_port" }

// CircuitReference returns "PPP-%05d".
func (p *PatchPanelPort) CircuitReference() string { return fmt.Sprintf("PPP-%05d", p.ID) }

// IsDuplexPort reports whether this port is part of a duplex pair.
func (p *PatchPanelPort) IsDuplexPort() bool { return p.DuplexMasterID.Valid }

// IsMasterPort reports whether this is a master (not a slave) port.
func (p *PatchPanelPort) IsMasterPort() bool { return !p.DuplexMasterID.Valid }

// StateText returns the state label.
func (p *PatchPanelPort) StateText() string { return PPPStates[int(p.State)] }

// IsState reports whether the port is in the given state.
func (p *PatchPanelPort) IsState(s int) bool { return p.State == int64(s) }

// IsAvailableForUse reports whether the port can be allocated.
func (p *PatchPanelPort) IsAvailableForUse() bool {
	return containsInt(PPPAvailableForAllocationStates, int(p.State)) && !p.CustomerID.Valid
}

// IsAllocated reports whether the port is allocated to a customer.
func (p *PatchPanelPort) IsAllocated() bool { return containsInt(PPPAllocatedStates, int(p.State)) }

// IsAvailable reports whether the port is available (incl. ceased).
func (p *PatchPanelPort) IsAvailable() bool { return containsInt(PPPAvailableStates, int(p.State)) }

// ChargeableText returns the chargeable label.
func (p *PatchPanelPort) ChargeableText() string { return Chargeables[int(p.Chargeable)] }

// OwnedByText returns the owner label.
func (p *PatchPanelPort) OwnedByText() string { return OwnedByText[int(p.OwnedBy)] }

// Name returns port_prefix.number, with duplex slave info appended.
func (p *PatchPanelPort) Name() string {
	if p.PatchPanel == nil {
		return fmt.Sprintf("%d", p.Number)
	}
	n := fmt.Sprintf("%s.%d", p.PatchPanel.PortPrefix, p.Number)
	if p.IsDuplexPort() && p.DuplexMaster != nil && p.DuplexMaster.Number != p.Number {
		n += fmt.Sprintf("/%d", p.DuplexMaster.Number)
		if p.PatchPanel.IsDuplex() {
			n += fmt.Sprintf(" (Fibre, duplex port: %d)", p.DuplexMaster.Number)
		}
	}
	return n
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// StateCssClass mirrors PatchPanelPort::stateCssClass().
func StateCssClass(state int, superUser bool) string {
	switch state {
	case PPPAvailable, PPPPrewired, PPPReserved, PPPCeased:
		return "success"
	case PPPConnected:
		return "info"
	case PPPAwaitingXConnect:
		return "warning"
	case PPPAwaitingCease:
		if superUser {
			return "warning"
		}
		return "info"
	case PPPBroken:
		return "danger"
	}
	return ""
}

// PatchPanelPortFile maps table `patch_panel_port_file`.
type PatchPanelPortFile struct {
	ID               int64        `db:"id" json:"id"`
	PatchPanelPortID db.NullInt64 `db:"patch_panel_port_id" json:"patch_panel_port_id"`
	Name             string       `db:"name" json:"name"`
	Type             string       `db:"type" json:"type"`
	UploadedAt       db.Time      `db:"uploaded_at" json:"uploaded_at"`
	UploadedBy       string       `db:"uploaded_by" json:"uploaded_by"`
	Size             int64        `db:"size" json:"size"`
	IsPrivate        bool         `db:"is_private" json:"is_private"`
	StorageLocation  string       `db:"storage_location" json:"storage_location"`
	CreatedAt        db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (PatchPanelPortFile) TableName() string { return "patch_panel_port_file" }

// Path returns the sharded storage path ppp/xx/yy/<storage_location>.
func (f *PatchPanelPortFile) Path() string { return shardedPath("ppp", f.StorageLocation) }

// PatchPanelPortHistory maps table `patch_panel_port_history`.
type PatchPanelPortHistory struct {
	ID               int64         `db:"id" json:"id"`
	PatchPanelPortID db.NullInt64  `db:"patch_panel_port_id" json:"patch_panel_port_id"`
	State            int64         `db:"state" json:"state"`
	Notes            db.NullString `db:"notes" json:"notes"`
	AssignedAt       db.Date       `db:"assigned_at" json:"assigned_at"`
	ConnectedAt      db.Date       `db:"connected_at" json:"connected_at"`
	CeaseRequestedAt db.Date       `db:"cease_requested_at" json:"cease_requested_at"`
	CeasedAt         db.Date       `db:"ceased_at" json:"ceased_at"`
	InternalUse      bool          `db:"internal_use" json:"internal_use"`
	Chargeable       int64         `db:"chargeable" json:"chargeable"`
	Customer         db.NullString `db:"customer" json:"customer"`
	Switchport       db.NullString `db:"switchport" json:"switchport"`
	DuplexMasterID   db.NullInt64  `db:"duplex_master_id" json:"duplex_master_id"`
	Number           int64         `db:"number" json:"number"`
	ColoCircuitRef   db.NullString `db:"colo_circuit_ref" json:"colo_circuit_ref"`
	TicketRef        db.NullString `db:"ticket_ref" json:"ticket_ref"`
	PrivateNotes     db.NullString `db:"private_notes" json:"private_notes"`
	OwnedBy          int64         `db:"owned_by" json:"owned_by"`
	Description      db.NullString `db:"description" json:"description"`
	ColoBillingRef   db.NullString `db:"colo_billing_ref" json:"colo_billing_ref"`
	CustID           db.NullInt64  `db:"cust_id" json:"cust_id"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (PatchPanelPortHistory) TableName() string { return "patch_panel_port_history" }

// PatchPanelPortHistoryFile maps table `patch_panel_port_history_file`.
type PatchPanelPortHistoryFile struct {
	ID                      int64        `db:"id" json:"id"`
	PatchPanelPortHistoryID db.NullInt64 `db:"patch_panel_port_history_id" json:"patch_panel_port_history_id"`
	Name                    string       `db:"name" json:"name"`
	Type                    string       `db:"type" json:"type"`
	UploadedAt              db.Time      `db:"uploaded_at" json:"uploaded_at"`
	UploadedBy              string       `db:"uploaded_by" json:"uploaded_by"`
	Size                    int64        `db:"size" json:"size"`
	IsPrivate               bool         `db:"is_private" json:"is_private"`
	StorageLocation         string       `db:"storage_location" json:"storage_location"`
	CreatedAt               db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt               db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (PatchPanelPortHistoryFile) TableName() string { return "patch_panel_port_history_file" }

// Path returns the sharded storage path.
func (f *PatchPanelPortHistoryFile) Path() string { return shardedPath("ppp", f.StorageLocation) }

func shardedPath(prefix, name string) string {
	if len(name) < 2 {
		return prefix + "/" + name
	}
	return fmt.Sprintf("%s/%s/%s/%s", prefix, string(name[0]), string(name[1]), name)
}

// LocationDescription mirrors PatchPanel::locationDescription(): where in the
// rack the panel is mounted.
func (p *PatchPanel) LocationDescription() string {
	if !p.UPosition.Valid || p.UPosition.Int64 == 0 {
		return ""
	}
	loc := fmt.Sprintf("Located at U%d", p.UPosition.Int64)
	if p.Cabinet != nil && p.Cabinet.UCountsFrom.Valid {
		switch p.Cabinet.UCountsFrom.Int64 {
		case UCountsFromTop:
			loc += " (counting from the top)"
		case UCountsFromBottom:
			loc += " (counting from the bottom)"
		}
	}
	if p.MountedAt.Valid {
		if m, ok := MountedAtOptions[int(p.MountedAt.Int64)]; ok {
			loc += " at the " + strings.ToLower(m) + " of the cabinet"
		}
	}
	return loc + "."
}
