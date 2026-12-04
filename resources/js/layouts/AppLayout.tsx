import { Link, usePage } from '@inertiajs/react';
import { DownloadCloud, FolderOpen, HardDrive, LogOut, Magnet, Shield, X } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';
import { type DiskStats, type SharedProps, formatBytes } from '../types/magneto';

export default function AppLayout({
    activeNav,
    storage,
    scannerEngine,
    children,
}: {
    activeNav: 'transfers' | 'files';
    storage?: DiskStats;
    scannerEngine?: string;
    children: ReactNode;
}) {
    const page = usePage<SharedProps>();
    const user = page.props.auth?.user ?? null;
    const rawToast = page.flash?.toast;
    const toastMessage = typeof rawToast === 'string' ? rawToast : null;
    const [dismissedToast, setDismissedToast] = useState<string | null>(null);

    useEffect(() => {
        setDismissedToast(null);
    }, [toastMessage]);

    const visibleToast = toastMessage && dismissedToast !== toastMessage ? toastMessage : null;

    const usedPercent =
        storage && storage.total_bytes > 0
            ? Math.min(100, Math.round(((storage.total_bytes - storage.free_bytes) / storage.total_bytes) * 100))
            : 0;

    return (
        <div className="min-h-screen bg-zinc-950 text-zinc-100 flex flex-col lg:flex-row">
            <aside className="w-full lg:w-64 lg:shrink-0 border-b lg:border-b-0 lg:border-r border-zinc-800/80 bg-zinc-950/90 flex flex-col justify-between">
                <div className="p-5">
                    <Link href="/transfers" className="flex items-center gap-2.5 group">
                        <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-amber-400 text-zinc-950 shadow-sm shadow-amber-500/20">
                            <Magnet className="h-5 w-5" />
                        </span>
                        <div>
                            <div className="text-base font-semibold tracking-tight text-zinc-50">Magneto</div>
                            <div className="text-[11px] text-zinc-500">Self-Hosted Cloud Fetcher</div>
                        </div>
                    </Link>

                    <nav className="mt-7 flex lg:flex-col gap-1.5">
                        <Link
                            href="/transfers"
                            className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'transfers'
                                    ? 'bg-zinc-800/90 text-amber-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <DownloadCloud className="h-4 w-4" />
                            Transfers
                        </Link>
                        <Link
                            href="/files"
                            className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'files'
                                    ? 'bg-zinc-800/90 text-amber-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <FolderOpen className="h-4 w-4" />
                            Files
                        </Link>
                    </nav>
                </div>

                <div className="p-5 space-y-4 border-t border-zinc-800/70">
                    {storage && (
                        <div className="rounded-xl border border-zinc-800/80 bg-zinc-900/60 p-3.5">
                            <div className="flex items-center justify-between text-xs text-zinc-400">
                                <span className="inline-flex items-center gap-1.5 font-medium text-zinc-300">
                                    <HardDrive className="h-3.5 w-3.5 text-amber-400" />
                                    Vault Storage
                                </span>
                                <span>{formatBytes(storage.used_bytes)}</span>
                            </div>
                            <div className="mt-2.5 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                                <div
                                    className="h-full rounded-full bg-amber-400 transition-all"
                                    style={{ width: `${usedPercent}%` }}
                                />
                            </div>
                            <div className="mt-2 flex items-center justify-between text-[11px] text-zinc-500">
                                <span>{formatBytes(storage.free_bytes)} free</span>
                                <span>{usedPercent}% disk</span>
                            </div>
                        </div>
                    )}

                    {scannerEngine && (
                        <div className="flex items-center gap-2 rounded-lg border border-zinc-800/70 bg-zinc-900/40 px-3 py-2 text-xs text-zinc-400">
                            <Shield className="h-3.5 w-3.5 text-zinc-500 shrink-0" />
                            <span className="truncate">
                                Scanner: <span className="text-zinc-300 font-medium">{scannerEngine}</span>
                            </span>
                        </div>
                    )}

                    {user && (
                        <div className="flex items-center justify-between gap-2 pt-1">
                            <div className="min-w-0">
                                <div className="truncate text-sm font-medium text-zinc-200">{user.name}</div>
                                <div className="truncate text-xs text-zinc-500">{user.email}</div>
                            </div>
                            <Link
                                href="/logout"
                                method="post"
                                as="button"
                                title="Sign out"
                                className="rounded-lg p-2 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer"
                            >
                                <LogOut className="h-4 w-4" />
                            </Link>
                        </div>
                    )}
                </div>
            </aside>

            <main className="flex-1 min-w-0">
                <div className="mx-auto max-w-6xl px-4 py-6 sm:px-6 lg:px-8">
                    {visibleToast && (
                        <div
                            role="status"
                            className="mb-5 flex items-center justify-between gap-3 rounded-xl border border-amber-400/30 bg-amber-400/10 px-4 py-3 text-sm text-amber-200"
                        >
                            <span>{visibleToast}</span>
                            <button
                                type="button"
                                onClick={() => setDismissedToast(visibleToast)}
                                className="rounded-md p-1 text-amber-300/80 hover:bg-amber-400/10 hover:text-amber-200 cursor-pointer"
                                aria-label="Dismiss message"
                            >
                                <X className="h-4 w-4" />
                            </button>
                        </div>
                    )}
                    {children}
                </div>
            </main>
        </div>
    );
}
