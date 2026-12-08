import {
    CheckCircle2,
    ChevronDown,
    ChevronUp,
    Download,
    ExternalLink,
    FolderOpen,
    Pause,
    Play,
    X,
    XCircle,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { type DesktopDownload, formatBytes, formatSpeed } from '../types/magneto';

function formatEta(remainingBytes: number, speedBytesPerSec: number): string | null {
    if (remainingBytes <= 0 || speedBytesPerSec <= 0) {
        return null;
    }
    const seconds = Math.ceil(remainingBytes / speedBytesPerSec);
    if (seconds < 60) {
        return `${seconds}s left`;
    }
    const mins = Math.floor(seconds / 60);
    const remSec = seconds % 60;
    if (mins < 60) {
        return remSec > 0 ? `${mins}m ${remSec}s left` : `${mins}m left`;
    }
    const hours = Math.floor(mins / 60);
    const remMin = mins % 60;
    return `${hours}h ${remMin}m left`;
}

export default function DesktopDownloadsTray() {
    const desktop = typeof window !== 'undefined' ? window.magnetoDesktop : undefined;
    const [downloads, setDownloads] = useState<DesktopDownload[]>([]);
    const [collapsed, setCollapsed] = useState(false);

    useEffect(() => {
        if (!desktop?.getDownloads || !desktop?.onDownloadsChanged) {
            return;
        }
        let mounted = true;
        void desktop.getDownloads().then((initial) => {
            if (mounted && Array.isArray(initial)) {
                setDownloads(initial);
            }
        });
        const unsubscribe = desktop.onDownloadsChanged((next) => {
            if (mounted && Array.isArray(next)) {
                setDownloads(next);
            }
        });
        return () => {
            mounted = false;
            unsubscribe();
        };
    }, [desktop]);

    if (!desktop?.isDesktop || downloads.length === 0) {
        return null;
    }

    const active = downloads.filter((d) => d.state === 'progressing' || d.state === 'paused');
    const finishedCount = downloads.length - active.length;
    const totalSpeed = active.reduce((sum, d) => sum + (d.speedBytesPerSec || 0), 0);
    const revealLabel =
        desktop.platform === 'darwin'
            ? 'Show in Finder'
            : desktop.platform === 'win32'
              ? 'Show in Explorer'
              : 'Show in folder';

    return (
        <aside
            aria-label="Local file downloads"
            className="fixed bottom-4 right-4 z-40 w-[22rem] sm:w-96 overflow-hidden rounded-2xl border border-zinc-800/95 bg-zinc-900/95 shadow-2xl shadow-black/70 backdrop-blur-md"
        >
            <div className="flex items-center justify-between gap-2 border-b border-zinc-800/80 px-3.5 py-2.5">
                <button
                    type="button"
                    onClick={() => setCollapsed((prev) => !prev)}
                    className="flex min-w-0 flex-1 items-center gap-2 text-left cursor-pointer"
                >
                    {active.length > 0 ? (
                        <Download className="h-4 w-4 shrink-0 text-accent-400 animate-pulse" />
                    ) : (
                        <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
                    )}
                    <div className="min-w-0 flex-1">
                        <div className="truncate text-xs font-semibold text-zinc-100">
                            {active.length > 0
                                ? `Downloading ${active.length} ${active.length === 1 ? 'file' : 'files'}`
                                : `Downloads complete (${downloads.length})`}
                        </div>
                        {active.length > 0 && totalSpeed > 0 && (
                            <div className="text-[11px] font-medium text-accent-300">{formatSpeed(totalSpeed)}</div>
                        )}
                    </div>
                    {collapsed ? (
                        <ChevronUp className="h-4 w-4 shrink-0 text-zinc-400" />
                    ) : (
                        <ChevronDown className="h-4 w-4 shrink-0 text-zinc-400" />
                    )}
                </button>

                {finishedCount > 0 && (
                    <button
                        type="button"
                        onClick={() => desktop.downloadAction?.('clear-completed')}
                        className="rounded-md px-2 py-1 text-[11px] font-medium text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer"
                    >
                        Clear
                    </button>
                )}
            </div>

            {!collapsed && (
                <div className="max-h-72 overflow-y-auto divide-y divide-zinc-800/70">
                    {downloads.map((dl) => {
                        const isActive = dl.state === 'progressing' || dl.state === 'paused';
                        const hasTotal = dl.totalBytes > 0;
                        const pct = hasTotal ? Math.min(100, (dl.receivedBytes / dl.totalBytes) * 100) : 0;
                        const eta =
                            dl.state === 'progressing' && hasTotal
                                ? formatEta(dl.totalBytes - dl.receivedBytes, dl.speedBytesPerSec)
                                : null;

                        return (
                            <div key={dl.id} className="px-3.5 py-2.5 space-y-1.5">
                                <div className="flex items-start justify-between gap-2">
                                    <div className="min-w-0 flex-1">
                                        <div
                                            title={dl.savePath || dl.filename}
                                            className="truncate text-xs font-medium text-zinc-100"
                                        >
                                            {dl.filename}
                                        </div>
                                        <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-zinc-400">
                                            {dl.state === 'completed' ? (
                                                <span className="font-medium text-emerald-400">
                                                    Saved · {formatBytes(dl.receivedBytes || dl.totalBytes)}
                                                </span>
                                            ) : dl.state === 'cancelled' ? (
                                                <span className="text-zinc-500">Cancelled</span>
                                            ) : dl.state === 'interrupted' ? (
                                                <span className="text-red-400">Interrupted</span>
                                            ) : (
                                                <>
                                                    <span>
                                                        {hasTotal
                                                            ? `${formatBytes(dl.receivedBytes)} / ${formatBytes(dl.totalBytes)} (${Math.round(pct)}%)`
                                                            : `${formatBytes(dl.receivedBytes)} downloaded`}
                                                    </span>
                                                    {dl.state === 'paused' ? (
                                                        <span className="text-amber-300 font-medium">Paused</span>
                                                    ) : dl.speedBytesPerSec > 0 ? (
                                                        <span className="text-accent-300 font-medium">
                                                            {formatSpeed(dl.speedBytesPerSec)}
                                                        </span>
                                                    ) : null}
                                                    {eta && <span className="text-zinc-500">{eta}</span>}
                                                </>
                                            )}
                                        </div>
                                    </div>

                                    <div className="flex items-center gap-0.5 shrink-0">
                                        {dl.state === 'progressing' && (
                                            <button
                                                type="button"
                                                title="Pause download"
                                                onClick={() => desktop.downloadAction?.('pause', dl.id)}
                                                className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer"
                                            >
                                                <Pause className="h-3.5 w-3.5" />
                                            </button>
                                        )}
                                        {dl.state === 'paused' && (
                                            <button
                                                type="button"
                                                title="Resume download"
                                                onClick={() => desktop.downloadAction?.('resume', dl.id)}
                                                className="rounded-md p-1 text-accent-300 hover:bg-zinc-800 hover:text-accent-200 transition cursor-pointer"
                                            >
                                                <Play className="h-3.5 w-3.5" />
                                            </button>
                                        )}
                                        {isActive && (
                                            <button
                                                type="button"
                                                title="Cancel download"
                                                onClick={() => desktop.downloadAction?.('cancel', dl.id)}
                                                className="rounded-md p-1 text-zinc-400 hover:bg-red-500/15 hover:text-red-300 transition cursor-pointer"
                                            >
                                                <XCircle className="h-3.5 w-3.5" />
                                            </button>
                                        )}
                                        {dl.state === 'completed' && dl.savePath && (
                                            <>
                                                <button
                                                    type="button"
                                                    title={revealLabel}
                                                    onClick={() => desktop.downloadAction?.('show', dl.id)}
                                                    className="rounded-md p-1 text-zinc-300 hover:bg-zinc-800 hover:text-accent-300 transition cursor-pointer"
                                                >
                                                    <FolderOpen className="h-3.5 w-3.5" />
                                                </button>
                                                <button
                                                    type="button"
                                                    title="Open file"
                                                    onClick={() => desktop.downloadAction?.('open', dl.id)}
                                                    className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer"
                                                >
                                                    <ExternalLink className="h-3.5 w-3.5" />
                                                </button>
                                            </>
                                        )}
                                        {!isActive && (
                                            <button
                                                type="button"
                                                title="Dismiss"
                                                onClick={() => desktop.downloadAction?.('dismiss', dl.id)}
                                                className="rounded-md p-1 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200 transition cursor-pointer"
                                            >
                                                <X className="h-3.5 w-3.5" />
                                            </button>
                                        )}
                                    </div>
                                </div>

                                {isActive && (
                                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                                        {hasTotal ? (
                                            <div
                                                className={`h-full rounded-full transition-all duration-200 ${
                                                    dl.state === 'paused' ? 'bg-amber-400/70' : 'bg-accent-400'
                                                }`}
                                                style={{ width: `${Math.max(2, pct)}%` }}
                                            />
                                        ) : (
                                            <div className="h-full w-full rounded-full bg-gradient-to-r from-accent-400/20 via-accent-400 to-accent-400/20 animate-pulse" />
                                        )}
                                    </div>
                                )}
                            </div>
                        );
                    })}
                </div>
            )}
        </aside>
    );
}
