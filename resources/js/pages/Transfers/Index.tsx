import { Head, Link, router, useForm, usePoll } from '@inertiajs/react';
import {
    AlertTriangle,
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
    Upload,
    Users,
    XCircle,
} from 'lucide-react';
import { type DragEvent, type FormEvent, useEffect, useRef, useState } from 'react';
import { Button, Card, FieldError, ScanStatusBadge, TextInput, TransferStatusBadge } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import { type DiskStats, type Transfer, formatBytes, formatSpeed, isActiveTransfer } from '../../types/magneto';

type Props = {
    transfers: Transfer[];
    storage: DiskStats;
    scannerEngine: string;
    autoExtractDefault: boolean;
};

export default function Index({ transfers, storage, scannerEngine, autoExtractDefault }: Props) {
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const [isDragging, setIsDragging] = useState(false);

    const form = useForm<{
        source: string;
        file: File | null;
        target_dir: string;
        auto_extract: boolean;
    }>({
        source: '',
        file: null,
        target_dir: '',
        auto_extract: autoExtractDefault,
    });

    const activeTransfers = transfers.filter((t) => isActiveTransfer(t.status));
    const completedCount = transfers.filter((t) => t.status === 'completed').length;
    const totalSpeed = activeTransfers.reduce((sum, t) => sum + (t.download_speed || 0), 0);

    const { start, stop } = usePoll(2000, { only: ['transfers', 'storage'] }, { autoStart: false });

    useEffect(() => {
        if (activeTransfers.length > 0) {
            start();
        } else {
            stop();
        }
    }, [activeTransfers.length, start, stop]);

    function handleSubmit(e: FormEvent) {
        e.preventDefault();
        form.post('/transfers', {
            forceFormData: form.data.file !== null,
            preserveScroll: true,
            onSuccess: () => {
                form.reset('source', 'file');
                if (fileInputRef.current) {
                    fileInputRef.current.value = '';
                }
            },
        });
    }

    function handleDrop(e: DragEvent<HTMLDivElement>) {
        e.preventDefault();
        setIsDragging(false);
        const dropped = e.dataTransfer.files?.[0];
        if (dropped) {
            form.setData('file', dropped);
            form.setData('source', '');
        }
    }

    function handleDelete(transfer: Transfer, deleteFiles: boolean) {
        const suffix = deleteFiles ? '?delete_files=1' : '';
        router.delete(`/transfers/${transfer.id}${suffix}`, { preserveScroll: true });
    }

    function handleRetry(transfer: Transfer) {
        router.post(`/transfers/${transfer.id}/retry`, {}, { preserveScroll: true });
    }

    function handleRescan(transfer: Transfer) {
        router.post(`/transfers/${transfer.id}/scan`, {}, { preserveScroll: true });
    }

    return (
        <AppLayout activeNav="transfers" storage={storage} scannerEngine={scannerEngine}>
            <Head title="Transfers · Magneto" />

            <div className="space-y-6">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
                    <div>
                        <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">Transfers</h1>
                        <p className="mt-1 text-sm text-zinc-400">
                            Fetch magnets, .torrent files, or direct URLs directly onto your server.
                        </p>
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                        <span className="rounded-lg border border-zinc-800 bg-zinc-900/80 px-3 py-1.5 text-zinc-300">
                            Active: <strong className="text-amber-300">{activeTransfers.length}</strong>
                        </span>
                        <span className="rounded-lg border border-zinc-800 bg-zinc-900/80 px-3 py-1.5 text-zinc-300">
                            Ready: <strong className="text-emerald-300">{completedCount}</strong>
                        </span>
                        {totalSpeed > 0 && (
                            <span className="rounded-lg border border-amber-400/30 bg-amber-400/10 px-3 py-1.5 text-amber-300 font-medium">
                                {formatSpeed(totalSpeed)}
                            </span>
                        )}
                    </div>
                </div>

                <Card className="p-5">
                    <form onSubmit={handleSubmit} className="space-y-4">
                        <div className="flex flex-col gap-3 sm:flex-row">
                            <div className="flex-1">
                                <TextInput
                                    type="text"
                                    value={form.data.source}
                                    onChange={(e) => {
                                        form.setData('source', e.target.value);
                                        if (e.target.value.trim() !== '' && form.data.file) {
                                            form.setData('file', null);
                                            if (fileInputRef.current) {
                                                fileInputRef.current.value = '';
                                            }
                                        }
                                    }}
                                    placeholder="Paste a magnet:?xt=urn:btih:... link or https:// direct file URL"
                                    aria-label="Magnet link or direct download URL"
                                />
                                <FieldError message={form.errors.source} />
                            </div>
                            <Button
                                type="submit"
                                variant="primary"
                                disabled={form.processing || (!form.data.source.trim() && !form.data.file)}
                                className="sm:shrink-0"
                            >
                                <Plus className="h-4 w-4" />
                                {form.processing
                                    ? form.progress?.percentage
                                        ? `Uploading ${form.progress.percentage}%...`
                                        : 'Adding...'
                                    : 'Add Transfer'}
                            </Button>
                        </div>

                        <div
                            onDragOver={(e) => {
                                e.preventDefault();
                                setIsDragging(true);
                            }}
                            onDragLeave={() => setIsDragging(false)}
                            onDrop={handleDrop}
                            className={`flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-xl border border-dashed px-4 py-3 text-xs transition ${
                                isDragging
                                    ? 'border-amber-400 bg-amber-400/10 text-amber-200'
                                    : 'border-zinc-800 bg-zinc-950/50 text-zinc-400'
                            }`}
                        >
                            <div className="flex items-center gap-2.5 min-w-0">
                                <Upload className="h-4 w-4 text-zinc-500 shrink-0" />
                                {form.data.file ? (
                                    <span className="truncate text-zinc-200 font-medium">
                                        Selected: {form.data.file.name} ({formatBytes(form.data.file.size)})
                                    </span>
                                ) : (
                                    <span>Drop a .torrent file or archive here, or choose a file to upload</span>
                                )}
                            </div>
                            <div className="flex items-center gap-2 shrink-0">
                                <input
                                    ref={fileInputRef}
                                    type="file"
                                    className="hidden"
                                    onChange={(e) => {
                                        const picked = e.target.files?.[0] ?? null;
                                        form.setData('file', picked);
                                        if (picked) {
                                            form.setData('source', '');
                                        }
                                    }}
                                />
                                {form.data.file && (
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        onClick={() => {
                                            form.setData('file', null);
                                            if (fileInputRef.current) {
                                                fileInputRef.current.value = '';
                                            }
                                        }}
                                    >
                                        Clear
                                    </Button>
                                )}
                                <Button
                                    type="button"
                                    variant="secondary"
                                    size="sm"
                                    onClick={() => fileInputRef.current?.click()}
                                >
                                    <FileUp className="h-3.5 w-3.5" />
                                    Choose file
                                </Button>
                            </div>
                        </div>

                        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-1">
                            <label className="inline-flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
                                <input
                                    type="checkbox"
                                    checked={form.data.auto_extract}
                                    onChange={(e) => form.setData('auto_extract', e.target.checked)}
                                    className="h-4 w-4 rounded border-zinc-700 bg-zinc-950 accent-amber-400"
                                />
                                <span>Auto-extract archives (.zip, .tar.*, .rar, .7z) after clean scan</span>
                            </label>

                            <div className="flex items-center gap-2">
                                <label htmlFor="target_dir" className="text-xs text-zinc-500 whitespace-nowrap">
                                    Save to folder:
                                </label>
                                <input
                                    id="target_dir"
                                    type="text"
                                    value={form.data.target_dir}
                                    onChange={(e) => form.setData('target_dir', e.target.value)}
                                    placeholder="/ (root)"
                                    className="w-44 rounded-lg border border-zinc-800 bg-zinc-950/80 px-2.5 py-1.5 text-xs text-zinc-200 placeholder:text-zinc-600 focus:border-amber-400/70 focus:outline-none"
                                />
                            </div>
                        </div>
                        <FieldError message={form.errors.target_dir} />
                    </form>
                </Card>

                {transfers.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Magnet className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">No transfers yet</h2>
                        <p className="mt-1 text-sm text-zinc-500 max-w-md mx-auto">
                            Paste a magnet link, upload a .torrent file, or drop a direct download URL above to pull
                            files onto your server.
                        </p>
                    </Card>
                ) : (
                    <div className="space-y-3">
                        {transfers.map((transfer) => {
                            const active = isActiveTransfer(transfer.status);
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
                                                    </span>
                                                ) : transfer.downloaded_bytes > 0 ? (
                                                    <span>{formatBytes(transfer.downloaded_bytes)}</span>
                                                ) : null}

                                                {active && transfer.download_speed > 0 && (
                                                    <span className="text-amber-300 font-medium">
                                                        {formatSpeed(transfer.download_speed)}
                                                    </span>
                                                )}

                                                {active &&
                                                    (transfer.source_type === 'magnet' ||
                                                        transfer.source_type === 'torrent') && (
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
                                            </div>
                                        </div>

                                        <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                                            {transfer.destination_path && transfer.status === 'completed' && (
                                                <>
                                                    <Link
                                                        href={openHref}
                                                        className="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-100 hover:border-zinc-600 hover:bg-zinc-800 transition"
                                                    >
                                                        <FolderOpen className="h-3.5 w-3.5 text-amber-400" />
                                                        Files
                                                    </Link>
                                                    <a
                                                        href={`/files/zip?path=${encodeURIComponent(
                                                            transfer.extracted_path || transfer.destination_path,
                                                        )}`}
                                                        className="inline-flex items-center gap-1.5 rounded-lg bg-amber-400 px-2.5 py-1.5 text-xs font-medium text-zinc-950 hover:bg-amber-300 transition"
                                                    >
                                                        <Download className="h-3.5 w-3.5" />
                                                        Download ZIP
                                                    </a>
                                                    <Button
                                                        type="button"
                                                        variant="ghost"
                                                        size="sm"
                                                        title="Re-run threat scan"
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

                                            {transfer.status === 'quarantined' && (
                                                <>
                                                    <Button
                                                        type="button"
                                                        variant="secondary"
                                                        size="sm"
                                                        onClick={() => handleRescan(transfer)}
                                                    >
                                                        <ShieldCheck className="h-3.5 w-3.5" />
                                                        Re-scan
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
                                                            : 'bg-amber-400'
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
        magnet: { icon: Magnet, label: 'Magnet', color: 'text-amber-300 bg-amber-400/10 border-amber-400/20' },
        torrent: { icon: FileArchive, label: 'Torrent', color: 'text-sky-300 bg-sky-400/10 border-sky-400/20' },
        url: { icon: Globe, label: 'URL', color: 'text-emerald-300 bg-emerald-400/10 border-emerald-400/20' },
        upload: { icon: FileUp, label: 'Upload', color: 'text-purple-300 bg-purple-400/10 border-purple-400/20' },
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
