import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import {
    Archive,
    ArrowDownUp,
    Check,
    ChevronRight,
    Copy,
    Download,
    Ellipsis,
    Eye,
    File,
    FileArchive,
    FileAudio,
    FileImage,
    FileText,
    FileVideo,
    Folder,
    FolderInput,
    FolderPlus,
    Link2,
    PackageOpen,
    Pencil,
    Plus,
    Trash2,
    X,
} from 'lucide-react';
import { type FormEvent, useEffect, useRef, useState } from 'react';
import { pushToastOnce } from '../../components/ToastViewport';
import { Button, Card, FieldError, Modal, TextInput } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import {
    type Breadcrumb,
    type PreviewKind,
    type SharedProps,
    type VaultEntry,
    formatBytes,
    getPreviewKind,
    getXsrfToken,
} from '../../types/magneto';

type Props = {
    currentPath: string;
    parentPath: string;
    breadcrumbs: Breadcrumb[];
    entries: VaultEntry[];
    search: string;
    sort: 'name' | 'size' | 'date';
    dir: 'asc' | 'desc';
};

async function fileOperation(url: string, body: Record<string, unknown>, operation = '') {
    for (;;) {
        const res = await fetch(url, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'X-XSRF-TOKEN': getXsrfToken(),
                Accept: 'application/json',
            },
            body: JSON.stringify({ ...body, review: true, background: true, operation }),
        });
        if (res.status !== 202) return res;
        operation = (await res.json()).operation;
        if (!operation) throw new Error('Missing file operation ID.');
        await new Promise((resolve) => window.setTimeout(resolve, 2000));
    }
}

