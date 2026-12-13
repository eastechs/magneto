export type AccentTheme =
    | 'sky'
    | 'cyan'
    | 'teal'
    | 'emerald'
    | 'indigo'
    | 'violet'
    | 'pink'
    | 'rose'
    | 'amber'
    | 'orange';

export const ACCENT_THEMES: { id: AccentTheme; label: string; swatch: string }[] = [
    { id: 'orange', label: 'Orange', swatch: '#fb923c' },
    { id: 'amber', label: 'Amber', swatch: '#fbbf24' },
    { id: 'sky', label: 'Sky', swatch: '#38bdf8' },
    { id: 'cyan', label: 'Cyan', swatch: '#22d3ee' },
    { id: 'teal', label: 'Teal', swatch: '#2dd4bf' },
    { id: 'emerald', label: 'Emerald', swatch: '#34d399' },
    { id: 'indigo', label: 'Indigo', swatch: '#818cf8' },
    { id: 'violet', label: 'Violet', swatch: '#a78bfa' },
    { id: 'pink', label: 'Pink', swatch: '#f472b6' },
    { id: 'rose', label: 'Rose', swatch: '#fb7185' },
];

export function applyAccentTheme(theme?: string | null): AccentTheme {
    const valid = ACCENT_THEMES.find((t) => t.id === theme)?.id ?? 'orange';
    if (typeof document !== 'undefined') {
        document.documentElement.dataset.theme = valid;
    }
    try {
        localStorage.setItem('magneto.theme', valid);
    } catch {
        // Ignore storage restrictions
    }
    if (typeof window !== 'undefined') {
        window.magnetoDesktop?.setTheme?.(valid);
    }
    return valid;
}

export type User = {
    id: number;
    name: string;
    email: string;
    api_token_prefix: string | null;
    theme?: AccentTheme;
    trash_enabled?: boolean;
    disk_display_format?: 'simple' | 'detailed';
    disk_display_type?: 'free' | 'used';
    notify_on_complete?: boolean;
    webhook_url?: string | null;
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

export type ScanStatus = 'pending' | 'scanning' | 'clean' | 'segmented' | 'partial' | 'infected' | 'skipped' | 'failed';

export type TorrentFile = {
    path: string;
    length: number;
    selected?: boolean;
};

export type Transfer = {
    id: number;
    user_id: number;
    name: string;
    source_type: 'magnet' | 'torrent' | 'url' | 'upload' | 'media';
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
    media_format: string;
    rss_feed_id: number | null;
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
    trash_bytes?: number;
    free_bytes: number;
    total_bytes: number;
};

export type TrashItem = {
    id: number;
    user_id: number;
    original_path: string;
    name: string;
    trash_key: string;
    is_dir: boolean;
    size_bytes: number;
    deleted_at: string;
    expires_at: string;
};

export type SharedProps = {
    name: string;
    auth?: {
        user: User | null;
    };
    status?: string | null;
    csrfToken?: string;
    storage?: DiskStats;
    scannerEngine?: string;
    autoExtractDefault?: boolean;
    vaultFolders?: string[];
    activeTransfersCount?: number;
    trashCount?: number;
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

export type RSSFeed = {
    id: number;
    user_id: number;
    name: string;
    url: string;
    target_dir: string;
    only_new: boolean;
    prune_oldest_on_low_space: boolean;
    include_keywords: string;
    exclude_keywords: string;
    auto_extract: boolean;
    delete_archive_after_extract: boolean;
    use_ytdlp: boolean;
    media_format: string;
    paused: boolean;
    initialized: boolean;
    items_matched: number;
    last_checked_at: string | null;
    last_error: string | null;
    created_at: string;
    updated_at: string;
};

export function looksLikeMediaUrl(raw: string): boolean {
    const hosts = [
        'youtube.com',
        'youtu.be',
        'vimeo.com',
        'twitch.tv',
        'tiktok.com',
        'instagram.com',
        'soundcloud.com',
        'dailymotion.com',
        'rumble.com',
        'bilibili.com',
        'loom.com',
        'bandcamp.com',
    ];
    return raw
        .split('\n')
        .map((s) => s.trim())
        .some((line) => {
            try {
                const u = new URL(line);
                const host = u.hostname.toLowerCase().replace(/^(www\.|m\.)/, '');
                return hosts.some((h) => host === h || host.endsWith(`.${h}`));
            } catch {
                return false;
            }
        });
}

export function getXsrfToken(): string {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}

export type DesktopDownloadState = 'progressing' | 'paused' | 'completed' | 'cancelled' | 'interrupted';

export type DesktopDownload = {
    id: string;
    filename: string;
    savePath: string;
    receivedBytes: number;
    totalBytes: number;
    speedBytesPerSec: number;
    state: DesktopDownloadState;
    startedAt: number;
    finishedAt: number | null;
};

export type DesktopDownloadAction = 'pause' | 'resume' | 'cancel' | 'dismiss' | 'clear-completed' | 'show' | 'open';

export type MagnetoDesktopBridge = {
    isDesktop: boolean;
    platform: string;
    setActiveCount: (count: number) => void;
    setTheme?: (theme: AccentTheme) => void;
    notify?: (payload: { title: string; body: string; route?: string }) => void;
    setApiToken?: (
        token: string,
    ) => Promise<{ ok: boolean; message?: string; mcpStatus?: { running: boolean; url: string | null } }>;
    openServerSettings: () => void;
    openMcpSettings?: () => void;
    onOpenNewTransfer: (cb: () => void) => () => void;
    onOpenMagnet: (cb: (magnetUrl: string) => void) => () => void;
    onOpenTorrent: (cb: (payload: { name: string; base64: string }) => void) => () => void;
    getDownloads?: () => Promise<DesktopDownload[]>;
    onDownloadsChanged?: (cb: (downloads: DesktopDownload[]) => void) => () => void;
    downloadAction?: (action: DesktopDownloadAction, id?: string) => void;
};

declare global {
    interface Window {
        magnetoDesktop?: MagnetoDesktopBridge;
    }
}
