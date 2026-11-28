package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Create / update / delete for virtual, physical and VLAN interfaces and
// sFlow receivers (upstream VirtualInterface / PhysicalInterface /
// VlanInterface / SflowReceiver models).

// CreateVirtualInterface inserts a VI.
func (r *InterfaceRepo) CreateVirtualInterface(ctx context.Context, v *models.VirtualInterface) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO virtualinterface (custid, name, description, mtu, channelgroup, trunk, lag_framing, fastlacp, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, v.CustID, v.Name, v.Description, v.MTU, v.ChannelGroup, v.Trunk, v.LagFraming, v.FastLacp, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	v.ID = id
	return nil
}

// UpdateVirtualInterface persists a VI.
func (r *InterfaceRepo) UpdateVirtualInterface(ctx context.Context, v *models.VirtualInterface) error {
	_, err := r.db.ExecContext(ctx, `UPDATE virtualinterface SET custid=?, name=?, description=?, mtu=?, channelgroup=?, trunk=?, lag_framing=?, fastlacp=?, updated_at=? WHERE id=?`,
		v.CustID, v.Name, v.Description, v.MTU, v.ChannelGroup, v.Trunk, v.LagFraming, v.FastLacp, db.Now(), v.ID)
	return err
}

// DeleteVirtualInterface removes a VI and everything below it (PIs, VLIs,
// sFlow receivers, configured MACs) — upstream relies on FK cascades.
func (r *InterfaceRepo) DeleteVirtualInterface(ctx context.Context, id int64) error {
	_, _ = r.db.ExecContext(ctx, "DELETE l2address FROM l2address JOIN vlaninterface ON vlaninterface.id = l2address.vlan_interface_id WHERE vlaninterface.virtualinterfaceid = ?", id)
	_, _ = r.db.ExecContext(ctx, "DELETE FROM sflow_receiver WHERE virtual_interface_id = ?", id)
	_, _ = r.db.ExecContext(ctx, "DELETE FROM vlaninterface WHERE virtualinterfaceid = ?", id)
	_, _ = r.db.ExecContext(ctx, "DELETE FROM physicalinterface WHERE virtualinterfaceid = ?", id)
	_, err := r.db.ExecContext(ctx, "DELETE FROM virtualinterface WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete virtual interface %d: %w", id, err)
	}
	return nil
}

// CreatePhysicalInterface inserts a PI.
func (r *InterfaceRepo) CreatePhysicalInterface(ctx context.Context, p *models.PhysicalInterface) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO physicalinterface (switchportid, virtualinterfaceid, status, speed, duplex, rate_limit, notes, fanout_physical_interface_id, autoneg, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, p.SwitchPortID, p.VirtualInterfaceID, p.Status, p.Speed, p.Duplex, p.RateLimit, p.Notes, p.FanoutPhysicalInterfaceID, p.Autoneg, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	p.ID = id
	return nil
}

// UpdatePhysicalInterface persists a PI.
func (r *InterfaceRepo) UpdatePhysicalInterface(ctx context.Context, p *models.PhysicalInterface) error {
	_, err := r.db.ExecContext(ctx, `UPDATE physicalinterface SET switchportid=?, virtualinterfaceid=?, status=?, speed=?, duplex=?, rate_limit=?, notes=?, fanout_physical_interface_id=?, autoneg=?, updated_at=? WHERE id=?`,
		p.SwitchPortID, p.VirtualInterfaceID, p.Status, p.Speed, p.Duplex, p.RateLimit, p.Notes, p.FanoutPhysicalInterfaceID, p.Autoneg, db.Now(), p.ID)
	return err
}

// DeletePhysicalInterface removes a PI.
func (r *InterfaceRepo) DeletePhysicalInterface(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM physicalinterface WHERE id = ?", id)
	return err
}

