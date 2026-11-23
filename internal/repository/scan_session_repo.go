package repository

import (
	"context"
	"time"

	"sparepart-mgmt/internal/config"
	"sparepart-mgmt/internal/model"
)

// ---------------------------------------------------------------------
// Session lifecycle
// ---------------------------------------------------------------------

func CreateScanSession(stationID string, userID int, workerName, workerNIK string, expiresAt time.Time) (int, error) {
	var newID int
	err := config.DB.QueryRow(context.Background(),
		`INSERT INTO scan_sessions (station_id, status, started_by, worker_name, worker_nik, expires_at)
		 VALUES ($1, 'active', $2, $3, $4, $5)
		 RETURNING id`,
		stationID, userID, workerName, workerNIK, expiresAt,
	).Scan(&newID)
	return newID, err
}

func GetActiveScanSession(stationID string) (*model.ScanSession, error) {
	s := &model.ScanSession{}
	row := config.DB.QueryRow(context.Background(),
		`SELECT id, station_id, status, started_by, worker_name, worker_nik, started_at, expires_at, closed_at
		 FROM scan_sessions
		 WHERE station_id = $1 AND status = 'active'`, stationID)
	err := row.Scan(&s.ID, &s.StationID, &s.Status, &s.StartedBy, &s.WorkerName, &s.WorkerNIK, &s.StartedAt, &s.ExpiresAt, &s.ClosedAt)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// GetActiveOrExpiredScanSession returns whichever unresolved session exists
// for this station (active or expired but not yet submitted/discarded).
func GetActiveOrExpiredScanSession(stationID string) (*model.ScanSession, error) {
	s := &model.ScanSession{}
	row := config.DB.QueryRow(context.Background(),
		`SELECT id, station_id, status, started_by, worker_name, worker_nik, started_at, expires_at, closed_at
		 FROM scan_sessions
		 WHERE station_id = $1 AND status IN ('active', 'expired')
		 ORDER BY started_at DESC
		 LIMIT 1`, stationID)
	err := row.Scan(&s.ID, &s.StationID, &s.Status, &s.StartedBy, &s.WorkerName, &s.WorkerNIK, &s.StartedAt, &s.ExpiresAt, &s.ClosedAt)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func GetScanSessionByID(id int) (*model.ScanSession, error) {
	s := &model.ScanSession{}
	row := config.DB.QueryRow(context.Background(),
		`SELECT id, station_id, status, started_by, worker_name, worker_nik, started_at, expires_at, closed_at
		 FROM scan_sessions WHERE id = $1`, id)
	err := row.Scan(&s.ID, &s.StationID, &s.Status, &s.StartedBy, &s.WorkerName, &s.WorkerNIK, &s.StartedAt, &s.ExpiresAt, &s.ClosedAt)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func MarkScanSessionExpired(id int) error {
	_, err := config.DB.Exec(context.Background(),
		`UPDATE scan_sessions SET status = 'expired' WHERE id = $1 AND status = 'active'`, id)
	return err
}

func CloseScanSession(id int) error {
	_, err := config.DB.Exec(context.Background(),
		`UPDATE scan_sessions SET status = 'closed', closed_at = NOW() WHERE id = $1`, id)
	return err
}

func DeleteScanSession(id int) error {
	_, err := config.DB.Exec(context.Background(),
		`DELETE FROM scan_sessions WHERE id = $1`, id) // cascades to scan_session_items
	return err
}

// ---------------------------------------------------------------------
// Session items
// ---------------------------------------------------------------------

func GetScanSessionItems(sessionID int) ([]model.ScanSessionItem, error) {
	rows, err := config.DB.Query(context.Background(),
		`SELECT si.id, si.scan_session_id, si.sparepart_id,
		        COALESCE(sp.nama_item, si.nama_item_snapshot, ''),
		        COALESCE(sp.kode_oracle, si.kode_oracle_snapshot, ''),
		        si.jumlah, COALESCE(si.lokasi, ''), sp.stok
		 FROM scan_session_items si
		 LEFT JOIN spareparts sp ON sp.id = si.sparepart_id AND sp.deleted_at IS NULL
		 WHERE si.scan_session_id = $1
		 ORDER BY si.id ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.ScanSessionItem
	for rows.Next() {
		var it model.ScanSessionItem
		if err := rows.Scan(&it.ID, &it.ScanSessionID, &it.SparepartID,
			&it.NamaItem, &it.KodeOracle, &it.Jumlah, &it.Lokasi, &it.Stok); err != nil {
			return nil, err
		}
		list = append(list, it)
	}
	return list, nil
}

func GetScanSessionItemByID(itemID int) (*model.ScanSessionItem, error) {
	it := &model.ScanSessionItem{}
	row := config.DB.QueryRow(context.Background(),
		`SELECT si.id, si.scan_session_id, si.sparepart_id,
		        COALESCE(sp.nama_item, si.nama_item_snapshot, ''),
		        COALESCE(sp.kode_oracle, si.kode_oracle_snapshot, ''),
		        si.jumlah, COALESCE(si.lokasi, ''), sp.stok
		 FROM scan_session_items si
		 LEFT JOIN spareparts sp ON sp.id = si.sparepart_id AND sp.deleted_at IS NULL
		 WHERE si.id = $1`, itemID)
	err := row.Scan(&it.ID, &it.ScanSessionID, &it.SparepartID,
		&it.NamaItem, &it.KodeOracle, &it.Jumlah, &it.Lokasi, &it.Stok)
	if err != nil {
		return nil, err
	}
	return it, nil
}

// UpsertScanSessionItem adds a new row for this sparepart in the session,
// or increments jumlah if it already exists. Returns the resulting item.
func UpsertScanSessionItem(sessionID int, sp *model.Sparepart) (*model.ScanSessionItem, bool, error) {
	ctx := context.Background()

	var existingID int
	err := config.DB.QueryRow(ctx,
		`SELECT id FROM scan_session_items WHERE scan_session_id = $1 AND sparepart_id = $2`,
		sessionID, sp.ID,
	).Scan(&existingID)

	if err == nil {
		var beforeQty int
		config.DB.QueryRow(ctx, `SELECT jumlah FROM scan_session_items WHERE id = $1`, existingID).Scan(&beforeQty)

		_, err = config.DB.Exec(ctx,
			`UPDATE scan_session_items SET jumlah = LEAST(jumlah + 1, $1) WHERE id = $2`,
			sp.Stok, existingID)
		if err != nil {
			return nil, false, err
		}
		item, err := GetScanSessionItemByID(existingID)
		wasCapped := beforeQty >= sp.Stok
		return item, wasCapped, err
	}

	var newID int
	err = config.DB.QueryRow(ctx,
		`INSERT INTO scan_session_items
		 (scan_session_id, sparepart_id, nama_item_snapshot, kode_oracle_snapshot, jumlah, lokasi)
		 VALUES ($1, $2, $3, $4, 1, $5)
		 RETURNING id`,
		sessionID, sp.ID, sp.NamaItem, sp.KodeOracle, sp.Lokasi,
	).Scan(&newID)
	if err != nil {
		return nil, false, err
	}
	item, err := GetScanSessionItemByID(newID)
	return item, false, err
}

func UpdateScanSessionItemQty(itemID, jumlah int) error {
	_, err := config.DB.Exec(context.Background(),
		`UPDATE scan_session_items SET jumlah = $1 WHERE id = $2`, jumlah, itemID)
	return err
}

func DeleteScanSessionItem(itemID int) error {
	_, err := config.DB.Exec(context.Background(),
		`DELETE FROM scan_session_items WHERE id = $1`, itemID)
	return err
}
