import { Head, Link, router, usePoll } from '@inertiajs/react';
import {
    AlertTriangle,
    CheckCheck,
    Download,
    FileArchive,
    FileUp,
    FolderOpen,
    Globe,
    Magnet,
    Plus,
    RefreshCw,
    ShieldCheck,
    Trash2,
    Users,
    Video,
    XCircle,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { Button, Card, ScanStatusBadge, TransferStatusBadge } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import { type Transfer, formatBytes, formatSpeed, isActiveTransfer } from '../../types/magneto';

type Props = {
    transfers: Transfer[];
};

export default function Index({ transfers }: Props) {
    const [newTransferOpen, setNewTransferOpen] = useState(false);
    const [initialMagnet, setInitialMagnet] = useState('');

    // Open New Transfer modal automatically when invoked via browser magnet: protocol handler...
    useEffect(() => {
        const params = new URLSearchParams(window.location.search);
        const magnet = params.get('magnet');
        if (magnet) {
            setInitialMagnet(magnet);
            setNewTransferOpen(true);
            window.history.replaceState({}, '', '/transfers');
        }
    }, []);

    const activeTransfers = transfers.filter((t) => isActiveTransfer(t.status) || t.scan_status === 'scanning');
    const completedCount = transfers.filter((t) => t.status === 'completed' && t.scan_status !== 'scanning').length;
    const finishedClearableCount = transfers.filter(
        (t) => !isActiveTransfer(t.status) && t.status !== 'quarantined' && t.scan_status !== 'scanning',
    ).length;
    const totalSpeed = activeTransfers.reduce((sum, t) => sum + (t.download_speed || 0), 0);

    const { start, stop } = usePoll(
        2000,
        { only: ['transfers', 'storage', 'activeTransfersCount'] },
        { autoStart: false },
    );

    useEffect(() => {
        if (activeTransfers.length > 0) {
            start();
        } else {
            stop();
        }
    }, [activeTransfers.length, start, stop]);

    function handleDelete(transfer: Transfer, deleteFiles: boolean) {
        const suffix =
            transfer.scan_status === 'scanning' && !isActiveTransfer(transfer.status)
                ? '?cancel_scan=1'
                : deleteFiles
                  ? '?delete_files=1'
                  : '';
        router.delete(`/transfers/${transfer.id}${suffix}`, { preserveScroll: true });
    }

    function handleRetry(transfer: Transfer) {
        router.post(`/transfers/${transfer.id}/retry`, {}, { preserveScroll: true });
    }

    function handleRescan(transfer: Transfer) {
        const release = transfer.status === 'quarantined' && transfer.scan_status === 'segmented';
        router.post(
            `/transfers/${transfer.id}/scan${release ? '?release_sections=1' : ''}`,
            {},
            { preserveScroll: true },
        );
    }

    function handleClearFinished() {
        router.post('/transfers/clear-completed', {}, { preserveScroll: true });
    }

    return (
        <AppLayout
            activeNav="transfers"
            externalNewTransferOpen={newTransferOpen}
            onExternalNewTransferClose={() => {
                setNewTransferOpen(false);
                setInitialMagnet('');
            }}
            initialMagnetSource={initialMagnet}
        >
            <Head title="Transfers · Magneto" />

            <div className="space-y-6">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between border-b border-zinc-800/80 pb-4">
                    <div>
                        <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">Transfers</h1>
                        <p className="mt-1 text-sm text-zinc-400">
                            Live download queue, threat scanning, and archive extraction status.
                        </p>
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                        <span className="rounded-lg border border-zinc-800 bg-zinc-900/80 px-3 py-1.5 text-zinc-300">
                            Active: <strong className="text-accent-300">{activeTransfers.length}</strong>
                        </span>
                        <span className="rounded-lg border border-zinc-800 bg-zinc-900/80 px-3 py-1.5 text-zinc-300">
                            Ready: <strong className="text-emerald-300">{completedCount}</strong>
                        </span>
                        {totalSpeed > 0 && (
                            <span className="rounded-lg border border-accent-400/30 bg-accent-400/10 px-3 py-1.5 text-accent-300 font-medium">
                                {formatSpeed(totalSpeed)}
                            </span>
                        )}
                        {finishedClearableCount > 0 && (
                            <Button type="button" variant="secondary" size="sm" onClick={handleClearFinished}>
                                <CheckCheck className="h-3.5 w-3.5" />
                                Clear finished
                            </Button>
                        )}
                    </div>
                </div>

                {transfers.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Magnet className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">No transfers yet</h2>
                        <p className="mt-1 text-sm text-zinc-500 max-w-md mx-auto">
                            Paste magnet links, upload .torrent files, or add direct URLs to fetch files straight onto
                            your server.
                        </p>
                        <div className="mt-5">
                            <Button type="button" variant="primary" onClick={() => setNewTransferOpen(true)}>
                                <Plus className="h-4 w-4" />
                                New Transfer
                            </Button>
                        </div>
                    </Card>
                ) : (
                    <div className="space-y-3">
                        {transfers.map((transfer) => {
                            const active = isActiveTransfer(transfer.status) || transfer.scan_status === 'scanning';
                            const openTarget = transfer.extracted_path || transfer.destination_path || '';
                            const openHref = openTarget ? `/files?path=${encodeURIComponent(openTarget)}` : '/files';

                            return (
                                <Card key={transfer.id} className="p-4 sm:p-5">
                                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                                        <div className="min-w-0 flex-1 space-y-1.5">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <SourceTypePill type={transfer.source_type} />
                                                <h3 className="truncate text-sm font-semibold text-zinc-100">
                                                    {transfer.name}
                                                </h3>
                                                <TransferStatusBadge status={transfer.status} />
                                                <ScanStatusBadge
                                                    status={transfer.scan_status}
                                                    engine={transfer.scan_engine}
                                                    summary={transfer.scan_summary}
                                                />
                                            </div>

                                            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-zinc-400">
                                                {transfer.total_bytes > 0 ? (
                                                    <span>
                                                        {formatBytes(transfer.downloaded_bytes)} /{' '}
                                                        {formatBytes(transfer.total_bytes)}
                                                        {active && transfer.progress > 0 && (
                                                            <span className="text-zinc-500">
                                                                {' '}
                                                                ({Math.round(transfer.progress)}%)
                                                            </span>
                                                        )}
                                                    </span>
                                                ) : transfer.downloaded_bytes > 0 ? (
                                                    <span>{formatBytes(transfer.downloaded_bytes)}</span>
                                                ) : null}

                                                {active && transfer.download_speed > 0 && (
                                                    <span className="text-accent-300 font-medium">
                                                        {formatSpeed(transfer.download_speed)}
                                                    </span>
                                                )}

                                                {active &&
                                                    (transfer.source_type === 'magnet' ||
                                                        transfer.source_type === 'torrent' ||
                                                        Boolean(transfer.info_hash) ||
                                                        transfer.peers > 0) && (
                                                        <span className="inline-flex items-center gap-1">
                                                            <Users className="h-3.5 w-3.5 text-zinc-500" />
                                                            {transfer.peers} peers
                                                        </span>
                                                    )}

                                                {transfer.info_hash && (
                                                    <span className="font-mono text-[11px] text-zinc-500">
                                                        {transfer.info_hash.slice(0, 12)}…
                                                    </span>
                                                )}

                                                {transfer.extracted_path && (
                                                    <span className="inline-flex items-center gap-1 text-purple-300">
                                                        <FileArchive className="h-3.5 w-3.5" />
                                                        Extracted to {transfer.extracted_path}
                                                    </span>
                                                )}

                                                {transfer.selected_files && (
                                                    <span className="text-[11px] text-sky-300">Selective files</span>
                                                )}
                                            </div>
                                        </div>

                                        <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                                            {transfer.destination_path && transfer.status === 'completed' && (
                                                <>
                                                    <Link
                                                        href={openHref}
                                                        className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-100 hover:border-zinc-600 hover:bg-zinc-800 transition"
                                                    >
                                                        <FolderOpen className="h-3.5 w-3.5 text-accent-400" />
                                                        Files
                                                    </Link>
                                                    <a
                                                        href={`/files/download?bundle=1&path=${encodeURIComponent(
                                                            transfer.extracted_path || transfer.destination_path,
                                                        )}`}
                                                        className="inline-flex items-center gap-1.5 rounded-lg bg-accent-400 px-2.5 py-1.5 text-xs font-medium text-zinc-950 hover:bg-accent-300 transition"
                                                    >
                                                        <Download className="h-3.5 w-3.5" />
                                                        Download
                                                    </a>
                                                    <Button
                                                        type="button"
                                                        variant="ghost"
                                                        size="sm"
                                                        title="Re-run threat scan"
                                                        disabled={transfer.scan_status === 'scanning'}
                                                        onClick={() => handleRescan(transfer)}
                                                    >
                                                        <ShieldCheck className="h-3.5 w-3.5" />
                                                    </Button>
                                                </>
                                            )}

                                            {(transfer.status === 'failed' || transfer.status === 'cancelled') && (
                                                <Button
                                                    type="button"
                                                    variant="secondary"
                                                    size="sm"
                                                    onClick={() => handleRetry(transfer)}
                                                >
                                                    <RefreshCw className="h-3.5 w-3.5" />
                                                    Retry
                                                </Button>
                                            )}

                                            {transfer.status === 'quarantined' && !active && (
                                                <>
                                                    <Button
                                                        type="button"
                                                        variant="secondary"
                                                        size="sm"
                                                        onClick={() => handleRescan(transfer)}
                                                    >
                                                        <ShieldCheck className="h-3.5 w-3.5" />
                                                        {transfer.scan_status === 'segmented'
                                                            ? 'Re-scan and release'
                                                            : 'Re-scan'}
                                                    </Button>
                                                    <Button
                                                        type="button"
                                                        variant="danger"
                                                        size="sm"
                                                        onClick={() => handleDelete(transfer, true)}
                                                    >
                                                        <Trash2 className="h-3.5 w-3.5" />
                                                        Delete + Files
                                                    </Button>
                                                </>
                                            )}

                                            {active ? (
                                                <Button
                                                    type="button"
                                                    variant="danger"
                                                    size="sm"
                                                    onClick={() => handleDelete(transfer, false)}
                                                >
                                                    <XCircle className="h-3.5 w-3.5" />
                                                    Cancel
                                                </Button>
                                            ) : transfer.status !== 'quarantined' ? (
                                                <Button
                                                    type="button"
                                                    variant="ghost"
                                                    size="sm"
                                                    title="Remove from transfer history (keeps files)"
                                                    disabled={transfer.scan_status === 'scanning'}
                                                    onClick={() => handleDelete(transfer, false)}
                                                >
                                                    <Trash2 className="h-3.5 w-3.5 text-zinc-400" />
                                                </Button>
                                            ) : null}
                                        </div>
                                    </div>

                                    {(active || transfer.progress > 0) && transfer.status !== 'completed' && (
                                        <div className="mt-3">
                                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                                                <div
                                                    className={`h-full rounded-full transition-all duration-300 ${
                                                        transfer.status === 'failed' ||
                                                        transfer.status === 'quarantined'
                                                            ? 'bg-red-500'
                                                            : 'bg-accent-400'
                                                    }`}
                                                    style={{
                                                        width: `${Math.max(
                                                            transfer.status === 'fetching_metadata' ? 8 : 0,
                                                            Math.min(100, transfer.progress),
                                                        )}%`,
                                                    }}
                                                />
                                            </div>
                                        </div>
                                    )}

                                    {transfer.status === 'quarantined' && transfer.scan_status === 'segmented' && (
                                        <p className="mt-2 text-xs leading-5 text-amber-200">
                                            Still quarantined. Section scans can miss threats that require the whole
                                            file. Only re-scan and release if you trust the source.
                                        </p>
                                    )}
                                    {transfer.scan_status === 'segmented' && (
                                        <details className="mt-2 text-xs leading-5 text-zinc-400">
                                            <summary className="w-fit cursor-pointer hover:text-zinc-200">
                                                Scanned in sections
                                            </summary>
                                            <p className="break-words">{transfer.scan_summary}</p>
                                        </details>
                                    )}
                                    {(transfer.scan_status === 'partial' || transfer.scan_status === 'skipped') &&
                                        transfer.scan_summary && (
                                            <p className="mt-2 break-words text-xs leading-5 text-amber-200/90">
                                                {transfer.scan_summary}
                                            </p>
                                        )}
                                    {transfer.error_message && (
                                        <div className="mt-3 flex items-start gap-2 rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-200">
                                            <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-red-400 mt-0.5" />
                                            <span>{transfer.error_message}</span>
                                        </div>
                                    )}
                                </Card>
                            );
                        })}
                    </div>
                )}
            </div>
        </AppLayout>
    );
}

function SourceTypePill({ type }: { type: Transfer['source_type'] }) {
    const config = {
        magnet: {
            icon: Magnet,
            label: 'Magnet',
            color: 'text-accent-300 bg-accent-400/10 border-accent-400/20',
        },
        torrent: {
            icon: FileArchive,
            label: 'Torrent',
            color: 'text-sky-300 bg-sky-400/10 border-sky-400/20',
        },
        url: {
            icon: Globe,
            label: 'URL',
            color: 'text-emerald-300 bg-emerald-400/10 border-emerald-400/20',
        },
        media: {
            icon: Video,
            label: 'Media',
            color: 'text-rose-300 bg-rose-500/10 border-rose-500/20',
        },
        upload: {
            icon: FileUp,
            label: 'Upload',
            color: 'text-purple-300 bg-purple-400/10 border-purple-400/20',
        },
    }[type];

    const Icon = config.icon;
    return (
        <span
            className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide ${config.color}`}
        >
            <Icon className="h-3 w-3" />
            {config.label}
        </span>
    );
}
