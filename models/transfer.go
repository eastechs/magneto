package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
)

const (
	SourceMagnet  = "magnet"
	SourceTorrent = "torrent"
	SourceURL     = "url"
	SourceUpload  = "upload"
	SourceMedia   = "media"

	TransferQueued           = "queued"
	TransferFetchingMetadata = "fetching_metadata"
	TransferDownloading      = "downloading"
	TransferScanning         = "scanning"
	TransferExtracting       = "extracting"
	TransferCompleted        = "completed"
	TransferFailed           = "failed"
	TransferCancelling       = "cancelling"
	TransferCancelled        = "cancelled"
	TransferQuarantined      = "quarantined"

	ScanPending   = "pending"
	ScanScanning  = "scanning"
	ScanClean     = "clean"
	ScanInfected  = "infected"
	ScanPartial   = "partial"
	ScanSegmented = "segmented"
	ScanSkipped   = "skipped"
	ScanFailed    = "failed"
)

type Transfer struct {
	ID                        int64      `json:"id"`
	UserID                    int64      `json:"user_id"`
	Name                      string     `json:"name"`
	SourceType                string     `json:"source_type"`
	Source                    string     `json:"source"`
	InfoHash                  *string    `json:"info_hash"`
	Status                    string     `json:"status" db:",default"`
	Progress                  float64    `json:"progress" db:",default"`
	DownloadedBytes           int64      `json:"downloaded_bytes" db:",default"`
	TotalBytes                int64      `json:"total_bytes" db:",default"`
	DownloadSpeed             int64      `json:"download_speed" db:",default"`
	Peers                     int        `json:"peers" db:",default"`
	AutoExtract               bool       `json:"auto_extract" db:",default"`
	DeleteArchiveAfterExtract bool       `json:"delete_archive_after_extract" db:",default"`
	TargetDir                 string     `json:"target_dir" db:",default"`
	MediaFormat               string     `json:"media_format" db:",default"`
	RSSFeedID                 *int64     `json:"rss_feed_id"`
	DestinationPath           *string    `json:"destination_path"`
	ExtractedPath             *string    `json:"extracted_path"`
	SelectedFiles             *string    `json:"selected_files"`
	TorrentFiles              *string    `json:"torrent_files"`
	ScanStatus                string     `json:"scan_status" db:",default"`
	ScanEngine                *string    `json:"scan_engine"`
	ScanSummary               *string    `json:"scan_summary"`
	ErrorMessage              *string    `json:"error_message"`
	CompletedAt               *time.Time `json:"completed_at"`
	CreatedAt                 time.Time  `json:"created_at"`
	UpdatedAt                 time.Time  `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (t Transfer) IsRescanning() bool {
	return (t.Status == TransferCompleted || t.Status == TransferQuarantined) && t.ScanStatus == ScanScanning
}

func (t Transfer) IsActive() bool {
	if t.IsRescanning() {
		return true
	}
	switch t.Status {
	case TransferQueued, TransferFetchingMetadata, TransferDownloading, TransferScanning, TransferExtracting, TransferCancelling:
		return true
	default:
		return false
	}
}

func ManageTransfer(transfer *Transfer) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user != nil && user.ID == transfer.UserID)
	}
}