export default function Index({ currentPath, breadcrumbs, entries, search, sort, dir }: Props) {
    const page = usePage<SharedProps>();
    const pageErrors = page.props.errors;
    const vaultFolders = page.props.vaultFolders ?? [''];

    useEffect(() => {
        if (pageErrors?.path) {
            pushToastOnce(pageErrors, pageErrors.path, 'error');
        }
    }, [pageErrors]);

    const [selected, setSelected] = useState<string[]>([]);
    const [showNewFolder, setShowNewFolder] = useState(false);
    const [actionsMenuOpen, setActionsMenuOpen] = useState(false);
    const [extractReview, setExtractReview] = useState<{
        entry: VaultEntry;
        version: string;
        operation: string;
    } | null>(null);
    const [shareOperation, setShareOperation] = useState('');
    const [shareVersion, setShareVersion] = useState('');
    const [extractingPath, setExtractingPath] = useState<string | null>(null);
    const [newTransferOpen, setNewTransferOpen] = useState(false);
    const actionsMenuRef = useRef<HTMLDivElement | null>(null);

    // Rename modal state
    const [renameEntry, setRenameEntry] = useState<VaultEntry | null>(null);
    const renameForm = useForm({ path: '', name: '' });

    // Move modal state
    const [movePaths, setMovePaths] = useState<string[] | null>(null);
    const moveForm = useForm<{ paths: string[]; destination: string }>({
        paths: [],
        destination: '',
    });

    // Preview modal state
    const [previewEntry, setPreviewEntry] = useState<{ entry: VaultEntry; kind: PreviewKind } | null>(null);
    const [previewText, setPreviewText] = useState<string | null>(null);

    // Share modal state
    const [shareEntry, setShareEntry] = useState<VaultEntry | null>(null);
    const [shareHours, setShareHours] = useState(24);
    const [shareUrl, setShareUrl] = useState<string | null>(null);
    const [shareExpires, setShareExpires] = useState<string | null>(null);
    const [shareLoading, setShareLoading] = useState(false);
    const [shareError, setShareError] = useState<string | null>(null);
    const [copiedShare, setCopiedShare] = useState(false);

    const folderForm = useForm({
        parent: currentPath,
        name: '',
    });

    useEffect(() => {
        setSelected([]);
        setShowNewFolder(false);
        setActionsMenuOpen(false);
        folderForm.setData('parent', currentPath);
    }, [currentPath, search]);

    useEffect(() => {
        if (!actionsMenuOpen) {
            return;
        }
        function handlePointerDown(e: MouseEvent) {
            if (actionsMenuRef.current && !actionsMenuRef.current.contains(e.target as Node)) {
                setActionsMenuOpen(false);
            }
        }
        function handleKeyDown(e: KeyboardEvent) {
            if (e.key === 'Escape') {
                setActionsMenuOpen(false);
            }
        }
        document.addEventListener('mousedown', handlePointerDown);
        window.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('mousedown', handlePointerDown);
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [actionsMenuOpen]);

    useEffect(() => {
        if (!previewEntry || previewEntry.kind !== 'text') {
            setPreviewText(null);
            return;
        }
        const controller = new AbortController();
        setPreviewText('Loading...');
        fetch(`/files/preview?path=${encodeURIComponent(previewEntry.entry.path)}`, {
            headers: { Range: 'bytes=0-199999' },
            signal: controller.signal,
        })
            .then((r) => {
                if (r.status === 416 && previewEntry.entry.size === 0) return '';
                if (!r.ok) throw new Error('Preview unavailable');
                return r.text();
            })
            .then((text) => {
                if (!controller.signal.aborted) {
                    setPreviewText(text.slice(0, 200_000));
                }
            })
            .catch(() => {
                if (!controller.signal.aborted) {
                    setPreviewText('Could not load text preview.');
                }
            });
        return () => {
            controller.abort();
        };
    }, [previewEntry]);

    useEffect(() => {
        if (selected.length === 0 || actionsMenuOpen || renameEntry || movePaths || previewEntry || shareEntry) {
            return;
        }
        function handleKeyDown(e: KeyboardEvent) {
            if (e.key === 'Escape') {
                setSelected([]);
            }
        }
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [selected.length, actionsMenuOpen, renameEntry, movePaths, previewEntry, shareEntry]);

    function toggleSelect(path: string) {
        setSelected((prev) => (prev.includes(path) ? prev.filter((item) => item !== path) : [...prev, path]));
    }

    function toggleAll() {
        if (selected.length === entries.length) {
            setSelected([]);
        } else {
            setSelected(entries.map((entry) => entry.path));
        }
    }

    function handleCreateFolder(e: FormEvent) {
        e.preventDefault();
        folderForm.transform((data) => ({ ...data, parent: currentPath }));
        folderForm.post('/folders', {
            preserveScroll: true,
            onSuccess: () => {
                folderForm.reset('name');
                setShowNewFolder(false);
            },
        });
    }

    async function handleExtract(entry: VaultEntry, version = '', operation = '') {
        if (extractingPath) return;
        setExtractingPath(entry.path);
        try {
            const res = await fileOperation(
                '/files/extract',
                { path: entry.path, approve_version: version },
                operation,
            );
            const data = await res.json().catch(() => null);
            if (res.status === 409 && data?.review_version) {
                setExtractReview({ entry, version: data.review_version, operation: data.operation });
                return;
            }
            if (!res.ok || !data?.extracted_path) {
                throw new Error(data?.errors?.path?.[0] ?? 'Could not extract this archive.');
            }
            setExtractReview(null);
            router.visit('/files?path=' + encodeURIComponent(data.extracted_path));
        } catch (error) {
            setExtractReview(null);
            pushToastOnce(entry, error instanceof Error ? error.message : 'Extraction failed.', 'error');
        } finally {
            setExtractingPath(null);
        }
    }

    function handleDeleteSingle(entry: VaultEntry) {
        router.delete(`/files?path=${encodeURIComponent(entry.path)}`, {
            preserveScroll: true,
            onSuccess: () => {
                setSelected((prev) => prev.filter((p) => p !== entry.path));
            },
        });
    }

    function handleBulkDelete() {
        if (selected.length === 0) {
            return;
        }
        router.delete('/files', {
            data: { paths: selected },
            preserveScroll: true,
            onSuccess: () => setSelected([]),
        });
    }

    function openRename(entry: VaultEntry) {
        setRenameEntry(entry);
        renameForm.setData({ path: entry.path, name: entry.name });
        renameForm.clearErrors();
    }

    function submitRename(e: FormEvent) {
        e.preventDefault();
        renameForm.post('/files/rename', {
            preserveScroll: true,
            onSuccess: () => setRenameEntry(null),
        });
    }

    function openMove(paths: string[]) {
        setMovePaths(paths);
        moveForm.setData({ paths, destination: currentPath });
        moveForm.clearErrors();
    }

    function submitMove(e: FormEvent) {
        e.preventDefault();
        moveForm.post('/files/move', {
            preserveScroll: true,
            onSuccess: () => {
                setMovePaths(null);
                setSelected([]);
            },
        });
    }

    async function generateShareLink(entry: VaultEntry, hours: number) {
        setShareLoading(true);
        setShareUrl(null);
        setShareExpires(null);
        setShareError(null);
        setCopiedShare(false);
        try {
            const res = await fileOperation(
                '/files/share',
                { path: entry.path, hours, approve_version: shareVersion },
                shareOperation,
            );
            if (!res.ok) {
                const problem = await res.json().catch(() => null);
                if (res.status === 409 && problem?.review_version) {
                    setShareOperation(problem.operation);
                    setShareVersion(problem.review_version);
                    return;
                }
                throw new Error(problem?.errors?.path?.[0] ?? `Could not create share link (HTTP ${res.status})`);
            }
            const data = (await res.json()) as { url: string; expires_at: string };
            setShareOperation('');
            setShareVersion('');
            setShareUrl(data.url);
            setShareExpires(data.expires_at);
        } catch (err) {
            setShareOperation('');
            setShareVersion('');
            setShareError(err instanceof Error ? err.message : 'Failed to create share link.');
        } finally {
            setShareLoading(false);
        }
    }

    function openShare(entry: VaultEntry) {
        setShareOperation('');
        setShareVersion('');
        setShareEntry(entry);
        setShareHours(24);
        setShareUrl(null);
        setShareExpires(null);
        setShareError(null);
        setCopiedShare(false);
    }

    async function revokeLinks(entry: VaultEntry) {
        setShareLoading(true);
        setShareError(null);
        try {
            const res = await fetch(`/files/share?path=${encodeURIComponent(entry.path)}`, {
                method: 'DELETE',
                headers: { 'X-XSRF-TOKEN': getXsrfToken(), Accept: 'application/json' },
            });
            if (!res.ok) throw new Error('Could not revoke links.');
            setShareUrl(null);
            setShareExpires(null);
            setShareEntry(null);
            pushToastOnce(res, 'Revoked all links for this file.');
        } catch (error) {
            setShareError(error instanceof Error ? error.message : 'Could not revoke links.');
        } finally {
            setShareLoading(false);
        }
    }

    async function copyShareLink() {
        if (!shareUrl) {
            return;
        }
        await navigator.clipboard.writeText(shareUrl);
        setCopiedShare(true);
        setTimeout(() => setCopiedShare(false), 2000);
    }

    function changeSort(nextSort: 'name' | 'size' | 'date') {
        const nextDir = sort === nextSort && dir === 'asc' ? 'desc' : 'asc';
        const params = new URLSearchParams();
        if (currentPath) {
            params.set('path', currentPath);
        }
        if (search) {
            params.set('q', search);
        }
        params.set('sort', nextSort);
        params.set('dir', nextDir);
        router.get(`/files?${params.toString()}`, {}, { preserveState: true, preserveScroll: true });
    }

    const folderZipHref = currentPath ? `/files/zip?path=${encodeURIComponent(currentPath)}` : '/files/zip';

    return (
        <AppLayout
            activeNav="files"
            currentFolder={currentPath}
            initialSearch={search}
            externalNewTransferOpen={newTransferOpen}
            onExternalNewTransferClose={() => setNewTransferOpen(false)}
        >
            <Head title="Your Files · Magneto" />

            <div className={`space-y-5 ${selected.length > 0 ? 'pb-20' : ''}`}>
                <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between border-b border-zinc-800/80 pb-4">
                    <div className="min-w-0 flex-1">
                        {search ? (
                            <div className="flex items-center gap-2.5">
                                <h1 className="text-xl font-semibold tracking-tight text-zinc-50">
                                    Search: &ldquo;{search}&rdquo;
                                </h1>
                                <Link
                                    href="/files"
                                    className="inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1 text-xs text-zinc-400 hover:text-zinc-100"
                                >
                                    <X className="h-3 w-3" />
                                    Clear
                                </Link>
                            </div>
                        ) : (
                            <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-sm">
                                {breadcrumbs.map((crumb, idx) => {
                                    const isLast = idx === breadcrumbs.length - 1;
                                    const href = crumb.path
                                        ? `/files?path=${encodeURIComponent(crumb.path)}`
                                        : '/files';
                                    return (
                                        <span key={crumb.path || 'root'} className="inline-flex items-center gap-1">
                                            {idx > 0 && <ChevronRight className="h-4 w-4 text-zinc-600" />}
                                            {isLast ? (
                                                <span className="font-semibold text-zinc-50 text-xl tracking-tight">
                                                    {crumb.name}
                                                </span>
                                            ) : (
                                                <Link
                                                    href={href}
                                                    className="text-zinc-400 hover:text-zinc-100 transition font-medium"
                                                >
                                                    {crumb.name}
                                                </Link>
                                            )}
                                        </span>
                                    );
                                })}
                            </nav>
                        )}
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                        <div className="inline-flex items-center rounded-lg border border-zinc-800 bg-zinc-900/80 p-0.5 text-xs">
                            {(['name', 'size', 'date'] as const).map((field) => (
                                <button
                                    key={field}
                                    type="button"
                                    onClick={() => changeSort(field)}
                                    className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 capitalize transition cursor-pointer ${
                                        sort === field
                                            ? 'bg-zinc-800 text-accent-300 font-medium'
                                            : 'text-zinc-400 hover:text-zinc-200'
                                    }`}
                                >
                                    {field}
                                    {sort === field && <ArrowDownUp className="h-3 w-3 opacity-70" />}
                                </button>
                            ))}
                        </div>

                        {!search && (
                            <div ref={actionsMenuRef} className="relative">
                                <button
                                    type="button"
                                    aria-label="Folder actions"
                                    aria-haspopup="menu"
                                    aria-expanded={actionsMenuOpen}
                                    onClick={() => setActionsMenuOpen((prev) => !prev)}
                                    className={`inline-flex h-8 w-8 items-center justify-center rounded-lg border transition cursor-pointer ${
                                        actionsMenuOpen
                                            ? 'border-zinc-700 bg-zinc-800 text-zinc-100'
                                            : 'border-zinc-800 bg-zinc-900/80 text-zinc-400 hover:border-zinc-700 hover:bg-zinc-800 hover:text-zinc-100'
                                    }`}
                                >
                                    <Ellipsis className="h-4 w-4" />
                                </button>

                                {actionsMenuOpen && (
                                    <div
                                        role="menu"
                                        className="absolute right-0 z-30 mt-1.5 w-48 rounded-xl border border-zinc-800 bg-zinc-900/95 p-1 shadow-2xl shadow-black/70 backdrop-blur-md"
                                    >
                                        <button
                                            type="button"
                                            role="menuitem"
                                            onClick={() => {
                                                setActionsMenuOpen(false);
                                                setShowNewFolder((prev) => !prev);
                                            }}
                                            className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-zinc-200 hover:bg-zinc-800 hover:text-zinc-50 transition cursor-pointer"
                                        >
                                            <FolderPlus className="h-3.5 w-3.5 text-zinc-400" />
                                            New Folder
                                        </button>
                                        {entries.length > 0 && (
                                            <a
                                                role="menuitem"
                                                href={folderZipHref}
                                                onClick={() => setActionsMenuOpen(false)}
                                                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-zinc-200 hover:bg-zinc-800 hover:text-zinc-50 transition"
                                            >
                                                <Archive className="h-3.5 w-3.5 text-accent-400" />
                                                {currentPath ? 'Folder ZIP' : 'Download All (ZIP)'}
                                            </a>
                                        )}
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                </div>

                {showNewFolder && (
                    <Card className="p-4">
                        <form onSubmit={handleCreateFolder} className="flex flex-col sm:flex-row gap-3">
                            <div className="flex-1">
                                <TextInput
                                    type="text"
                                    value={folderForm.data.name}
                                    onChange={(e) => folderForm.setData('name', e.target.value)}
                                    placeholder="Folder name"
                                    autoFocus
                                    required
                                />
                                <FieldError message={folderForm.errors.name} />
                            </div>
                            <div className="flex items-center gap-2">
                                <Button type="submit" variant="primary" size="sm" disabled={folderForm.processing}>
                                    Create
                                </Button>
                                <Button type="button" variant="ghost" size="sm" onClick={() => setShowNewFolder(false)}>
                                    Cancel
                                </Button>
                            </div>
                        </form>
                    </Card>
                )}

                {entries.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Folder className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">
                            {search ? 'No matching files found' : 'This folder is empty'}
                        </h2>
                        <p className="mt-1 text-sm text-zinc-500">
                            {search
                                ? 'Try a different filename or clear your search filter.'
                                : 'Completed downloads and extracted archives will appear here.'}
                        </p>
                        {!search && (
                            <div className="mt-5">
                                <Button type="button" variant="primary" onClick={() => setNewTransferOpen(true)}>
                                    <Plus className="h-4 w-4" />
                                    New Transfer
                                </Button>
                            </div>
                        )}
                    </Card>
                ) : (
                    <Card className="overflow-hidden">
                        <div className="overflow-x-auto">
                            <table className="w-full text-left text-sm">
                                <thead className="border-b border-zinc-800 bg-zinc-900/90 text-xs uppercase tracking-wider text-zinc-500">
                                    <tr>
                                        <th className="w-10 px-4 py-3">
                                            <input
                                                type="checkbox"
                                                checked={entries.length > 0 && selected.length === entries.length}
                                                onChange={toggleAll}
                                                aria-label="Select all entries"
                                                className="h-4 w-4 rounded accent-accent-400"
                                            />
                                        </th>
                                        <th className="px-3 py-3 font-medium">Name</th>
                                        <th className="px-3 py-3 font-medium">Size</th>
                                        <th className="px-4 py-3 text-right font-medium">Actions</th>
                                    </tr>
                                </thead>
                                <tbody className="divide-y divide-zinc-800/70">
                                    {entries.map((entry) => {
                                        const isChecked = selected.includes(entry.path);
                                        const previewKind = entry.is_dir ? null : getPreviewKind(entry.extension);

                                        return (
                                            <tr
                                                key={entry.path}
                                                className={`transition ${
                                                    isChecked ? 'bg-accent-400/5' : 'hover:bg-zinc-800/40'
                                                }`}
                                            >
                                                <td className="px-4 py-3">
                                                    <input
                                                        type="checkbox"
                                                        checked={isChecked}
                                                        onChange={() => toggleSelect(entry.path)}
                                                        aria-label={`Select ${entry.name}`}
                                                        className="h-4 w-4 rounded accent-accent-400"
                                                    />
                                                </td>
                                                <td className="px-3 py-3">
                                                    <div className="flex items-center gap-3 min-w-0">
                                                        <EntryIcon entry={entry} />
                                                        <div className="min-w-0">
                                                            {entry.is_dir ? (
                                                                <Link
                                                                    href={`/files?path=${encodeURIComponent(entry.path)}`}
                                                                    className="block truncate font-medium text-zinc-100 hover:text-accent-300 transition"
                                                                >
                                                                    {entry.name}
                                                                </Link>
                                                            ) : previewKind ? (
                                                                <button
                                                                    type="button"
                                                                    onClick={() =>
                                                                        setPreviewEntry({ entry, kind: previewKind })
                                                                    }
                                                                    className="block truncate text-left font-medium text-zinc-200 hover:text-accent-300 transition cursor-pointer"
                                                                >
                                                                    {entry.name}
                                                                </button>
                                                            ) : (
                                                                <a
                                                                    href={`/files/download?path=${encodeURIComponent(entry.path)}`}
                                                                    className="block truncate font-medium text-zinc-200 hover:text-accent-300 transition"
                                                                >
                                                                    {entry.name}
                                                                </a>
                                                            )}
                                                            <div className="flex items-center gap-2 text-xs text-zinc-500">
                                                                {entry.is_dir && entry.item_count !== undefined && (
                                                                    <span>
                                                                        {entry.item_count}{' '}
                                                                        {entry.item_count === 1 ? 'item' : 'items'}
                                                                    </span>
                                                                )}
                                                                {search && entry.path !== entry.name && (
                                                                    <span className="truncate font-mono text-[11px]">
                                                                        {entry.path}
                                                                    </span>
                                                                )}
                                                            </div>
                                                        </div>
                                                        {entry.is_archive && (
                                                            <span className="rounded-full border border-purple-500/30 bg-purple-500/10 px-2 py-0.5 text-[10px] font-medium uppercase text-purple-300">
                                                                Archive
                                                            </span>
                                                        )}
                                                    </div>
                                                </td>
                                                <td className="px-3 py-3 whitespace-nowrap text-xs text-zinc-400">
                                                    {formatBytes(entry.size)}
                                                </td>
                                                <td className="px-4 py-3 whitespace-nowrap text-right">
                                                    <div className="inline-flex items-center gap-1">
                                                        {previewKind && (
                                                            <Button
                                                                type="button"
                                                                variant="ghost"
                                                                size="sm"
                                                                title="Preview in browser"
                                                                onClick={() =>
                                                                    setPreviewEntry({ entry, kind: previewKind })
                                                                }
                                                            >
                                                                <Eye className="h-3.5 w-3.5 text-sky-400" />
                                                            </Button>
                                                        )}

                                                        {!entry.is_dir && (
                                                            <Button
                                                                type="button"
                                                                variant="ghost"
                                                                size="sm"
                                                                title="Create expiring share link"
                                                                onClick={() => openShare(entry)}
                                                            >
                                                                <Link2 className="h-3.5 w-3.5 text-zinc-300" />
                                                            </Button>
                                                        )}

                                                        {entry.is_dir ? (
                                                            <a
                                                                href={`/files/zip?path=${encodeURIComponent(entry.path)}`}
                                                                className="inline-flex items-center gap-1 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 transition"
                                                            >
                                                                <Archive className="h-3.5 w-3.5 text-accent-400" />
                                                                ZIP
                                                            </a>
                                                        ) : (
                                                            <>
                                                                {entry.is_archive && (
                                                                    <Button
                                                                        type="button"
                                                                        variant="secondary"
                                                                        size="sm"
                                                                        disabled={extractingPath !== null}
                                                                        onClick={() => handleExtract(entry)}
                                                                    >
                                                                        <PackageOpen className="h-3.5 w-3.5 text-purple-300" />
                                                                        {extractingPath === entry.path
                                                                            ? 'Extracting...'
                                                                            : 'Extract'}
                                                                    </Button>
                                                                )}
                                                                <a
                                                                    href={`/files/download?path=${encodeURIComponent(entry.path)}`}
                                                                    className="inline-flex items-center gap-1 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 transition"
                                                                >
                                                                    <Download className="h-3.5 w-3.5 text-accent-400" />
                                                                    Download
                                                                </a>
                                                            </>
                                                        )}

                                                        <Button
                                                            type="button"
                                                            variant="ghost"
                                                            size="sm"
                                                            title={`Rename ${entry.name}`}
                                                            onClick={() => openRename(entry)}
                                                        >
                                                            <Pencil className="h-3.5 w-3.5 text-zinc-400" />
                                                        </Button>

                                                        <Button
                                                            type="button"
                                                            variant="ghost"
                                                            size="sm"
                                                            title={`Move ${entry.name}`}
                                                            onClick={() => openMove([entry.path])}
                                                        >
                                                            <FolderInput className="h-3.5 w-3.5 text-zinc-400" />
                                                        </Button>

                                                        <Button
                                                            type="button"
                                                            variant="ghost"
                                                            size="sm"
                                                            title={`Delete ${entry.name}`}
                                                            onClick={() => handleDeleteSingle(entry)}
                                                        >
                                                            <Trash2 className="h-3.5 w-3.5 text-zinc-400 hover:text-red-400" />
                                                        </Button>
                                                    </div>
                                                </td>
                                            </tr>
                                        );
                                    })}
                                </tbody>
                            </table>
                        </div>
                    </Card>
                )}
            </div>

            {selected.length > 0 && (
                <div className="pointer-events-none fixed inset-x-0 bottom-5 z-30 flex justify-center px-4 lg:left-60">
                    <div
                        role="region"
                        aria-label="Selected item actions"
                        className="pointer-events-auto flex flex-wrap items-center justify-center gap-2.5 rounded-2xl border border-zinc-700/80 bg-zinc-900/95 px-3.5 py-2 text-xs shadow-2xl shadow-black/75 ring-1 ring-accent-400/20 backdrop-blur-md"
                    >
                        <span className="inline-flex items-center gap-2 pr-1 text-zinc-200">
                            <span className="inline-flex min-w-5 items-center justify-center rounded-md bg-accent-400/15 px-1.5 py-0.5 font-semibold text-accent-300">
                                {selected.length}
                            </span>
                            <span className="text-zinc-300">{selected.length === 1 ? 'item' : 'items'} selected</span>
                        </span>
                        <span className="hidden h-4 w-px bg-zinc-800 sm:block" aria-hidden="true" />
                        <div className="flex flex-wrap items-center gap-1.5">
                            <form method="POST" action="/files/zip" className="inline-flex">
                                <input type="hidden" name="resumable" value="1" />
                                <input type="hidden" name="_token" value={page.props.csrfToken ?? getXsrfToken()} />
                                {selected.map((p) => (
                                    <input key={p} type="hidden" name="paths[]" value={p} />
                                ))}
                                <Button type="submit" variant="primary" size="sm">
                                    <Download className="h-3.5 w-3.5" />
                                    Download ZIP
                                </Button>
                            </form>
                            <Button type="button" variant="secondary" size="sm" onClick={() => openMove(selected)}>
                                <FolderInput className="h-3.5 w-3.5" />
                                Move
                            </Button>
                            <Button type="button" variant="danger" size="sm" onClick={handleBulkDelete}>
                                <Trash2 className="h-3.5 w-3.5" />
                                Delete
                            </Button>
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                title="Clear selection (Esc)"
                                onClick={() => setSelected([])}
                            >
                                <X className="h-3.5 w-3.5" />
                                Clear
                            </Button>
                        </div>
                    </div>
                </div>
            )}

            {/* Rename Modal */}
            <Modal
                open={renameEntry !== null}
                onClose={() => setRenameEntry(null)}
                title="Rename item"
                maxWidth="max-w-md"
            >
                <form onSubmit={submitRename} className="space-y-4">
                    <div>
                        <label htmlFor="rename-input" className="block text-xs font-medium text-zinc-300 mb-1.5">
                            New name
                        </label>
                        <TextInput
                            id="rename-input"
                            type="text"
                            value={renameForm.data.name}
                            onChange={(e) => renameForm.setData('name', e.target.value)}
                            autoFocus
                            required
                        />
                        <FieldError message={renameForm.errors.name} />
                    </div>
                    <div className="flex justify-end gap-2">
                        <Button type="button" variant="ghost" onClick={() => setRenameEntry(null)}>
                            Cancel
                        </Button>
                        <Button type="submit" variant="primary" disabled={renameForm.processing}>
                            {renameForm.processing ? 'Renaming...' : 'Rename'}
                        </Button>
                    </div>
                </form>
            </Modal>

            {/* Move Modal */}
            <Modal
                open={movePaths !== null}
                onClose={() => setMovePaths(null)}
                title={`Move ${movePaths?.length === 1 ? 'item' : `${movePaths?.length ?? 0} items`}`}
                maxWidth="max-w-md"
            >
                <form onSubmit={submitMove} className="space-y-4">
                    <div className="space-y-2">
                        <p className="text-xs text-zinc-400">Choose destination folder:</p>
                        <div className="max-h-56 overflow-y-auto rounded-xl border border-zinc-800 bg-zinc-950/70 divide-y divide-zinc-800/60">
                            {vaultFolders.map((folder) => {
                                const isChosen = moveForm.data.destination === folder;
                                return (
                                    <button
                                        key={folder || '__root__'}
                                        type="button"
                                        onClick={() => moveForm.setData('destination', folder)}
                                        className={`flex w-full items-center justify-between px-3 py-2.5 text-left text-xs transition cursor-pointer ${
                                            isChosen
                                                ? 'bg-accent-400/15 text-accent-200 font-medium'
                                                : 'text-zinc-300 hover:bg-zinc-900'
                                        }`}
                                    >
                                        <span className="inline-flex items-center gap-2 truncate">
                                            <Folder className="h-3.5 w-3.5 text-accent-400 shrink-0" />
                                            <span className="truncate">
                                                {folder ? `Your Files / ${folder}` : 'Your Files (root)'}
                                            </span>
                                        </span>
                                        {isChosen && <Check className="h-3.5 w-3.5 shrink-0 text-accent-300" />}
                                    </button>
                                );
                            })}
                        </div>
                        <FieldError message={moveForm.errors.destination} />
                    </div>
                    <div className="flex justify-end gap-2">
                        <Button type="button" variant="ghost" onClick={() => setMovePaths(null)}>
                            Cancel
                        </Button>
                        <Button type="submit" variant="primary" disabled={moveForm.processing}>
                            {moveForm.processing ? 'Moving...' : 'Move here'}
                        </Button>
                    </div>
                </form>
            </Modal>

            {/* Media Preview Modal */}
            <Modal
                open={previewEntry !== null}
                onClose={() => setPreviewEntry(null)}
                title={previewEntry?.entry.name ?? 'Preview'}
                maxWidth="max-w-4xl"
            >
                {previewEntry && (
                    <div className="space-y-4">
                        <div className="rounded-xl border border-zinc-800 bg-black/80 overflow-hidden flex items-center justify-center">
                            {previewEntry.kind === 'video' && (
                                <video
                                    controls
                                    autoPlay
                                    className="max-h-[65vh] w-full"
                                    src={`/files/preview?path=${encodeURIComponent(previewEntry.entry.path)}`}
                                />
                            )}
                            {previewEntry.kind === 'audio' && (
                                <div className="w-full p-8">
                                    <audio
                                        controls
                                        autoPlay
                                        className="w-full"
                                        src={`/files/preview?path=${encodeURIComponent(previewEntry.entry.path)}`}
                                    />
                                </div>
                            )}
                            {previewEntry.kind === 'image' && (
                                <img
                                    src={`/files/preview?path=${encodeURIComponent(previewEntry.entry.path)}`}
                                    alt={previewEntry.entry.name}
                                    className="max-h-[65vh] max-w-full object-contain"
                                />
                            )}
                            {previewEntry.kind === 'pdf' && (
                                <iframe
                                    title={previewEntry.entry.name}
                                    src={`/files/preview?path=${encodeURIComponent(previewEntry.entry.path)}`}
                                    className="h-[65vh] w-full bg-white"
                                />
                            )}
                            {previewEntry.kind === 'text' && (
                                <pre className="max-h-[65vh] w-full overflow-auto p-4 text-xs font-mono text-zinc-200 whitespace-pre-wrap">
                                    {previewText}
                                </pre>
                            )}
                        </div>
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-400">
                            <span>{formatBytes(previewEntry.entry.size)}</span>
                            <div className="flex items-center gap-2">
                                <Button
                                    type="button"
                                    variant="secondary"
                                    size="sm"
                                    onClick={() => {
                                        const target = previewEntry.entry;
                                        setPreviewEntry(null);
                                        openShare(target);
                                    }}
                                >
                                    <Link2 className="h-3.5 w-3.5" />
                                    Share link
                                </Button>
                                <a
                                    href={`/files/download?path=${encodeURIComponent(previewEntry.entry.path)}`}
                                    className="inline-flex items-center gap-1.5 rounded-lg bg-accent-400 px-3 py-1.5 text-xs font-medium text-zinc-950 hover:bg-accent-300 transition"
                                >
                                    <Download className="h-3.5 w-3.5" />
                                    Download
                                </a>
                            </div>
                        </div>
                    </div>
                )}
            </Modal>

            <Modal
                open={extractReview !== null}
                title="Extract after a segmented scan?"
                onClose={() => {
                    if (!extractingPath) setExtractReview(null);
                }}
                maxWidth="max-w-lg"
            >
                {extractReview && (
                    <div className="space-y-4">
                        <p className="break-words text-sm leading-6 text-zinc-300">
                            ClamAV checked <strong>{extractReview.entry.name}</strong> or its contents in sections. It
                            may miss threats that require a whole file. Continue only if you trust the archive and its
                            contents.
                        </p>
                        <div className="flex justify-end gap-2">
                            <Button
                                variant="secondary"
                                disabled={!!extractingPath}
                                onClick={() => setExtractReview(null)}
                            >
                                Cancel
                            </Button>
                            <Button
                                variant="primary"
                                disabled={!!extractingPath}
                                onClick={() =>
                                    handleExtract(extractReview.entry, extractReview.version, extractReview.operation)
                                }
                            >
                                {extractingPath ? 'Checking…' : 'Extract anyway'}
                            </Button>
                        </div>
                    </div>
                )}
            </Modal>

            {/* Signed Expiring Share Link Modal */}
            <Modal
                open={shareEntry !== null}
                onClose={() => {
                    if (!shareLoading) setShareEntry(null);
                }}
                title="Temporary signed download link"
                maxWidth="max-w-lg"
            >
                {shareEntry && (
                    <div className="space-y-4">
                        <p className="text-xs text-zinc-400">
                            Anyone with this signed URL can download{' '}
                            <strong className="text-zinc-200">{shareEntry.name}</strong> without signing in until it
                            expires.
                        </p>

                        <div className="flex items-center gap-2">
                            <span className="text-xs text-zinc-400">Expires in:</span>
                            {[
                                { label: '1 hour', hours: 1 },
                                { label: '24 hours', hours: 24 },
                                { label: '7 days', hours: 168 },
                            ].map((opt) => (
                                <Button
                                    key={opt.hours}
                                    type="button"
                                    size="sm"
                                    variant={shareHours === opt.hours ? 'primary' : 'secondary'}
                                    disabled={shareLoading}
                                    onClick={() => {
                                        setShareOperation('');
                                        setShareVersion('');
                                        setShareHours(opt.hours);
                                        setShareUrl(null);
                                        setShareExpires(null);
                                    }}
                                >
                                    {opt.label}
                                </Button>
                            ))}
                        </div>

                        {shareVersion && (
                            <p
                                role="alert"
                                className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-sm leading-5 text-amber-200"
                            >
                                ClamAV checked every section separately. It may miss threats that require the whole
                                file. Only share this file if you trust its source.
                            </p>
                        )}
                        {shareError && <FieldError message={shareError} />}
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <Button
                                type="button"
                                size="sm"
                                variant="secondary"
                                disabled={shareLoading}
                                onClick={() => revokeLinks(shareEntry)}
                            >
                                Revoke all links
                            </Button>
                            {!shareUrl && (
                                <Button
                                    type="button"
                                    size="sm"
                                    variant="primary"
                                    disabled={shareLoading}
                                    onClick={() => generateShareLink(shareEntry, shareHours)}
                                >
                                    {shareLoading
                                        ? 'Working…'
                                        : shareVersion
                                          ? 'Share after segmented scan'
                                          : 'Create link'}
                                </Button>
                            )}
                        </div>

                        {shareUrl && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2">
                                    <TextInput
                                        type="text"
                                        aria-label="Download link"
                                        readOnly
                                        value={shareUrl}
                                        onFocus={(e) => e.currentTarget.select()}
                                        className="flex-1 rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-200"
                                    />
                                    <Button type="button" variant="primary" size="sm" onClick={copyShareLink}>
                                        {copiedShare ? (
                                            <>
                                                <Check className="h-3.5 w-3.5" />
                                                Copied
                                            </>
                                        ) : (
                                            <>
                                                <Copy className="h-3.5 w-3.5" />
                                                Copy
                                            </>
                                        )}
                                    </Button>
                                </div>
                                {shareExpires && (
                                    <p className="text-[11px] text-zinc-500">
                                        Valid until {new Date(shareExpires).toLocaleString()}
                                    </p>
                                )}
                            </div>
                        )}
                    </div>
                )}
            </Modal>
        </AppLayout>
    );
}

function EntryIcon({ entry }: { entry: VaultEntry }) {
    if (entry.is_dir) {
        return <Folder className="h-5 w-5 text-accent-400 shrink-0" />;
    }
    if (entry.is_archive) {
        return <FileArchive className="h-5 w-5 text-purple-400 shrink-0" />;
    }
    const ext = entry.extension;
    if (['mp4', 'mkv', 'mov', 'avi', 'webm'].includes(ext)) {
        return <FileVideo className="h-5 w-5 text-sky-400 shrink-0" />;
    }
    if (['mp3', 'flac', 'wav', 'aac', 'ogg', 'm4a'].includes(ext)) {
        return <FileAudio className="h-5 w-5 text-emerald-400 shrink-0" />;
    }
    if (['jpg', 'jpeg', 'png', 'gif', 'webp', 'svg', 'avif'].includes(ext)) {
        return <FileImage className="h-5 w-5 text-pink-400 shrink-0" />;
    }
    if (['pdf', 'txt', 'md', 'json', 'csv', 'log'].includes(ext)) {
        return <FileText className="h-5 w-5 text-zinc-300 shrink-0" />;
    }
    return <File className="h-5 w-5 text-zinc-400 shrink-0" />;
}
