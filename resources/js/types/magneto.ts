export type User = {
    id: number;
    name: string;
    email: string;
    api_token_prefix: string | null;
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

export type TorrentFile = {
    path: string;
    length: number;
    selected?: boolean;
};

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
    delete_archive_after_extract: boolean;
    target_dir: string;
    destination_path: string | null;
    extracted_path: string | null;
    selected_files: string | null;
    torrent_files: string | null;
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
    storage?: DiskStats;
    scannerEngine?: string;
    autoExtractDefault?: boolean;
    vaultFolders?: string[];
    activeTransfersCount?: number;
    errors?: Record<string, string>;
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

export type PreviewKind = 'video' | 'audio' | 'image' | 'pdf' | 'text' | null;

export function getPreviewKind(ext: string): PreviewKind {
    const lower = ext.toLowerCase();
    if (['mp4', 'webm', 'mov', 'm4v', 'ogv'].includes(lower)) {
        return 'video';
    }
    if (['mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac'].includes(lower)) {
        return 'audio';
    }
    if (['jpg', 'jpeg', 'png', 'gif', 'webp', 'svg', 'avif'].includes(lower)) {
        return 'image';
    }
    if (lower === 'pdf') {
        return 'pdf';
    }
    if (['txt', 'md', 'json', 'csv', 'log', 'xml', 'yaml', 'yml', 'nfo', 'srt', 'vtt'].includes(lower)) {
        return 'text';
    }
    return null;
}

export function getXsrfToken(): string {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}
