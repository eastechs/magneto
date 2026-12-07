import { Form, Head, router, usePage } from '@inertiajs/react';
import {
    Bookmark,
    Check,
    Copy,
    KeyRound,
    Lock,
    Palette,
    Server,
    Shield,
    Trash2,
    User as UserIcon,
    Video,
} from 'lucide-react';
import { useState } from 'react';
import { Button, Card, FieldError, TextInput } from '../../components/ui';
import AppLayout from '../../layouts/AppLayout';
import { ACCENT_THEMES, type AccentTheme, type SharedProps, applyAccentTheme } from '../../types/magneto';

type ServerSettings = {
    storagePath: string;
    scannerEngine: string;
    torrentPort: number;
    allowSeeding: boolean;
    downloadLimitKbps: number;
    minFreeMb: number;
    autoExtractDefault: boolean;
    ytdlpAvailable: boolean;
    ytdlpVersion: string;
    ytdlpBinary: string;
};

type Props = {
    appUrl: string;
    server: ServerSettings;
};

export default function Index({ appUrl, server }: Props) {
    const page = usePage<SharedProps>();
    const user = page.props.auth?.user;
    const rawNewToken = page.flash?.newApiToken;
    const newApiToken = typeof rawNewToken === 'string' ? rawNewToken : null;

    const [copiedToken, setCopiedToken] = useState(false);
    const [copiedCurl, setCopiedCurl] = useState(false);
    const [mcpConnected, setMcpConnected] = useState(false);
    const [savingTheme, setSavingTheme] = useState<AccentTheme | null>(null);
    const activeTheme: AccentTheme = user?.theme ?? 'orange';
    const desktop = typeof window !== 'undefined' ? window.magnetoDesktop : undefined;

    async function connectDesktopMcp(token: string) {
        if (!desktop?.setApiToken) {
            return;
        }
        const res = await desktop.setApiToken(token);
        if (res.ok) {
            setMcpConnected(true);
        }
    }

    function selectTheme(theme: AccentTheme) {
        if (theme === activeTheme || savingTheme !== null) {
            return;
        }
        setSavingTheme(theme);
        applyAccentTheme(theme);
        router.put(
            '/settings/theme',
            { theme },
            {
                preserveScroll: true,
                onFinish: () => setSavingTheme(null),
            },
        );
    }

    const tokenForSnippet = newApiToken || '<YOUR_API_TOKEN>';
    const bookmarkletCode = `javascript:(function(){var u=prompt('Magnet link or URL to send to Magneto:',window.location.href);if(!u)return;window.open('${appUrl}/transfers?magnet='+encodeURIComponent(u),'_blank');})();`;
    const curlSnippet = `curl -X POST ${appUrl}/api/transfers \\\n  -H "Authorization: Bearer ${tokenForSnippet}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"source":"magnet:?xt=urn:btih:...","auto_extract":true}'`;

    async function copyText(text: string, which: 'token' | 'curl') {
        await navigator.clipboard.writeText(text);
        if (which === 'token') {
            setCopiedToken(true);
            setTimeout(() => setCopiedToken(false), 2000);
        } else {
            setCopiedCurl(true);
            setTimeout(() => setCopiedCurl(false), 2000);
        }
    }

    return (
        <AppLayout activeNav="settings">
            <Head title="Settings · Magneto" />

            <div className="space-y-6 max-w-3xl">
                <div className="border-b border-zinc-800/80 pb-4">
                    <h1 className="text-2xl font-semibold tracking-tight text-zinc-50">Settings</h1>
                    <p className="mt-1 text-sm text-zinc-400">
                        Manage appearance, account, password, API access, bookmarklet, and server engine config.
                    </p>
                </div>

                {/* Appearance */}
                <Card className="p-5 space-y-4">
                    <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
                            <Palette className="h-4 w-4 text-accent-400" />
                            Appearance
                        </div>
                        <span className="text-xs text-zinc-500">Tailwind accent palette</span>
                    </div>
                    <div className="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
                        {ACCENT_THEMES.map((theme) => {
                            const isSelected = activeTheme === theme.id;
                            return (
                                <button
                                    key={theme.id}
                                    type="button"
                                    disabled={savingTheme !== null}
                                    onClick={() => selectTheme(theme.id)}
                                    className={`flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left text-xs font-medium transition cursor-pointer ${
                                        isSelected
                                            ? 'border-accent-400/60 bg-accent-400/10 text-zinc-50 ring-1 ring-accent-400/30'
                                            : 'border-zinc-800 bg-zinc-950/60 text-zinc-300 hover:border-zinc-700 hover:bg-zinc-900'
                                    }`}
                                >
                                    <span className="inline-flex items-center gap-2 min-w-0">
                                        <span
                                            className="h-3.5 w-3.5 rounded-full shrink-0 ring-2 ring-zinc-950"
                                            style={{ backgroundColor: theme.swatch }}
                                        />
                                        <span className="truncate">{theme.label}</span>
                                    </span>
                                    {isSelected && <Check className="h-3.5 w-3.5 text-accent-300 shrink-0" />}
                                </button>
                            );
                        })}
                    </div>
                </Card>

                {/* Profile */}
                <Card className="p-5 space-y-4">
                    <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
                        <UserIcon className="h-4 w-4 text-accent-400" />
                        Profile
                    </div>
                    <Form action="/settings/profile" method="put" className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <div className="grid sm:grid-cols-2 gap-4">
                                    <div>
                                        <label
                                            htmlFor="name"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Name
                                        </label>
                                        <TextInput
                                            id="name"
                                            type="text"
                                            name="name"
                                            defaultValue={user?.name ?? ''}
                                            required
                                        />
                                        <FieldError message={errors.name} />
                                    </div>
                                    <div>
                                        <label
                                            htmlFor="email"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Email
                                        </label>
                                        <TextInput
                                            id="email"
                                            type="email"
                                            name="email"
                                            defaultValue={user?.email ?? ''}
                                            required
                                        />
                                        <FieldError message={errors.email} />
                                    </div>
                                </div>
                                <div className="flex justify-end">
                                    <Button type="submit" variant="primary" size="sm" disabled={processing}>
                                        {processing ? 'Saving...' : 'Save profile'}
                                    </Button>
                                </div>
                            </>
                        )}
                    </Form>
                </Card>

                {/* Password & Sessions */}
                <Card className="p-5 space-y-4">
                    <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
                        <Lock className="h-4 w-4 text-accent-400" />
                        Password &amp; Sessions
                    </div>
                    <Form action="/settings/password" method="put" resetOnSuccess className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <div>
                                    <label
                                        htmlFor="current_password"
                                        className="block text-xs font-medium text-zinc-300 mb-1.5"
                                    >
                                        Current password
                                    </label>
                                    <TextInput
                                        id="current_password"
                                        type="password"
                                        name="current_password"
                                        autoComplete="current-password"
                                        required
                                    />
                                    <FieldError message={errors.current_password} />
                                </div>
                                <div className="grid sm:grid-cols-2 gap-4">
                                    <div>
                                        <label
                                            htmlFor="password"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            New password
                                        </label>
                                        <TextInput
                                            id="password"
                                            type="password"
                                            name="password"
                                            autoComplete="new-password"
                                            required
                                        />
                                        <FieldError message={errors.password} />
                                    </div>
                                    <div>
                                        <label
                                            htmlFor="password_confirmation"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Confirm new password
                                        </label>
                                        <TextInput
                                            id="password_confirmation"
                                            type="password"
                                            name="password_confirmation"
                                            autoComplete="new-password"
                                            required
                                        />
                                        <FieldError message={errors.password_confirmation} />
                                    </div>
                                </div>
                                <div className="flex items-center justify-between gap-2">
                                    <p className="text-xs text-zinc-500">
                                        Changing your password automatically signs out all other devices.
                                    </p>
                                    <Button type="submit" variant="primary" size="sm" disabled={processing}>
                                        {processing ? 'Updating...' : 'Update password'}
                                    </Button>
                                </div>
                            </>
                        )}
                    </Form>
                </Card>

                {/* API Token & Bookmarklet */}
                <Card className="p-5 space-y-4">
                    <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
                            <KeyRound className="h-4 w-4 text-accent-400" />
                            API Token &amp; Quick Capture
                        </div>
                        <div className="flex items-center gap-2">
                            {user?.api_token_prefix && (
                                <Button
                                    type="button"
                                    variant="danger"
                                    size="sm"
                                    onClick={() => router.delete('/settings/api-token', { preserveScroll: true })}
                                >
                                    <Trash2 className="h-3.5 w-3.5" />
                                    Revoke
                                </Button>
                            )}
                            <Button
                                type="button"
                                variant="secondary"
                                size="sm"
                                onClick={() => router.post('/settings/api-token', {}, { preserveScroll: true })}
                            >
                                {user?.api_token_prefix ? 'Regenerate token' : 'Generate API token'}
                            </Button>
                        </div>
                    </div>

                    {newApiToken ? (
                        <div className="rounded-xl border border-accent-400/30 bg-accent-400/10 p-3.5 space-y-2">
                            <p className="text-xs font-medium text-accent-200">
                                Copy your new token now — it won&apos;t be displayed again:
                            </p>
                            <div className="flex items-center gap-2">
                                <code className="flex-1 rounded-lg bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 break-all">
                                    {newApiToken}
                                </code>
                                <Button
                                    type="button"
                                    variant="primary"
                                    size="sm"
                                    onClick={() => copyText(newApiToken, 'token')}
                                >
                                    {copiedToken ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                                    {copiedToken ? 'Copied' : 'Copy'}
                                </Button>
                                {desktop?.setApiToken && (
                                    <Button
                                        type="button"
                                        variant="secondary"
                                        size="sm"
                                        onClick={() => void connectDesktopMcp(newApiToken)}
                                    >
                                        {mcpConnected ? (
                                            <>
                                                <Check className="h-3.5 w-3.5 text-emerald-400" />
                                                MCP Enabled
                                            </>
                                        ) : (
                                            'Use for Desktop MCP'
                                        )}
                                    </Button>
                                )}
                            </div>
                        </div>
                    ) : user?.api_token_prefix ? (
                        <p className="text-xs text-zinc-400">
                            Active token:{' '}
                            <code className="font-mono text-zinc-200">{user.api_token_prefix}••••••••</code>
                        </p>
                    ) : (
                        <p className="text-xs text-zinc-400">
                            Generate a personal bearer token to queue transfers from Raycast, Apple Shortcuts, or{' '}
                            <code className="font-mono text-zinc-300">curl</code>.
                        </p>
                    )}

                    <div className="space-y-2 pt-2 border-t border-zinc-800/70">
                        <div className="flex items-center justify-between text-xs text-zinc-400">
                            <span className="font-medium text-zinc-300">CLI / Shortcuts example</span>
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => copyText(curlSnippet, 'curl')}
                            >
                                {copiedCurl ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                                {copiedCurl ? 'Copied' : 'Copy'}
                            </Button>
                        </div>
                        <pre className="overflow-x-auto rounded-lg border border-zinc-800 bg-zinc-950 p-3 font-mono text-[11px] text-zinc-300">
                            {curlSnippet}
                        </pre>
                    </div>

                    {desktop?.openMcpSettings && (
                        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-2 border-t border-zinc-800/70">
                            <div className="text-xs text-zinc-400">
                                <strong className="text-zinc-200">AI Agents (MCP Server):</strong> Let coding agents
                                manage downloads, vault files, and RSS feeds directly through Magneto Desktop.
                            </div>
                            <Button
                                type="button"
                                variant="secondary"
                                size="sm"
                                className="shrink-0"
                                onClick={() => desktop.openMcpSettings?.()}
                            >
                                Configure MCP…
                            </Button>
                        </div>
                    )}

                    <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-2 border-t border-zinc-800/70">
                        <div className="text-xs text-zinc-400">
                            <strong className="text-zinc-200">Browser bookmarklet:</strong> Drag this button to your
                            bookmarks bar to send any link to Magneto in one click.
                        </div>
                        <a
                            href={bookmarkletCode}
                            onClick={(e) => e.preventDefault()}
                            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-accent-400/40 bg-accent-400/15 px-3 py-1.5 text-xs font-semibold text-accent-300 hover:bg-accent-400/25"
                        >
                            <Bookmark className="h-3.5 w-3.5" />
                            Send to Magneto
                        </a>
                    </div>
                </Card>

                {/* Server & Engine Status */}
                <Card className="p-5 space-y-4">
                    <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
                        <Server className="h-4 w-4 text-accent-400" />
                        Server &amp; Engine Configuration
                    </div>
                    <dl className="grid sm:grid-cols-2 gap-3 text-xs">
                        <SettingRow label="Vault storage path" value={server.storagePath} mono />
                        <SettingRow
                            label="Threat scanner"
                            value={server.scannerEngine}
                            icon={<Shield className="h-3.5 w-3.5 text-accent-400" />}
                        />
                        <SettingRow label="BitTorrent listen port" value={String(server.torrentPort)} mono />
                        <SettingRow
                            label="Seeding policy"
                            value={server.allowSeeding ? 'Enabled' : 'Disabled (stop on complete)'}
                        />
                        <SettingRow
                            label="Download speed limit"
                            value={server.downloadLimitKbps > 0 ? `${server.downloadLimitKbps} KB/s` : 'Unlimited'}
                        />
                        <SettingRow
                            label="Min free disk guardrail"
                            value={server.minFreeMb > 0 ? `${server.minFreeMb} MB` : 'Disabled'}
                        />
                        <SettingRow
                            label="yt-dlp media engine"
                            value={
                                server.ytdlpAvailable
                                    ? `Available${server.ytdlpVersion ? ` · v${server.ytdlpVersion}` : ''}`
                                    : `Not found (${server.ytdlpBinary || 'yt-dlp'})`
                            }
                            icon={
                                <Video
                                    className={`h-3.5 w-3.5 ${server.ytdlpAvailable ? 'text-emerald-400' : 'text-zinc-500'}`}
                                />
                            }
                        />
                    </dl>
                    <p className="text-[11px] text-zinc-500">
                        Configure these via <code className="font-mono text-zinc-400">MAGNETO_*</code> variables in{' '}
                        <code className="font-mono text-zinc-400">.env</code> and restart Magneto.
                    </p>
                </Card>
            </div>
        </AppLayout>
    );
}

function SettingRow({
    label,
    value,
    mono,
    icon,
}: {
    label: string;
    value: string;
    mono?: boolean;
    icon?: React.ReactNode;
}) {
    return (
        <div className="rounded-lg border border-zinc-800/80 bg-zinc-950/60 p-3">
            <dt className="text-[11px] text-zinc-500">{label}</dt>
            <dd
                className={`mt-1 flex items-center gap-1.5 text-zinc-200 truncate ${mono ? 'font-mono text-[11px]' : 'font-medium'}`}
            >
                {icon}
                <span className="truncate" title={value}>
                    {value}
                </span>
            </dd>
        </div>
    );
}