// PhysicalInterfaceByID loads a PI.
func (r *InterfaceRepo) PhysicalInterfaceByID(ctx context.Context, id int64) (*models.PhysicalInterface, error) {
	var p models.PhysicalInterface
	if err := get(ctx, r.db, &p, "SELECT * FROM physicalinterface WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &p, nil
}

// VlanInterfaceColumns are the writable vlaninterface columns in model order.
var vliInsert = `INSERT INTO vlaninterface (ipv4addressid, ipv6addressid, virtualinterfaceid, vlanid, ipv4enabled, ipv4hostname, ipv6enabled, ipv6hostname, mcastenabled,
	irrdbfilter, bgpmd5secret, ipv4bgpmd5secret, ipv6bgpmd5secret, ipv4maxbgpprefix, ipv6maxbgpprefix, rsclient, ipv4canping, ipv6canping, ipv4monitorrcbgp, ipv6monitorrcbgp,
	as112client, busyhost, notes, rsmorespecifics, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
var vliArgs = func(v *models.VlanInterface, now any) []any {
	return []any{v.IPv4AddressID, v.IPv6AddressID, v.VirtualInterfaceID, v.VlanID, v.IPv4Enabled, v.IPv4Hostname, v.IPv6Enabled, v.IPv6Hostname, v.McastEnabled,
		v.IrrdbFilter, v.Bgpmd5secret, v.IPv4Bgpmd5secret, v.IPv6Bgpmd5secret, v.IPv4MaxBgpPrefix, v.IPv6MaxBgpPrefix, v.RSClient, v.IPv4CanPing, v.IPv6CanPing, v.IPv4MonitorRCBGP, v.IPv6MonitorRCBGP,
		v.AS112Client, v.BusyHost, v.Notes, v.RSMoreSpecifics, now, now}
}

// CreateVlanInterface inserts a VLI.
func (r *InterfaceRepo) CreateVlanInterface(ctx context.Context, v *models.VlanInterface) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, vliInsert, vliArgs(v, now)...)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	v.ID = id
	return nil
}

var vliUpdate = `UPDATE vlaninterface SET ipv4addressid=?, ipv6addressid=?, virtualinterfaceid=?, vlanid=?, ipv4enabled=?, ipv4hostname=?, ipv6enabled=?, ipv6hostname=?, mcastenabled=?,
	irrdbfilter=?, bgpmd5secret=?, ipv4bgpmd5secret=?, ipv6bgpmd5secret=?, ipv4maxbgpprefix=?, ipv6maxbgpprefix=?, rsclient=?, ipv4canping=?, ipv6canping=?, ipv4monitorrcbgp=?, ipv6monitorrcbgp=?,
	as112client=?, busyhost=?, notes=?, rsmorespecifics=?, updated_at=? WHERE id=?`

func vliUpdateArgs(v *models.VlanInterface, now any) []any {
	return []any{v.IPv4AddressID, v.IPv6AddressID, v.VirtualInterfaceID, v.VlanID, v.IPv4Enabled, v.IPv4Hostname, v.IPv6Enabled, v.IPv6Hostname, v.McastEnabled,
		v.IrrdbFilter, v.Bgpmd5secret, v.IPv4Bgpmd5secret, v.IPv6Bgpmd5secret, v.IPv4MaxBgpPrefix, v.IPv6MaxBgpPrefix, v.RSClient, v.IPv4CanPing, v.IPv6CanPing, v.IPv4MonitorRCBGP, v.IPv6MonitorRCBGP,
		v.AS112Client, v.BusyHost, v.Notes, v.RSMoreSpecifics, now, v.ID}
}

// UpdateVlanInterface persists a VLI.
func (r *InterfaceRepo) UpdateVlanInterface(ctx context.Context, v *models.VlanInterface) error {
	_, err := r.db.ExecContext(ctx, vliUpdate, vliUpdateArgs(v, db.Now())...)
	return err
}

// DeleteVlanInterface removes a VLI (and its configured MACs / sFlow receivers).
func (r *InterfaceRepo) DeleteVlanInterface(ctx context.Context, id int64) error {
	_, _ = r.db.ExecContext(ctx, "DELETE FROM l2address WHERE vlan_interface_id = ?", id)
	_, _ = r.db.ExecContext(ctx, "UPDATE sflow_receiver SET virtual_interface_id = NULL WHERE virtual_interface_id IN (SELECT virtualinterfaceid FROM vlaninterface WHERE id = ?)", id)
	_, err := r.db.ExecContext(ctx, "DELETE FROM vlaninterface WHERE id = ?", id)
	return err
}

// CopyLayer2Addresses duplicates the configured MACs of one VLI onto another.
func (r *InterfaceRepo) CopyLayer2Addresses(ctx context.Context, from, to int64) error {
	_, err := r.db.ExecContext(ctx, "INSERT INTO l2address (vlan_interface_id, mac, firstseen, lastseen, created_at, updated_at) SELECT ?, mac, firstseen, lastseen, ?, ? FROM l2address WHERE vlan_interface_id = ?", to, db.Now(), db.Now(), from)
	return err
}

// SflowReceivers lists sFlow receivers, optionally for a VI.
func (r *InterfaceRepo) SflowReceivers(ctx context.Context, viID int64) ([]models.SflowReceiver, error) {
	var out []models.SflowReceiver
	q := "SELECT * FROM sflow_receiver"
	args := []any{}
	if viID != 0 {
		q += " WHERE virtual_interface_id = ?"
		args = append(args, viID)
	}
	err := selectRows(ctx, r.db, &out, q+" ORDER BY id", args...)
	return out, err
}

// CreateSflowReceiver inserts a receiver.
func (r *InterfaceRepo) CreateSflowReceiver(ctx context.Context, s *models.SflowReceiver) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO sflow_receiver (virtual_interface_id, dst_ip, dst_port, created_at, updated_at) VALUES (?,?,?,?,?)", s.VirtualInterfaceID, s.DstIP, s.DstPort, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	s.ID = id
	return nil
}

// UpdateSflowReceiver persists a receiver.
func (r *InterfaceRepo) UpdateSflowReceiver(ctx context.Context, s *models.SflowReceiver) error {
	_, err := r.db.ExecContext(ctx, "UPDATE sflow_receiver SET virtual_interface_id=?, dst_ip=?, dst_port=?, updated_at=? WHERE id=?", s.VirtualInterfaceID, s.DstIP, s.DstPort, db.Now(), s.ID)
	return err
}

// DeleteSflowReceiver removes a receiver.
func (r *InterfaceRepo) DeleteSflowReceiver(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sflow_receiver WHERE id = ?", id)
	return err
}

// SflowReceiverByID loads a receiver.
func (r *InterfaceRepo) SflowReceiverByID(ctx context.Context, id int64) (*models.SflowReceiver, error) {
	var s models.SflowReceiver
	if err := get(ctx, r.db, &s, "SELECT * FROM sflow_receiver WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &s, nil
}

// AddressInUseByOtherVLI reports whether the address is assigned to a VLAN interface.
func (r *InterfaceRepo) AddressInUseByOtherVLI(ctx context.Context, protocol, addrID int64) (bool, error) {
	col := models.AddressColumn(int(protocol))
	var n int
	err := r.db.GetContext(ctx, &n, "SELECT COUNT(*) FROM vlaninterface WHERE "+col+" = ?", addrID)
	return n > 0, err
}

// Tx is a unit-of-work wrapper for the wizard (create VI + PI + VLI atomically).
type Tx struct {
	tx *sqlx.Tx
}

// BeginTx starts a transaction.
func (s *Store) BeginTx(ctx context.Context) (*Tx, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// Commit commits.
func (t *Tx) Commit() error { return t.tx.Commit() }

// Rollback rolls back.
func (t *Tx) Rollback() error { return t.tx.Rollback() }

// Exec runs a statement inside the transaction.
func (t *Tx) Exec(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, q, args...)
}

// Get scans one row inside the transaction.
func (t *Tx) Get(ctx context.Context, dest any, q string, args ...any) error {
	return t.tx.GetContext(ctx, dest, q, args...)
}

// CreateVI inserts a virtual interface inside the transaction.
func (t *Tx) CreateVI(ctx context.Context, v *models.VirtualInterface) error {
	now := db.Now()
	res, err := t.tx.ExecContext(ctx, `INSERT INTO virtualinterface (custid, name, description, mtu, channelgroup, trunk, lag_framing, fastlacp, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, v.CustID, v.Name, v.Description, v.MTU, v.ChannelGroup, v.Trunk, v.LagFraming, v.FastLacp, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	v.ID = id
	return nil
}

// CreatePI inserts a physical interface inside the transaction.
func (t *Tx) CreatePI(ctx context.Context, p *models.PhysicalInterface) error {
	now := db.Now()
	res, err := t.tx.ExecContext(ctx, `INSERT INTO physicalinterface (switchportid, virtualinterfaceid, status, speed, duplex, rate_limit, notes, fanout_physical_interface_id, autoneg, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, p.SwitchPortID, p.VirtualInterfaceID, p.Status, p.Speed, p.Duplex, p.RateLimit, p.Notes, p.FanoutPhysicalInterfaceID, p.Autoneg, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	p.ID = id
	return nil
}

// CreateVLI inserts a VLAN interface inside the transaction.
func (t *Tx) CreateVLI(ctx context.Context, v *models.VlanInterface) error {
	now := db.Now()
	res, err := t.tx.ExecContext(ctx, vliInsert, vliArgs(v, now)...)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	v.ID = id
	return nil
}

// UpdateVLI persists a VLAN interface inside the transaction.
func (t *Tx) UpdateVLI(ctx context.Context, v *models.VlanInterface) error {
	_, err := t.tx.ExecContext(ctx, vliUpdate, vliUpdateArgs(v, db.Now())...)
	return err
}

// EnsureAddress finds or creates ip in the VLAN's pool and returns its id.
func (t *Tx) EnsureAddress(ctx context.Context, vlanID int64, protocol int, address string) (int64, error) {
	tbl := models.AddressTable(protocol)
	var id int64
	if err := t.tx.GetContext(ctx, &id, fmt.Sprintf("SELECT id FROM %s WHERE vlanid = ? AND address = ?", tbl), vlanID, address); err == nil {
		return id, nil
	}
	now := db.Now()
	res, err := t.tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s (vlanid, address, created_at, updated_at) VALUES (?,?,?,?)", tbl), vlanID, address, now, now)
	if err != nil {
		return 0, err
	}
	id, _ = res.LastInsertId()
	return id, nil
}
