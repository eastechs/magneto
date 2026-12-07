import { Head, Link, router } from '@inertiajs/react';
import { AlertTriangle, Folder, Pause, Pencil, Play, Plus, RefreshCw, Rss, Trash2, Video } from 'lucide-react';
import { useState } from 'react';
import { Button, Card } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import type { RSSFeed } from '../../types/magneto';

type Props = {
    feeds: RSSFeed[];
};

export default function Index({ feeds }: Props) {
    const [checkingId, setCheckingId] = useState<number | null>(null);

    function handleCheck(feed: RSSFeed) {
        if (checkingId !== null) {
            return;
        }
        setCheckingId(feed.id);
        router.post(
            `/rss/${feed.id}/check`,
            {},
            {
                preserveScroll: true,
                onFinish: () => setCheckingId(null),
            },
        );
    }

    function handleToggle(feed: RSSFeed) {
        router.post(`/rss/${feed.id}/toggle`, {}, { preserveScroll: true });
    }

    function handleDelete(feed: RSSFeed) {
        router.delete(`/rss/${feed.id}`, { preserveScroll: true });
    }

    return (
        <AppLayout activeNav="rss">
            <Head title="RSS Automation · Magneto" />

            <div className="space-y-6">
                <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between border-b border-accent-400/50 pb-4">
                    <div>
                        <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">RSS Automation</h1>
                        <p className="mt-1 text-sm text-zinc-400">
                            Automatically fetch torrents, magnets, files, or YouTube channels from RSS/Atom feeds every
                            10 minutes.
                        </p>
                    </div>
                    <Link
                        href="/rss/create"
                        className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-accent-400 px-3.5 py-2 text-xs font-semibold uppercase tracking-wide text-zinc-950 hover:bg-accent-300 transition shrink-0"
                    >
                        <Plus className="h-3.5 w-3.5 stroke-[2.5]" />
                        Add RSS Feed
                    </Link>
                </div>

                {feeds.length === 0 ? (
                    <Card className="p-12 text-center">
                        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-zinc-800/80 text-zinc-400">
                            <Rss className="h-6 w-6" />
                        </div>
                        <h2 className="mt-4 text-base font-medium text-zinc-200">No RSS feeds configured</h2>
                        <p className="mt-1 text-sm text-zinc-500 max-w-md mx-auto">
                            Subscribe to any RSS or Atom feed with include/exclude keyword filters so Magneto queues
                            matching items automatically.
                        </p>
                        <div className="mt-5">
                            <Link
                                href="/rss/create"
                                className="inline-flex items-center gap-2 rounded-lg bg-accent-400 px-4 py-2 text-sm font-medium text-zinc-950 hover:bg-accent-300 transition"
                            >
                                <Plus className="h-4 w-4" />
                                Add RSS Feed
                            </Link>
                        </div>
                    </Card>
                ) : (
                    <div className="space-y-3">
                        {feeds.map((feed) => (
                            <Card key={feed.id} className="p-4 sm:p-5">
                                <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                                    <div className="min-w-0 flex-1 space-y-1.5">
                                        <div className="flex flex-wrap items-center gap-2">
                                            <h2 className="text-sm font-semibold text-zinc-100">{feed.name}</h2>
                                            <span
                                                className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                                                    feed.paused
                                                        ? 'border-zinc-700 bg-zinc-800 text-zinc-400'
                                                        : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                                                }`}
                                            >
                                                {feed.paused ? 'Paused' : 'Active'}
                                            </span>
                                            {feed.use_ytdlp && (
                                                <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/10 px-2 py-0.5 text-[11px] font-medium text-rose-300">
                                                    <Video className="h-3 w-3" />
                                                    yt-dlp ({feed.media_format})
                                                </span>
                                            )}
                                            {feed.prune_oldest_on_low_space && (
                                                <span className="rounded-full border border-accent-500/30 bg-accent-500/10 px-2 py-0.5 text-[11px] font-medium text-accent-300">
                                                    Auto-prune oldest
                                                </span>
                                            )}
                                        </div>

                                        <p className="truncate font-mono text-xs text-zinc-500">{feed.url}</p>

                                        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-zinc-400">
                                            <span className="inline-flex items-center gap-1">
                                                <Folder className="h-3.5 w-3.5 text-accent-400" />
                                                {feed.target_dir ? `Your Files / ${feed.target_dir}` : 'Your Files'}
                                            </span>
                                            <span>{feed.items_matched} queued</span>
                                            <span>
                                                {feed.last_checked_at
                                                    ? `Checked ${new Date(feed.last_checked_at).toLocaleString()}`
                                                    : 'Not checked yet'}
                                            </span>
                                        </div>

                                        {(feed.include_keywords || feed.exclude_keywords) && (
                                            <div className="flex flex-wrap items-center gap-2 pt-1 text-[11px]">
                                                {feed.include_keywords && (
                                                    <span className="rounded-md border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 text-emerald-300">
                                                        Include: {feed.include_keywords}
                                                    </span>
                                                )}
                                                {feed.exclude_keywords && (
                                                    <span className="rounded-md border border-red-500/20 bg-red-500/10 px-2 py-0.5 text-red-300">
                                                        Exclude: {feed.exclude_keywords}
                                                    </span>
                                                )}
                                            </div>
                                        )}
                                    </div>

                                    <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                                        <Button
                                            type="button"
                                            variant="secondary"
                                            size="sm"
                                            disabled={checkingId !== null}
                                            onClick={() => handleCheck(feed)}
                                        >
                                            <RefreshCw
                                                className={`h-3.5 w-3.5 ${checkingId === feed.id ? 'animate-spin' : ''}`}
                                            />
                                            {checkingId === feed.id ? 'Checking...' : 'Check now'}
                                        </Button>
                                        <Button
                                            type="button"
                                            variant="ghost"
                                            size="sm"
                                            title={feed.paused ? 'Resume feed' : 'Pause feed'}
                                            onClick={() => handleToggle(feed)}
                                        >
                                            {feed.paused ? (
                                                <Play className="h-3.5 w-3.5 text-emerald-400" />
                                            ) : (
                                                <Pause className="h-3.5 w-3.5 text-zinc-400" />
                                            )}
                                        </Button>
                                        <Link
                                            href={`/rss/${feed.id}/edit`}
                                            className="inline-flex items-center justify-center rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition"
                                            title="Edit feed"
                                        >
                                            <Pencil className="h-3.5 w-3.5" />
                                        </Link>
                                        <Button
                                            type="button"
                                            variant="ghost"
                                            size="sm"
                                            title="Delete feed"
                                            onClick={() => handleDelete(feed)}
                                        >
                                            <Trash2 className="h-3.5 w-3.5 text-zinc-400 hover:text-red-400" />
                                        </Button>
                                    </div>
                                </div>

                                {feed.last_error && (
                                    <div className="mt-3 flex items-start gap-2 rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-200">
                                        <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-red-400 mt-0.5" />
                                        <span>{feed.last_error}</span>
                                    </div>
                                )}
                            </Card>
                        ))}
                    </div>
                )}
            </div>
        </AppLayout>
    );
}
