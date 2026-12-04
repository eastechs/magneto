export type User = {
    id: number;
    name: string;
    email: string;
};

export type TransferStatus =
    | 'queued'
    | 'fetching_metadata'
    | 'downloading'
    | 'scanning'
    | 'extracting'
    | 'completed'
    | 'failed'
    | 'cancelling'
    | 'cancelled'
    | 'quarantined';

export type ScanStatus = 'pending' | 'scanning' | 'clean' | 'infected' | 'skipped' | 'failed';

export type Transfer = {
    id: number;
    user_id: number;
    name: string;
    source_type: 'magnet' | 'torrent' | 'url' | 'upload';
    source: string;
    info_hash: string | null;
    status: TransferStatus;
    progress: number;
    downloaded_bytes: number;
    total_bytes: number;
    download_speed: number;
    peers: number;
    auto_extract: boolean;
    target_dir: string;
    destination_path: string | null;
    extracted_path: string | null;
    scan_status: ScanStatus;
    scan_engine: string | null;
    scan_summary: string | null;
    error_message: string | null;
    completed_at: string | null;
    created_at: string;
    updated_at: string;
};

export type VaultEntry = {
    name: string;
    path: string;
    is_dir: boolean;
    size: number;
    mod_time: string;
    extension: string;
    is_archive: boolean;
    item_count?: number;
};

export type Breadcrumb = {
    name: string;
    path: string;
};

export type DiskStats = {
    storage_path: string;
    used_bytes: number;
    free_bytes: number;
    total_bytes: number;
};

export type SharedProps = {
    name: string;
    auth?: {
        user: User | null;
    };
    status?: string | null;
};

export function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) {
        return '0 B';
    }
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const exponent = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    const value = bytes / 1024 ** exponent;
    const digits = exponent === 0 ? 0 : value >= 100 ? 0 : value >= 10 ? 1 : 2;
    return `${value.toFixed(digits)} ${units[exponent]}`;
}

export function formatSpeed(bytesPerSec: number): string {
    if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) {
        return '0 B/s';
    }
    return `${formatBytes(bytesPerSec)}/s`;
}

export function isActiveTransfer(status: TransferStatus): boolean {
    return (
        status === 'queued' ||
        status === 'fetching_metadata' ||
        status === 'downloading' ||
        status === 'scanning' ||
        status === 'extracting' ||
        status === 'cancelling'
    );
}
