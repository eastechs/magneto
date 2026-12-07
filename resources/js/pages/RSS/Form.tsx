import { Head, Link, useForm, usePage } from '@inertiajs/react';
import { ArrowLeft, Check, ChevronDown, Folder, Video } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { Button, FieldError, TextInput } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import type { RSSFeed, SharedProps } from '../../types/magneto';

type Props = {
    feed: RSSFeed | null;
};

export default function Form({ feed }: Props) {
    const page = usePage<SharedProps>();
    const vaultFolders = page.props.vaultFolders ?? [''];
    const autoExtractDefault = page.props.autoExtractDefault ?? true;

    const [showFolderPicker, setShowFolderPicker] = useState(false);
    const [customFolderMode, setCustomFolderMode] = useState(false);

    const form = useForm({
        name: feed?.name ?? '',
        url: feed?.url ?? '',
        target_dir: feed?.target_dir ?? '',
        only_new: feed?.only_new ?? false,
        prune_oldest_on_low_space: feed?.prune_oldest_on_low_space ?? false,
        include_keywords: feed?.include_keywords ?? '',
        exclude_keywords: feed?.exclude_keywords ?? '',
        auto_extract: feed?.auto_extract ?? autoExtractDefault,
        delete_archive_after_extract: feed?.delete_archive_after_extract ?? false,
        use_ytdlp: feed?.use_ytdlp ?? false,
        media_format: feed?.media_format ?? 'best',
    });

    const isEditing = feed !== null;

    function handleSubmit(e: FormEvent) {
        e.preventDefault();
        if (isEditing) {
            form.put(`/rss/${feed.id}`);
        } else {
            form.post('/rss');
        }
    }

    return (
        <AppLayout activeNav="rss">
            <Head title={`${isEditing ? 'Edit' : 'Add'} RSS Feed · Magneto`} />

            <div className="max-w-3xl space-y-6">
                <div className="border-b border-accent-400/60 pb-4">
                    <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">
                        {isEditing ? 'Edit RSS feed' : 'Add RSS feed'}
                    </h1>
                    <Link
                        href="/rss"
                        className="mt-1.5 inline-flex items-center gap-1.5 text-xs text-zinc-400 hover:text-zinc-200 transition"
                    >
                        <ArrowLeft className="h-3.5 w-3.5" />
                        RSS
                    </Link>
                </div>

                <form onSubmit={handleSubmit} className="space-y-6">
                    <div>
                        <label htmlFor="rss-name" className="block text-sm font-medium text-zinc-200 mb-2">
                            Display name
                        </label>
                        <TextInput
                            id="rss-name"
                            type="text"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            placeholder="e.g. Linux ISOs or Favorite YouTube Channel"
                            autoFocus
                            required
                        />
                        <FieldError message={form.errors.name} />
                    </div>

                    <div>
                        <label htmlFor="rss-url" className="block text-sm font-medium text-zinc-200">
                            URL of the RSS feed
                        </label>
                        <p className="mt-0.5 mb-2 text-xs text-zinc-500">
                            You can give us an RSS or Atom feed containing torrents, magnets, files, or video channels.
                        </p>
                        <textarea
                            id="rss-url"
                            rows={4}
                            value={form.data.url}
                            onChange={(e) => form.setData('url', e.target.value)}
                            placeholder="https://example.com/rss.xml"
                            required
                            className="w-full rounded-lg border border-zinc-800 bg-zinc-950/80 p-3.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-accent-400/70 focus:outline-none focus:ring-2 focus:ring-accent-400/20"
                        />
                        <FieldError message={form.errors.url} />
                    </div>

                    <div className="space-y-2">
                        <div className="flex items-center justify-between">
                            <div>
                                <div className="text-sm font-medium text-zinc-200">Download folder</div>
                                <p className="mt-0.5 text-xs text-zinc-500">
                                    Downloads for this feed will be placed into this folder.
                                </p>
                            </div>
                            <button
                                type="button"
                                onClick={() => setCustomFolderMode((prev) => !prev)}
                                className="text-xs text-accent-300/90 hover:text-accent-200 cursor-pointer"
                            >
                                {customFolderMode ? 'Pick existing folder' : 'Type new path'}
                            </button>
                        </div>

                        {customFolderMode ? (
                            <TextInput
                                type="text"
                                value={form.data.target_dir}
                                onChange={(e) => form.setData('target_dir', e.target.value)}
                                placeholder="e.g. RSS/Podcasts (leave blank for Your Files root)"
                            />
                        ) : (
                            <div className="relative">
                                <button
                                    type="button"
                                    onClick={() => setShowFolderPicker((prev) => !prev)}
                                    className="flex w-full items-center justify-between rounded-lg border border-zinc-800 bg-zinc-950/80 px-3.5 py-2.5 text-sm text-zinc-100 hover:border-zinc-700 transition cursor-pointer"
                                >
                                    <span className="inline-flex items-center gap-2 truncate">
                                        <Folder className="h-4 w-4 text-accent-400 shrink-0" />
                                        <span className="truncate">
                                            {form.data.target_dir
                                                ? `Your Files / ${form.data.target_dir}`
                                                : 'Your Files'}
                                        </span>
                                    </span>
                                    <ChevronDown className="h-4 w-4 text-zinc-500 shrink-0" />
                                </button>

                                {showFolderPicker && (
                                    <div className="absolute z-20 mt-1 max-h-52 w-full overflow-y-auto rounded-lg border border-zinc-800 bg-zinc-950 py-1 shadow-xl">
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

                    <div className="space-y-3">
                        <label className="flex items-start gap-2.5 text-sm text-zinc-200 select-none cursor-pointer">
                            <input
                                type="checkbox"
                                checked={form.data.only_new}
                                onChange={(e) => form.setData('only_new', e.target.checked)}
                                className="mt-0.5 h-4 w-4 rounded accent-accent-400"
                            />
                            <span>Don&apos;t process the current feed, only transfer new items.</span>
                        </label>

                        <label className="flex items-start gap-2.5 text-sm text-zinc-200 select-none cursor-pointer">
                            <input
                                type="checkbox"
                                checked={form.data.prune_oldest_on_low_space}
                                onChange={(e) => form.setData('prune_oldest_on_low_space', e.target.checked)}
                                className="mt-0.5 h-4 w-4 rounded accent-accent-400"
                            />
                            <span>
                                If I run out of space, make room by deleting the oldest files in the download folder{' '}
                                <strong className="text-accent-300">PERMANENTLY</strong>. BEWARE! This is powerful.
                            </span>
                        </label>
                    </div>

                    <div>
                        <label htmlFor="include-keywords" className="block text-sm font-medium text-zinc-200">
                            Download items with titles that contain these words
                        </label>
                        <p className="mt-0.5 mb-2 text-xs text-zinc-500">
                            Case insensitive. Separate with commas (,) Examples: 720p,jazz,mp3 Use ampersand (&amp;) for
                            AND operator. Example: foobar&amp;720p
                        </p>
                        <TextInput
                            id="include-keywords"
                            type="text"
                            value={form.data.include_keywords}
                            onChange={(e) => form.setData('include_keywords', e.target.value)}
                            placeholder="Optional — leave blank to match all items"
                        />
                    </div>

                    <div>
                        <label htmlFor="exclude-keywords" className="block text-sm font-medium text-zinc-200">
                            Never transfer items with titles that contain these words
                        </label>
                        <p className="mt-0.5 mb-2 text-xs text-zinc-500">
                            Case insensitive. Separate with commas (,) Examples: 720p,jazz,mp3 Use ampersand (&amp;) for
                            AND operator. Example: foobar&amp;720p
                        </p>
                        <TextInput
                            id="exclude-keywords"
                            type="text"
                            value={form.data.exclude_keywords}
                            onChange={(e) => form.setData('exclude_keywords', e.target.value)}
                            placeholder="Optional — e.g. cam,sample,trailer"
                        />
                    </div>

                    <div className="rounded-xl border border-zinc-800/80 bg-zinc-900/50 p-4 space-y-3">
                        <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                            Extraction &amp; yt-dlp Options
                        </div>
                        <label className="flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
                            <input
                                type="checkbox"
                                checked={form.data.auto_extract}
                                onChange={(e) => form.setData('auto_extract', e.target.checked)}
                                className="h-4 w-4 rounded accent-accent-400"
                            />
                            <span>Auto-extract downloaded archives</span>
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
                        <label className="flex items-center gap-2.5 text-xs text-zinc-300 select-none cursor-pointer">
                            <input
                                type="checkbox"
                                checked={form.data.use_ytdlp}
                                onChange={(e) => form.setData('use_ytdlp', e.target.checked)}
                                className="h-4 w-4 rounded accent-accent-400"
                            />
                            <span className="inline-flex items-center gap-1.5">
                                <Video className="h-3.5 w-3.5 text-rose-400" />
                                Force yt-dlp for items in this feed (YouTube/Vimeo/etc. are auto-detected automatically)
                            </span>
                        </label>

                        <div className="flex flex-wrap items-center gap-2 pt-1">
                            <span className="text-xs text-zinc-400">yt-dlp format:</span>
                            {[
                                { value: 'best', label: 'Best MP4' },
                                { value: '1080p', label: '1080p' },
                                { value: '720p', label: '720p' },
                                { value: 'audio', label: 'Audio (MP3)' },
                            ].map((opt) => (
                                <Button
                                    key={opt.value}
                                    type="button"
                                    size="sm"
                                    variant={form.data.media_format === opt.value ? 'primary' : 'secondary'}
                                    onClick={() => form.setData('media_format', opt.value)}
                                >
                                    {opt.label}
                                </Button>
                            ))}
                        </div>
                    </div>

                    <div className="flex items-center gap-3 pt-2">
                        <Button
                            type="submit"
                            variant="primary"
                            disabled={form.processing}
                            className="uppercase tracking-wide text-xs font-semibold px-5 py-2.5"
                        >
                            {form.processing
                                ? isEditing
                                    ? 'Saving...'
                                    : 'Adding...'
                                : isEditing
                                  ? 'Save RSS Feed'
                                  : 'Add RSS Feed'}
                        </Button>
                        <Link href="/rss" className="text-xs text-zinc-400 hover:text-zinc-200 transition">
                            Cancel
                        </Link>
                    </div>
                </form>
            </div>
        </AppLayout>
    );
}
