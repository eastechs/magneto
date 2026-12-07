import { Head, Link, router, usePage } from '@inertiajs/react';
import { File, Folder, RotateCcw, Trash2 } from 'lucide-react';
import { Button, Card } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import { type SharedProps, type TrashItem, formatBytes } from '../../types/magneto';

type Props = {
    items: TrashItem[];
};

export default function Index({ items }: Props) {
    const page = usePage<SharedProps>();
    const trashEnabled = page.props.auth?.user?.trash_enabled ?? true;
    const totalSize = items.reduce((sum, item) => sum + item.size_bytes, 0);

    function handleRestore(item: TrashItem) {
        router.post(`/trash/${item.id}/restore`, {}, { preserveScroll: true });
    }

    function handleDelete(item: TrashItem) {
        router.delete(`/trash/${item.id}`, { preserveScroll: true });
    }

    function handleEmpty() {
        router.post('/trash/empty', {}, { preserveScroll: true });
    }

    return (
        <AppLayout activeNav="trash">
            <Head title="Trash · Magneto" />

            <div className="space-y-6">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between border-b border-zinc-800/80 pb-4">
                    <div>
                        <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">Trash</h1>
                        <p className="mt-1 text-sm text-zinc-400">
                            {trashEnabled ? (
                                <>
                                    Deleted files are kept for 14 days before permanent removal.
                                    {items.length > 0 && ` Currently using ${formatBytes(totalSize)}.`}
                                </>
                            ) : (
                                <>
                                    Trash is currently disabled — deleted files are removed permanently.{' '}
                                    <Link href="/settings" className="text-accent-300 hover:underline">
                                        Enable in Settings
                                    </Link>
                                    .
                                </>
                            )}
                        </p>
                    </div>
                    {items.length > 0 && (
                        <Button type="button" variant="danger" size="sm" onClick={handleEmpty}>
                            <Trash2 className="h-3.5 w-3.5" />
                            Empty Trash ({items.length})
                        </Button>
                    )}
                </div>

                {items.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Trash2 className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">Trash is empty</h2>
                        <p className="mt-1 text-sm text-zinc-500 max-w-md mx-auto">
                            When &ldquo;Move deleted files to trash&rdquo; is enabled in Settings, deleted files wait
                            here for 14 days so you can restore them anytime.
                        </p>
                    </Card>
                ) : (
                    <Card className="overflow-hidden">
                        <ul className="divide-y divide-zinc-800/70">
                            {items.map((item) => {
                                const daysLeft = Math.max(
                                    1,
                                    Math.ceil(
                                        (new Date(item.expires_at).getTime() - Date.now()) / (1000 * 60 * 60 * 24),
                                    ),
                                );
                                return (
                                    <li
                                        key={item.id}
                                        className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between px-4 py-3.5 hover:bg-zinc-900/60 transition"
                                    >
                                        <div className="flex items-start gap-3 min-w-0">
                                            {item.is_dir ? (
                                                <Folder className="h-5 w-5 text-accent-400 shrink-0 mt-0.5" />
                                            ) : (
                                                <File className="h-5 w-5 text-zinc-400 shrink-0 mt-0.5" />
                                            )}
                                            <div className="min-w-0">
                                                <div className="truncate text-sm font-medium text-zinc-100">
                                                    {item.name}
                                                </div>
                                                <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-zinc-500">
                                                    <span className="truncate">
                                                        Original: Your Files / {item.original_path}
                                                    </span>
                                                    <span>{formatBytes(item.size_bytes)}</span>
                                                    <span>
                                                        Purges in {daysLeft} {daysLeft === 1 ? 'day' : 'days'}
                                                    </span>
                                                </div>
                                            </div>
                                        </div>

                                        <div className="flex items-center gap-2 shrink-0">
                                            <Button
                                                type="button"
                                                variant="secondary"
                                                size="sm"
                                                onClick={() => handleRestore(item)}
                                            >
                                                <RotateCcw className="h-3.5 w-3.5" />
                                                Restore
                                            </Button>
                                            <Button
                                                type="button"
                                                variant="ghost"
                                                size="sm"
                                                title="Delete permanently"
                                                onClick={() => handleDelete(item)}
                                            >
                                                <Trash2 className="h-3.5 w-3.5 text-zinc-400 hover:text-red-400" />
                                            </Button>
                                        </div>
                                    </li>
                                );
                            })}
                        </ul>
                    </Card>
                )}
            </div>
        </AppLayout>
    );
}
