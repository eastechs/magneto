import { Link, router, usePage } from '@inertiajs/react';
import {
    DownloadCloud,
    FolderOpen,
    HardDrive,
    LogOut,
    Magnet,
    Plus,
    Rss,
    Search,
    Settings,
    Shield,
    X,
} from 'lucide-react';
import { type FormEvent, type ReactNode, useEffect, useRef, useState } from 'react';
import NewTransferModal from '../components/NewTransferModal';
import { Button } from '../components/ui';
import { type SharedProps, applyAccentTheme, formatBytes } from '../types/magneto';

export default function AppLayout({
    activeNav,
    currentFolder = '',
    initialSearch = '',
    externalNewTransferOpen,
    onExternalNewTransferClose,
    initialMagnetSource = '',
    children,
}: {
    activeNav: 'files' | 'transfers' | 'rss' | 'settings';
    currentFolder?: string;
    initialSearch?: string;
    externalNewTransferOpen?: boolean;
    onExternalNewTransferClose?: () => void;
    initialMagnetSource?: string;
    children: ReactNode;
}) {
    const page = usePage<SharedProps>();
    const user = page.props.auth?.user ?? null;
    const storage = page.props.storage;
    const scannerEngine = page.props.scannerEngine;
    const activeCount = page.props.activeTransfersCount ?? 0;

    const rawToast = page.flash?.toast;
    const toastMessage = typeof rawToast === 'string' ? rawToast : null;
    const [dismissedToast, setDismissedToast] = useState<string | null>(null);
    const [modalOpen, setModalOpen] = useState(false);
    const [desktopMagnet, setDesktopMagnet] = useState('');
    const [desktopTorrent, setDesktopTorrent] = useState<File | null>(null);
    const [searchText, setSearchText] = useState(initialSearch);
    const searchRef = useRef<HTMLInputElement | null>(null);

    const desktop = typeof window !== 'undefined' ? window.magnetoDesktop : undefined;
    const isMacDesktop = Boolean(desktop?.isDesktop && desktop.platform === 'darwin');

    useEffect(() => {
        applyAccentTheme(user?.theme);
    }, [user?.theme]);

    useEffect(() => {
        desktop?.setActiveCount(activeCount);
    }, [desktop, activeCount]);

    useEffect(() => {
        if (!desktop?.isDesktop) {
            return;
        }
        const offNew = desktop.onOpenNewTransfer(() => {
            setDesktopMagnet('');
            setDesktopTorrent(null);
            setModalOpen(true);
        });
        const offMagnet = desktop.onOpenMagnet((magnetUrl) => {
            setDesktopTorrent(null);
            setDesktopMagnet(magnetUrl);
            setModalOpen(true);
        });
        const offTorrent = desktop.onOpenTorrent(({ name, base64 }) => {
            try {
                const binary = atob(base64);
                const bytes = new Uint8Array(binary.length);
                for (let i = 0; i < binary.length; i++) {
                    bytes[i] = binary.charCodeAt(i);
                }
                const file = new File([bytes], name || 'download.torrent', {
                    type: 'application/x-bittorrent',
                });
                setDesktopMagnet('');
                setDesktopTorrent(file);
                setModalOpen(true);
            } catch {
                // Ignore malformed payload
            }
        });
        return () => {
            offNew();
            offMagnet();
            offTorrent();
        };
    }, [desktop]);

    useEffect(() => {
        setDismissedToast(null);
    }, [toastMessage]);

    useEffect(() => {
        setSearchText(initialSearch);
    }, [initialSearch]);

    // Global "/" shortcut to jump to search bar (just like put.io)...
    useEffect(() => {
        function onKeyDown(e: KeyboardEvent) {
            if (
                e.key === '/' &&
                !e.metaKey &&
                !e.ctrlKey &&
                !e.altKey &&
                document.activeElement?.tagName !== 'INPUT' &&
                document.activeElement?.tagName !== 'TEXTAREA'
            ) {
                e.preventDefault();
                searchRef.current?.focus();
            }
        }
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, []);

    function handleSearchSubmit(e: FormEvent) {
        e.preventDefault();
        const trimmed = searchText.trim();
        router.get(trimmed ? `/files?q=${encodeURIComponent(trimmed)}` : '/files');
    }

    const isModalOpen = modalOpen || Boolean(externalNewTransferOpen);
    function closeModal() {
        setModalOpen(false);
        setDesktopMagnet('');
        setDesktopTorrent(null);
        onExternalNewTransferClose?.();
    }

    const visibleToast = toastMessage && dismissedToast !== toastMessage ? toastMessage : null;

    const usedPercent =
        storage && storage.total_bytes > 0
            ? Math.min(100, Math.round(((storage.total_bytes - storage.free_bytes) / storage.total_bytes) * 100))
            : 0;

    return (
        <div className="min-h-screen bg-zinc-950 text-zinc-100 flex flex-col">
            <header
                className={`sticky top-0 z-30 h-14 border-b border-zinc-800/80 bg-zinc-950/95 backdrop-blur flex items-center justify-between gap-3 pr-4 lg:pr-5 ${
                    isMacDesktop ? 'pl-20 magneto-drag' : 'pl-4 lg:pl-5'
                }`}
            >
                <Link
                    href="/files"
                    className={`flex items-center gap-2.5 shrink-0 magneto-no-drag ${isMacDesktop ? 'lg:w-40' : 'lg:w-56'}`}
                >
                    <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-accent-400 text-zinc-950 shadow-sm shadow-accent-500/20">
                        <Magnet className="h-4.5 w-4.5" />
                    </span>
                    <span className="text-base font-bold tracking-tight text-zinc-50">magneto</span>
                </Link>

                <form onSubmit={handleSearchSubmit} className="flex-1 max-w-md mx-auto magneto-no-drag">
                    <div className="relative">
                        <Search className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-zinc-500" />
                        <input
                            ref={searchRef}
                            type="search"
                            value={searchText}
                            onChange={(e) => setSearchText(e.target.value)}
                            placeholder="Search in Magneto"
                            aria-label="Search files"
                            className="w-full rounded-lg border border-zinc-800 bg-zinc-900/90 pl-9 pr-9 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-accent-400/70 focus:outline-none focus:ring-2 focus:ring-accent-400/20"
                        />
                        <kbd className="pointer-events-none hidden sm:inline-flex absolute right-2.5 top-1/2 -translate-y-1/2 rounded border border-zinc-700 bg-zinc-800 px-1.5 py-0.5 text-[10px] font-mono text-zinc-400">
                            /
                        </kbd>
                    </div>
                </form>

                <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() => setModalOpen(true)}
                    className="shrink-0 uppercase tracking-wide font-semibold px-3.5 py-2 magneto-no-drag"
                >
                    <Plus className="h-3.5 w-3.5 stroke-[2.5]" />
                    <span className="hidden sm:inline">New Transfer</span>
                    <span className="sm:hidden">New</span>
                </Button>
            </header>

            <div className="flex-1 flex flex-col lg:flex-row lg:items-start min-h-0">
                <aside className="w-full lg:w-60 lg:shrink-0 lg:sticky lg:top-14 lg:h-[calc(100vh-3.5rem)] lg:overflow-y-auto border-b lg:border-b-0 lg:border-r border-zinc-800/80 bg-zinc-950/90 flex flex-col justify-between">
                    <nav className="p-3.5 flex lg:flex-col gap-1">
                        <Link
                            href="/files"
                            className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'files'
                                    ? 'bg-zinc-800/90 text-accent-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <FolderOpen className="h-4 w-4" />
                            Files
                        </Link>
                        <Link
                            href="/transfers"
                            className={`flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'transfers'
                                    ? 'bg-zinc-800/90 text-accent-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <span className="inline-flex items-center gap-2.5">
                                <DownloadCloud className="h-4 w-4" />
                                Transfers
                            </span>
                            {activeCount > 0 && (
                                <span className="rounded-full bg-accent-400/20 px-2 py-0.5 text-[11px] font-semibold text-accent-300">
                                    {activeCount}
                                </span>
                            )}
                        </Link>
                        <Link
                            href="/rss"
                            className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'rss'
                                    ? 'bg-zinc-800/90 text-accent-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <Rss className="h-4 w-4" />
                            RSS Automation
                        </Link>
                        <Link
                            href="/settings"
                            className={`flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition ${
                                activeNav === 'settings'
                                    ? 'bg-zinc-800/90 text-accent-300'
                                    : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100'
                            }`}
                        >
                            <Settings className="h-4 w-4" />
                            Settings
                        </Link>
                    </nav>

                    <div className="p-4 space-y-3 border-t border-zinc-800/70">
                        {storage && (
                            <div className="rounded-xl border border-zinc-800/80 bg-zinc-900/60 p-3">
                                <div className="flex items-center justify-between text-xs text-zinc-400">
                                    <span className="inline-flex items-center gap-1.5 font-medium text-zinc-300">
                                        <HardDrive className="h-3.5 w-3.5 text-accent-400" />
                                        Vault
                                    </span>
                                    <span>{formatBytes(storage.used_bytes)}</span>
                                </div>
                                <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                                    <div
                                        className="h-full rounded-full bg-accent-400 transition-all"
                                        style={{ width: `${usedPercent}%` }}
                                    />
                                </div>
                                <div className="mt-1.5 flex items-center justify-between text-[11px] text-zinc-500">
                                    <span>{formatBytes(storage.free_bytes)} free</span>
                                    <Link href="/settings" title="Server settings" className="hover:text-zinc-300">
                                        <Settings className="h-3 w-3" />
                                    </Link>
                                </div>
                            </div>
                        )}

                        {scannerEngine && (
                            <div className="flex items-center gap-2 rounded-lg border border-zinc-800/70 bg-zinc-900/40 px-3 py-1.5 text-xs text-zinc-400">
                                <Shield className="h-3.5 w-3.5 text-zinc-500 shrink-0" />
                                <span className="truncate">
                                    Scanner: <span className="text-zinc-300 font-medium">{scannerEngine}</span>
                                </span>
                            </div>
                        )}

                        {user && (
                            <div className="flex items-center justify-between gap-2 pt-1">
                                <Link
                                    href="/settings"
                                    className="min-w-0 flex-1 rounded-lg px-1.5 py-1 -mx-1.5 hover:bg-zinc-900 transition"
                                >
                                    <div className="truncate text-sm font-medium text-zinc-200">{user.name}</div>
                                    <div className="truncate text-xs text-zinc-500">{user.email}</div>
                                </Link>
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
                                className="mb-5 flex items-center justify-between gap-3 rounded-xl border border-accent-400/30 bg-accent-400/10 px-4 py-3 text-sm text-accent-200"
                            >
                                <span>{visibleToast}</span>
                                <button
                                    type="button"
                                    onClick={() => setDismissedToast(visibleToast)}
                                    className="rounded-md p-1 text-accent-300/80 hover:bg-accent-400/10 hover:text-accent-200 cursor-pointer"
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

            <NewTransferModal
                open={isModalOpen}
                onClose={closeModal}
                initialSource={desktopMagnet || initialMagnetSource}
                initialTorrentFile={desktopTorrent}
                defaultFolder={currentFolder}
            />
        </div>
    );
}
