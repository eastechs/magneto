package models

import "time"

// Retired rows retain the share generation even after the transfer is deleted.
type QuarantineEntry struct {
	ID           int64     `json:"id"`
	TransferID   int64     `json:"transfer_id"`
	OriginalPath string    `json:"original_path"`
	PathKey      string    `json:"path_key"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (QuarantineEntry) Table() string { return "quarantine_entries" }
