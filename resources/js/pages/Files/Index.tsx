import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import {
    AlertTriangle,
    Archive,
    ChevronRight,
    Download,
    File,
    FileArchive,
    FileAudio,
    FileImage,
    FileText,
    FileVideo,
    Folder,
    FolderPlus,
    PackageOpen,
    Trash2,
} from 'lucide-react';
import { type FormEvent, useEffect, useState } from 'react';
import { Button, Card, FieldError, TextInput } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import { type Breadcrumb, type DiskStats, type VaultEntry, formatBytes } from '../../types/magneto';

type Props = {
    currentPath: string;
    parentPath: string;
    breadcrumbs: Breadcrumb[];
    entries: VaultEntry[];
    storage: DiskStats;
    scannerEngine: string;
};

export default function Index({ currentPath, breadcrumbs, entries, storage, scannerEngine }: Props) {
    const [selected, setSelected] = useState<string[]>([]);
    const [showNewFolder, setShowNewFolder] = useState(false);
    const [extractingPath, setExtractingPath] = useState<string | null>(null);
    const pageErrors = usePage<{ errors?: Record<string, string> }>().props.errors;

    const folderForm = useForm({
        parent: currentPath,
        name: '',
    });

    useEffect(() => {
        setSelected([]);
        setShowNewFolder(false);
        folderForm.setData('parent', currentPath);
    }, [currentPath]);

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

    function handleExtract(entry: VaultEntry) {
        if (extractingPath) {
            return;
        }
        setExtractingPath(entry.path);
        router.post(
            '/files/extract',
            { path: entry.path },
            {
                preserveScroll: true,
                onFinish: () => setExtractingPath(null),
            },
        );
    }

    function handleDelete(entry: VaultEntry) {
        router.delete(`/files?path=${encodeURIComponent(entry.path)}`, {
            preserveScroll: true,
            onSuccess: () => {
                setSelected((prev) => prev.filter((p) => p !== entry.path));
            },
        });
    }

    function selectedZipHref(): string {
        const params = new URLSearchParams();
        for (const p of selected) {
            params.append('paths', p);
        }
        return `/files/zip?${params.toString()}`;
    }

    const folderZipHref = currentPath ? `/files/zip?path=${encodeURIComponent(currentPath)}` : '/files/zip';

    return (
        <AppLayout activeNav="files" storage={storage} scannerEngine={scannerEngine}>
            <Head title="Files · Magneto" />

            <div className="space-y-5">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                        <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-sm">
                            {breadcrumbs.map((crumb, idx) => {
                                const isLast = idx === breadcrumbs.length - 1;
                                const href = crumb.path ? `/files?path=${encodeURIComponent(crumb.path)}` : '/files';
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
                        <p className="mt-1 text-xs text-zinc-500 font-mono">{storage.storage_path}</p>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                        <Button
                            type="button"
                            variant="secondary"
                            size="sm"
                            onClick={() => setShowNewFolder((prev) => !prev)}
                        >
                            <FolderPlus className="h-4 w-4" />
                            New Folder
                        </Button>
                        {entries.length > 0 && (
                            <a
                                href={folderZipHref}
                                className="inline-flex items-center gap-1.5 rounded-lg bg-amber-400 px-3 py-1.5 text-xs font-medium text-zinc-950 hover:bg-amber-300 transition"
                            >
                                <Archive className="h-4 w-4" />
                                Download Folder ZIP
                            </a>
                        )}
                    </div>
                </div>

                {pageErrors?.path && (
                    <div
                        role="alert"
                        className="flex items-center gap-2 rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-3 text-xs text-red-200"
                    >
                        <AlertTriangle className="h-4 w-4 shrink-0 text-red-400" />
                        <span>{pageErrors.path}</span>
                    </div>
                )}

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

                {selected.length > 0 && (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-400/30 bg-amber-400/10 px-4 py-2.5 text-xs text-amber-200">
                        <span>
                            <strong>{selected.length}</strong> {selected.length === 1 ? 'item' : 'items'} selected
                        </span>
                        <div className="flex items-center gap-2">
                            <a
                                href={selectedZipHref()}
                                className="inline-flex items-center gap-1.5 rounded-lg bg-amber-400 px-3 py-1.5 text-xs font-medium text-zinc-950 hover:bg-amber-300 transition"
                            >
                                <Download className="h-3.5 w-3.5" />
                                Bundle Selected into ZIP
                            </a>
                            <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])}>
                                Clear
                            </Button>
                        </div>
                    </div>
                )}

                {entries.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Folder className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">This folder is empty</h2>
                        <p className="mt-1 text-sm text-zinc-500">
                            Completed downloads and extracted archives will appear here.
                        </p>
                        <div className="mt-5">
                            <Link
                                href="/transfers"
                                className="inline-flex items-center gap-2 rounded-lg bg-amber-400 px-4 py-2 text-sm font-medium text-zinc-950 hover:bg-amber-300 transition"
                            >
                                Add a transfer
                            </Link>
                        </div>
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
                                                className="h-4 w-4 rounded border-zinc-700 bg-zinc-950 accent-amber-400"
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
                                        return (
                                            <tr
                                                key={entry.path}
                                                className={`transition ${
                                                    isChecked ? 'bg-amber-400/5' : 'hover:bg-zinc-800/40'
                                                }`}
                                            >
                                                <td className="px-4 py-3">
                                                    <input
                                                        type="checkbox"
                                                        checked={isChecked}
                                                        onChange={() => toggleSelect(entry.path)}
                                                        aria-label={`Select ${entry.name}`}
                                                        className="h-4 w-4 rounded border-zinc-700 bg-zinc-950 accent-amber-400"
                                                    />
                                                </td>
                                                <td className="px-3 py-3">
                                                    <div className="flex items-center gap-3 min-w-0">
                                                        <EntryIcon entry={entry} />
                                                        <div className="min-w-0">
                                                            {entry.is_dir ? (
                                                                <Link
                                                                    href={`/files?path=${encodeURIComponent(entry.path)}`}
                                                                    className="block truncate font-medium text-zinc-100 hover:text-amber-300 transition"
                                                                >
                                                                    {entry.name}
                                                                </Link>
                                                            ) : (
                                                                <a
                                                                    href={`/files/download?path=${encodeURIComponent(
                                                                        entry.path,
                                                                    )}`}
                                                                    className="block truncate font-medium text-zinc-200 hover:text-amber-300 transition"
                                                                >
                                                                    {entry.name}
                                                                </a>
                                                            )}
                                                            {entry.is_dir && entry.item_count !== undefined && (
                                                                <span className="text-xs text-zinc-500">
                                                                    {entry.item_count}{' '}
                                                                    {entry.item_count === 1 ? 'item' : 'items'}
                                                                </span>
                                                            )}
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
                                                    <div className="inline-flex items-center gap-1.5">
                                                        {entry.is_dir ? (
                                                            <a
                                                                href={`/files/zip?path=${encodeURIComponent(
                                                                    entry.path,
                                                                )}`}
                                                                className="inline-flex items-center gap-1 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 transition"
                                                            >
                                                                <Archive className="h-3.5 w-3.5 text-amber-400" />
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
                                                                    href={`/files/download?path=${encodeURIComponent(
                                                                        entry.path,
                                                                    )}`}
                                                                    className="inline-flex items-center gap-1 rounded-lg border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 transition"
                                                                >
                                                                    <Download className="h-3.5 w-3.5 text-amber-400" />
                                                                    Download
                                                                </a>
                                                            </>
                                                        )}

                                                        <Button
                                                            type="button"
                                                            variant="ghost"
                                                            size="sm"
                                                            title={`Delete ${entry.name}`}
                                                            onClick={() => handleDelete(entry)}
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
        </AppLayout>
    );
}

function EntryIcon({ entry }: { entry: VaultEntry }) {
    if (entry.is_dir) {
        return <Folder className="h-5 w-5 text-amber-400 shrink-0" />;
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
