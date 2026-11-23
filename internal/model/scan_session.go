package model

import "time"

type ScanSession struct {
	ID         int
	StationID  string
	Status     string // "active" | "expired" | "closed"
	StartedBy  int
	WorkerName string
	WorkerNIK  string
	StartedAt  time.Time
	ExpiresAt  time.Time
	ClosedAt   *time.Time
}

type ScanSessionItem struct {
	ID            int    `json:"id"`
	ScanSessionID int    `json:"scan_session_id"`
	SparepartID   int    `json:"sparepart_id"`
	NamaItem      string `json:"nama_item"`
	KodeOracle    string `json:"kode_oracle"`
	Jumlah        int    `json:"jumlah"`
	Lokasi        string `json:"lokasi"`
	Stok          *int   `json:"stok"`
}
