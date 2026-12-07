import { useForm, usePage } from '@inertiajs/react';
import { Check, ChevronDown, FileUp, Folder, Loader2, Magnet, Settings2, Upload, Video, X } from 'lucide-react';
import { type DragEvent, type FormEvent, useEffect, useRef, useState } from 'react';
import { type SharedProps, type TorrentFile, formatBytes, getXsrfToken, looksLikeMediaUrl } from '../types/magneto';
import { Button, FieldError, Modal } from './ui';

type InspectedTorrent = {
    name: string;
    info_hash: string;
    total_bytes: number;
    files: TorrentFile[];
};

export default function NewTransferModal({
    open,
    onClose,
    initialSource = '',
    initialTorrentFile = null,
    defaultFolder = '',
}: {
    open: boolean;
    onClose: () => void;
    initialSource?: string;
    initialTorrentFile?: File | null;
    defaultFolder?: string;
}) {
    const page = usePage<SharedProps>();
    const autoExtractDefault = page.props.autoExtractDefault ?? true;
    const vaultFolders = page.props.vaultFolders ?? [''];

    const [tab, setTab] = useState<'links' | 'files'>('links');
    const [isDragging, setIsDragging] = useState(false);
    const [showFolderPicker, setShowFolderPicker] = useState(false);
    const [customFolderMode, setCustomFolderMode] = useState(false);
    const [handlerMessage, setHandlerMessage] = useState<string | null>(null);

    const [inspecting, setInspecting] = useState(false);
    const [inspected, setInspected] = useState<InspectedTorrent | null>(null);
    const [inspectError, setInspectError] = useState<string | null>(null);
    const [selectedFiles, setSelectedFiles] = useState<string[]>([]);

    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const textareaRef = useRef<HTMLTextAreaElement | null>(null);

    const form = useForm<{
        source: string;
        files: File[];
        target_dir: string;
        auto_extract: boolean;
        delete_archive_after_extract: boolean;
        use_ytdlp: boolean;
        media_format: string;
        selected_files: string[];
    }>({
        source: initialSource,
        files: [],
        target_dir: defaultFolder,
        auto_extract: autoExtractDefault,
        delete_archive_after_extract: false,
        use_ytdlp: false,
        media_format: 'best',
        selected_files: [],
    });

    useEffect(() => {
        if (open) {
            if (initialTorrentFile) {
                applyPickedFiles([initialTorrentFile]);
            } else if (initialSource) {
                setTab('links');
                form.setData('source', initialSource);
            }
            if (defaultFolder) {
                form.setData('target_dir', defaultFolder);
            }
            setHandlerMessage(null);
            form.clearErrors();
            setTimeout(() => {
                if (!initialTorrentFile && tab === 'links') {
                    textareaRef.current?.focus();
                }
            }, 60);
        }
    }, [open, initialSource, initialTorrentFile, defaultFolder]);

    async function inspectTorrentFile(file: File) {
        setInspecting(true);
        setInspectError(null);
        setInspected(null);
        setSelectedFiles([]);

        try {
            const body = new FormData();
            body.append('file', file);
            const res = await fetch('/torrents/inspect', {
                method: 'POST',
                headers: {
                    'X-XSRF-TOKEN': getXsrfToken(),
                    Accept: 'application/json',
                },
                body,
            });
            if (!res.ok) {
                const text = await res.text();
                throw new Error(text || `Failed to inspect torrent (HTTP ${res.status})`);
            }
            const data = (await res.json()) as InspectedTorrent;
            setInspected(data);
            setSelectedFiles(data.files.map((f) => f.path));
        } catch (err) {
            setInspectError(err instanceof Error ? err.message : 'Could not inspect .torrent file.');
        } finally {
            setInspecting(false);
        }
    }

    function applyPickedFiles(pickedList: FileList | File[]) {
        const picked = Array.from(pickedList);
        if (picked.length === 0) {
            return;
        }
        form.setData('files', picked);
        form.setData('source', '');
        setTab('files');

        if (picked.length === 1 && picked[0].name.toLowerCase().endsWith('.torrent')) {
            void inspectTorrentFile(picked[0]);
        } else {
            setInspected(null);
            setSelectedFiles([]);
            setInspectError(null);
        }
    }

    function handleDrop(e: DragEvent<HTMLDivElement>) {
        e.preventDefault();
        setIsDragging(false);
        if (e.dataTransfer.files?.length) {
            applyPickedFiles(e.dataTransfer.files);
        }
    }

    function clearFiles() {
        form.setData('files', []);
        setInspected(null);
        setSelectedFiles([]);
        setInspectError(null);
        if (fileInputRef.current) {
            fileInputRef.current.value = '';
        }
    }

    function toggleTorrentFile(path: string) {
        setSelectedFiles((prev) => (prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path]));
    }

    function skipSampleFiles() {
        if (!inspected) {
            return;
        }
        const filtered = inspected.files
            .filter((f) => {
                const lower = f.path.toLowerCase();
                return (
                    !lower.includes('sample') &&
                    !lower.endsWith('.nfo') &&
                    !lower.endsWith('.txt') &&
                    !lower.endsWith('.url') &&
                    !lower.endsWith('.exe')
                );
            })
            .map((f) => f.path);
        setSelectedFiles(filtered.length > 0 ? filtered : inspected.files.map((f) => f.path));
    }

    function handleSubmit(e: FormEvent) {
        e.preventDefault();
        const isFileTab = tab === 'files' && form.data.files.length > 0;
        form.transform((data) => {
            if (isFileTab) {
                return {
                    source: '',
                    files: data.files,
                    target_dir: data.target_dir,
                    auto_extract: data.auto_extract,
                    delete_archive_after_extract: data.auto_extract && data.delete_archive_after_extract,
                    use_ytdlp: false,
                    media_format: data.media_format,
                    selected_files: inspected && selectedFiles.length < inspected.files.length ? selectedFiles : [],
                };
            }

            return {
                source: data.source,
                target_dir: data.target_dir,
                auto_extract: data.auto_extract,
                delete_archive_after_extract: data.auto_extract && data.delete_archive_after_extract,
                use_ytdlp: data.use_ytdlp,
                media_format: data.media_format,
            };
        });

        form.post('/transfers', {
            forceFormData: isFileTab,
            preserveScroll: true,
            onSuccess: () => {
                form.reset('source', 'files', 'selected_files', 'use_ytdlp');
                setInspected(null);
                setSelectedFiles([]);
                if (fileInputRef.current) {
                    fileInputRef.current.value = '';
                }
                onClose();
            },
        });
    }

    function registerMagnetHandler() {
        try {
            if (typeof navigator !== 'undefined' && 'registerProtocolHandler' in navigator) {
                navigator.registerProtocolHandler('magnet', `${window.location.origin}/transfers?magnet=%s`);
                setHandlerMessage('Browser prompted to set Magneto as your magnet: handler.');
            } else {
                setHandlerMessage('Your browser does not support registerProtocolHandler.');
            }
        } catch {
            setHandlerMessage('Protocol registration requires HTTPS (e.g. https://magneto.test).');
        }
    }

    const linkLines = form.data.source
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean);
    const linkCount = linkLines.length;
    const detectedMediaLink = linkLines.some((line) => looksLikeMediaUrl(line));
    const showMediaFormat = tab === 'links' && (form.data.use_ytdlp || detectedMediaLink);

    const canSubmit =
        !form.processing &&
        ((tab === 'links' && linkCount > 0) ||
            (tab === 'files' && form.data.files.length > 0 && (!inspected || selectedFiles.length > 0)));

    const unmappedErrors = Object.entries(form.errors)
        .filter(([key, message]) => key !== 'source' && key !== 'target_dir' && Boolean(message))
        .map(([, message]) => message);

    return (
        <Modal open={open} onClose={onClose} title="New transfer" maxWidth="max-w-xl">
            <form onSubmit={handleSubmit} className="space-y-4">
                <div className="grid grid-cols-2 rounded-lg border border-zinc-800 bg-zinc-950/60 p-1">
                    <button
                        type="button"
                        onClick={() => setTab('links')}
                        className={`rounded-md py-2 text-xs font-medium transition cursor-pointer ${
                            tab === 'links'
                                ? 'bg-zinc-800 text-zinc-100 shadow-xs'
                                : 'text-zinc-400 hover:text-zinc-200'
                        }`}
                    >
                        Paste links
                    </button>
                    <button
                        type="button"
                        onClick={() => setTab('files')}
                        className={`rounded-md py-2 text-xs font-medium transition cursor-pointer ${
                            tab === 'files'
                                ? 'bg-zinc-800 text-zinc-100 shadow-xs'
                                : 'text-zinc-400 hover:text-zinc-200'
                        }`}
                    >
                        Upload files
                    </button>
                </div>

                <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs text-zinc-400">
                        <span>Saving to destination folder:</span>
                        <button
                            type="button"
                            onClick={() => setCustomFolderMode((prev) => !prev)}
                            className="text-[11px] text-accent-300/90 hover:text-accent-200 cursor-pointer"
                        >
                            {customFolderMode ? 'Pick existing folder' : 'Type new path'}
                        </button>
                    </div>

                    {customFolderMode ? (
                        <input
                            type="text"
                            value={form.data.target_dir}
                            onChange={(e) => form.setData('target_dir', e.target.value)}
                            placeholder="e.g. Movies or Archives/2026 (blank for root)"
                            className="w-full rounded-lg border border-zinc-800 bg-zinc-950/80 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-accent-400/70 focus:outline-none"
                        />
                    ) : (
                        <div className="relative">
                            <button
                                type="button"
                                onClick={() => setShowFolderPicker((prev) => !prev)}
                                className="flex w-full items-center justify-between rounded-lg border border-zinc-800 bg-zinc-950/80 px-3 py-2 text-sm text-zinc-100 hover:border-zinc-700 transition cursor-pointer"
                            >
                                <span className="inline-flex items-center gap-2 truncate">
                                    <Folder className="h-4 w-4 text-accent-400 shrink-0" />
                                    <span className="truncate">
                                        {form.data.target_dir ? `Your Files / ${form.data.target_dir}` : 'Your Files'}
                                    </span>
                                </span>
                                <ChevronDown className="h-4 w-4 text-zinc-500 shrink-0" />
                            </button>

                            {showFolderPicker && (
                                <div className="absolute z-20 mt-1 max-h-48 w-full overflow-y-auto rounded-lg border border-zinc-800 bg-zinc-950 py-1 shadow-xl">
                                    {vaultFolders.map((folder) => {
                                        const isSelected = form.data.target_dir === folder;
                                        return (
                                            <button
                                                key={folder || '__root__'}
                                                type="button"
                                                onClick={() => {
                                                    form.setData('target_dir', folder);
                                                    setShowFolderPicker(false);
                                                }}
                                                className={`flex w-full items-center justify-between px-3 py-2 text-left text-xs transition cursor-pointer ${
                                                    isSelected
                                                        ? 'bg-accent-400/10 text-accent-300'
                                                        : 'text-zinc-300 hover:bg-zinc-900'
                                                }`}
                                            >
                                                <span className="inline-flex items-center gap-2 truncate">
                                                    <Folder className="h-3.5 w-3.5 text-accent-400/80 shrink-0" />
                                                    <span className="truncate">
                                                        {folder ? `Your Files / ${folder}` : 'Your Files (root)'}
                                                    </span>
                                                </span>
                                                {isSelected && <Check className="h-3.5 w-3.5 shrink-0" />}
                                            </button>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    )}
                    <FieldError message={form.errors.target_dir} />
                </div>

                {tab === 'links' ? (
                    <div className="space-y-2">
                        <div className="flex items-center justify-between gap-2 text-xs text-zinc-400">
                            <span>Paste magnet links, .torrent URLs, direct links, or video pages (one per line).</span>
                            <div className="flex items-center gap-1.5 shrink-0">
                                {detectedMediaLink && (
                                    <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/10 px-2 py-0.5 text-[11px] font-medium text-rose-300">
                                        <Video className="h-3 w-3" />
                                        yt-dlp
                                    </span>
                                )}
                                {linkCount > 1 && (
                                    <span className="rounded-full bg-accent-400/15 px-2 py-0.5 text-[11px] font-medium text-accent-300">
                                        {linkCount} links
                                    </span>
                                )}
                            </div>
                        </div>
                        <textarea
                            ref={textareaRef}
                            rows={6}
                            value={form.data.source}
                            onChange={(e) => form.setData('source', e.target.value)}
                            placeholder={
                                'magnet:?xt=urn:btih:...\nhttps://www.youtube.com/watch?v=...\nhttps://example.com/archive.zip'
                            }
                            className="w-full rounded-xl border border-zinc-800 bg-zinc-950/90 p-3.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-accent-400/70 focus:outline-none focus:ring-2 focus:ring-accent-400/20 resize-y"
                        />
                        <FieldError message={form.errors.source} />
                    </div>
                ) : (
                    <div className="space-y-3">
                        <div
                            onDragOver={(e) => {
                                e.preventDefault();
                                setIsDragging(true);
                            }}
                            onDragLeave={() => setIsDragging(false)}
                            onDrop={handleDrop}
                            className={`flex flex-col items-center justify-center gap-2.5 rounded-xl border border-dashed px-4 py-8 text-center transition ${
                                isDragging
                                    ? 'border-accent-400 bg-accent-400/10 text-accent-200'
                                    : 'border-zinc-700/80 bg-zinc-950/60 text-zinc-400'
                            }`}
                        >
                            <Upload className="h-6 w-6 text-zinc-500" />
                            <div className="text-xs">
                                Drop <strong className="text-zinc-200">.torrent</strong> files or archives here
                            </div>
                            <input
                                ref={fileInputRef}
                                type="file"
                                multiple
                                className="hidden"
                                onChange={(e) => {
                                    if (e.target.files?.length) {
                                        applyPickedFiles(e.target.files);
                                    }
                                }}
                            />
                            <div className="flex items-center gap-2">
                                <Button
                                    type="button"
                                    variant="secondary"
                                    size="sm"
                                    onClick={() => fileInputRef.current?.click()}
                                >
                                    <FileUp className="h-3.5 w-3.5" />
                                    Choose files
                                </Button>
                                {form.data.files.length > 0 && (
                                    <Button type="button" variant="ghost" size="sm" onClick={clearFiles}>
                                        <X className="h-3.5 w-3.5" />
                                        Clear
                                    </Button>
                                )}
                            </div>
                        </div>

                        {form.data.files.length > 0 && (
                            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-3 space-y-2">
                                <div className="flex items-center justify-between text-xs text-zinc-300 font-medium">
                                    <span>
                                        {form.data.files.length}{' '}
                                        {form.data.files.length === 1 ? 'file selected' : 'files selected'}
                                    </span>
                                    <span className="text-zinc-500">
                                        {formatBytes(form.data.files.reduce((sum, f) => sum + f.size, 0))}
                                    </span>
                                </div>
                                <ul className="max-h-24 overflow-y-auto space-y-1 text-xs text-zinc-400">
                                    {form.data.files.map((f) => (
                                        <li key={f.name + f.size} className="flex justify-between gap-2 truncate">
                                            <span className="truncate text-zinc-200">{f.name}</span>
                                            <span className="shrink-0 text-zinc-500">{formatBytes(f.size)}</span>
                                        </li>
                                    ))}
                                </ul>
                            </div>
                        )}

                        {inspecting && (
                            <div className="flex items-center gap-2 text-xs text-zinc-400">
                                <Loader2 className="h-3.5 w-3.5 animate-spin text-accent-400" />
                                Reading torrent file list...
                            </div>
                        )}

                        {inspectError && <FieldError message={inspectError} />}

                        {inspected && inspected.files.length > 1 && (
                            <div className="rounded-xl border border-zinc-800 bg-zinc-950/80 p-3 space-y-2.5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <div className="text-xs font-medium text-zinc-200">
                                        Select torrent files ({selectedFiles.length}/{inspected.files.length})
                                    </div>
                                    <div className="flex items-center gap-2 text-[11px]">
                                        <button
                                            type="button"
                                            onClick={() => setSelectedFiles(inspected.files.map((f) => f.path))}
                                            className="text-zinc-400 hover:text-zinc-100 cursor-pointer"
                                        >
                                            All
                                        </button>
                                        <span className="text-zinc-700">·</span>
                                        <button
                                            type="button"
                                            onClick={skipSampleFiles}
                                            className="text-accent-300 hover:text-accent-200 cursor-pointer"
                                        >
                                            Skip samples &amp; .nfo
                                        </button>
                                    </div>
                                </div>
                                <div className="max-h-40 overflow-y-auto divide-y divide-zinc-800/60">
                                    {inspected.files.map((f) => {
                                        const checked = selectedFiles.includes(f.path);
                                        return (
                                            <label
                                                key={f.path}
                                                className="flex items-center justify-between gap-2 py-1.5 text-xs cursor-pointer"
                                            >
                                                <span className="flex items-center gap-2 min-w-0">
                                                    <input
                                                        type="checkbox"
                                                        checked={checked}
                                                        onChange={() => toggleTorrentFile(f.path)}
                                                        className="h-3.5 w-3.5 rounded accent-accent-400 shrink-0"
                                                    />
                                                    <span className="truncate text-zinc-300">{f.path}</span>
                                                </span>
                                                <span className="shrink-0 text-[11px] text-zinc-500">
                                                    {formatBytes(f.length)}
                                                </span>
                                            </label>
                                        );
                                    })}
                                </div>
                            </div>
                        )}
                        <FieldError message={form.errors.source} />
                    </div>
                )}

                {unmappedErrors.length > 0 && (
                    <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-300 space-y-1">
                        {unmappedErrors.map((msg) => (
                            <p key={msg}>{msg}</p>
                        ))}
                    </div>
                )}

                <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/40 px-3.5 py-2.5 space-y-2.5">
                    <div className="flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
                        <Settings2 className="h-3 w-3" />
                        Transfer Options
                    </div>

                    {tab === 'links' && (
                        <div className="space-y-2">
                            <label className="flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
                                <input
                                    type="checkbox"
                                    checked={form.data.use_ytdlp || detectedMediaLink}
                                    disabled={detectedMediaLink}
                                    onChange={(e) => form.setData('use_ytdlp', e.target.checked)}
                                    className="h-4 w-4 rounded accent-accent-400"
                                />
                                <span>
                                    Download via <code className="font-mono text-zinc-200">yt-dlp</code>{' '}
                                    <span className="text-zinc-500">
                                        {detectedMediaLink
                                            ? '(auto-detected for video/audio URL)'
                                            : '(for any video/audio page)'}
                                    </span>
                                </span>
                            </label>

                            {showMediaFormat && (
                                <div className="pl-6 flex flex-wrap items-center gap-1.5">
                                    {(
                                        [
                                            { id: 'best', label: 'Best MP4' },
                                            { id: '1080p', label: '1080p' },
                                            { id: '720p', label: '720p' },
                                            { id: 'audio', label: 'Audio (MP3)' },
                                        ] as const
                                    ).map((preset) => (
                                        <button
                                            key={preset.id}
                                            type="button"
                                            onClick={() => form.setData('media_format', preset.id)}
                                            className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition cursor-pointer ${
                                                form.data.media_format === preset.id
                                                    ? 'border-accent-400/60 bg-accent-400/15 text-accent-300'
                                                    : 'border-zinc-800 bg-zinc-900/70 text-zinc-400 hover:text-zinc-200'
                                            }`}
                                        >
                                            {preset.label}
                                        </button>
                                    ))}
                                </div>
                            )}
                        </div>
                    )}

                    <label className="flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
                        <input
                            type="checkbox"
                            checked={form.data.auto_extract}
                            onChange={(e) => form.setData('auto_extract', e.target.checked)}
                            className="h-4 w-4 rounded accent-accent-400"
                        />
                        <span>Auto-extract archives (.zip, .tar.*, .rar, .7z) after clean scan</span>
                    </label>
                    {form.data.auto_extract && (
                        <label className="flex items-center gap-2.5 pl-6 text-xs text-zinc-400 select-none cursor-pointer">
                            <input
                                type="checkbox"
                                checked={form.data.delete_archive_after_extract}
                                onChange={(e) => form.setData('delete_archive_after_extract', e.target.checked)}
                                className="h-4 w-4 rounded accent-accent-400"
                            />
                            <span>Delete original archive after successful extraction</span>
                        </label>
                    )}
                </div>

                <div className="flex flex-col-reverse sm:flex-row sm:items-center justify-between gap-3 pt-1">
                    <div className="text-[11px] text-zinc-500">
                        {handlerMessage ? (
                            <span className="text-zinc-300">{handlerMessage}</span>
                        ) : (
                            <button
                                type="button"
                                onClick={registerMagnetHandler}
                                className="inline-flex items-center gap-1 text-zinc-400 hover:text-zinc-200 transition cursor-pointer"
                            >
                                <Magnet className="h-3 w-3 text-accent-400" />
                                Make Magneto default for magnet: links
                            </button>
                        )}
                    </div>
                    <Button
                        type="submit"
                        variant="primary"
                        disabled={!canSubmit}
                        className="uppercase tracking-wide text-xs font-semibold px-5 py-2.5"
                    >
                        {form.processing
                            ? form.progress?.percentage
                                ? `Uploading ${form.progress.percentage}%...`
                                : 'Adding...'
                            : linkCount > 1 || form.data.files.length > 1
                              ? `Add ${tab === 'files' ? form.data.files.length : linkCount} Transfers`
                              : 'Add Transfer'}
                    </Button>
                </div>
            </form>
        </Modal>
    );
}
