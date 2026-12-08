const REPO = 'eastechs/magneto';
const RELEASES_URL = `https://github.com/${REPO}/releases/latest`;
const API_URL = `https://api.github.com/repos/${REPO}/releases/latest`;

function detectPlatform() {
    const ua = navigator.userAgent.toLowerCase();
    const platform = (navigator.userAgentData?.platform || navigator.platform || '').toLowerCase();
    if (platform.includes('mac') || ua.includes('mac os')) return 'macos';
    if (platform.includes('win') || ua.includes('windows')) return 'windows';
    if (platform.includes('linux') || ua.includes('linux')) return 'linux';
    return 'macos';
}

function setupTabGroup(groupName, defaultTab) {
    const buttons = Array.from(document.querySelectorAll(`[data-tab-group="${groupName}"]`));
    const panels = Array.from(document.querySelectorAll(`[data-panel-group="${groupName}"]`));
    if (buttons.length === 0) return () => {};

    function activate(target) {
        for (const btn of buttons) {
            const active = btn.dataset.tab === target;
            btn.setAttribute('aria-selected', active ? 'true' : 'false');
            btn.tabIndex = active ? 0 : -1;
            btn.classList.toggle('bg-zinc-800', active);
            btn.classList.toggle('text-orange-300', active);
            btn.classList.toggle('font-semibold', active);
            btn.classList.toggle('text-zinc-400', !active);
        }
        for (const panel of panels) {
            panel.hidden = panel.dataset.panel !== target;
        }
    }

    for (const btn of buttons) {
        btn.addEventListener('click', () => activate(btn.dataset.tab));
        btn.addEventListener('keydown', (e) => {
            const idx = buttons.indexOf(btn);
            if (e.key === 'ArrowRight') {
                e.preventDefault();
                const next = buttons[(idx + 1) % buttons.length];
                activate(next.dataset.tab);
                next.focus();
            } else if (e.key === 'ArrowLeft') {
                e.preventDefault();
                const prev = buttons[(idx - 1 + buttons.length) % buttons.length];
                activate(prev.dataset.tab);
                prev.focus();
            }
        });
    }

    activate(defaultTab || buttons[0].dataset.tab);
    return activate;
}

function setupCopyButtons() {
    const buttons = document.querySelectorAll('[data-copy-target]');
    for (const btn of buttons) {
        btn.addEventListener('click', async () => {
            const targetId = btn.dataset.copyTarget;
            const el = targetId ? document.getElementById(targetId) : null;
            if (!el) return;
            const text = el.textContent?.trim() || '';
            try {
                await navigator.clipboard.writeText(text);
                const original = btn.textContent;
                btn.textContent = 'Copied';
                btn.classList.add('text-emerald-300', 'border-emerald-500/40');
                window.setTimeout(() => {
                    btn.textContent = original;
                    btn.classList.remove('text-emerald-300', 'border-emerald-500/40');
                }, 1800);
            } catch {
                // Clipboard unavailable in insecure contexts
            }
        });
    }
}

function findAsset(assets, matcher) {
    return assets.find((a) => matcher(String(a.name || '').toLowerCase())) || null;
}

function formatSizeMB(bytes) {
    if (!Number.isFinite(bytes) || bytes <= 0) return '';
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

async function hydrateLatestRelease(detectedOs) {
    const heroBtn = document.getElementById('hero-download-btn');
    const heroLabel = document.getElementById('hero-download-label');
    const osNames = { macos: 'macOS', windows: 'Windows', linux: 'Linux' };
    if (heroLabel && osNames[detectedOs]) {
        heroLabel.textContent = `Download for ${osNames[detectedOs]}`;
    }

    try {
        const res = await fetch(API_URL, { headers: { Accept: 'application/vnd.github+json' } });
        if (!res.ok) return;
        const release = await res.json();
        const tag = release.tag_name || 'v0.1.0';
        const assets = Array.isArray(release.assets) ? release.assets : [];

        const badgeEl = document.getElementById('release-tag-badge');
        if (badgeEl) {
            badgeEl.textContent = `${tag} · Open Source (MIT)`;
        }

        const assetMap = {
            'mac-arm64': findAsset(assets, (n) => n.endsWith('.dmg') && n.includes('arm64')),
            'mac-x64': findAsset(assets, (n) => n.endsWith('.dmg') && !n.includes('arm64')),
            'win-setup': findAsset(
                assets,
                (n) => n.endsWith('.exe') && (n.includes('setup') || !n.includes('portable')),
            ),
            'win-portable': findAsset(assets, (n) => n.endsWith('.exe') && n.includes('portable')),
            'linux-appimage-x64': findAsset(assets, (n) => n.endsWith('.appimage') && !n.includes('arm64')),
            'linux-appimage-arm64': findAsset(assets, (n) => n.endsWith('.appimage') && n.includes('arm64')),
            'linux-deb-amd64': findAsset(
                assets,
                (n) => n.endsWith('.deb') && (n.includes('amd64') || n.includes('x64')),
            ),
            'linux-deb-arm64': findAsset(assets, (n) => n.endsWith('.deb') && n.includes('arm64')),
            'server-amd64': findAsset(assets, (n) => n.includes('server') && n.includes('amd64')),
            'server-arm64': findAsset(assets, (n) => n.includes('server') && n.includes('arm64')),
        };

        for (const [key, asset] of Object.entries(assetMap)) {
            const link = document.querySelector(`[data-release-asset="${key}"]`);
            if (!link) continue;
            if (asset?.browser_download_url) {
                link.href = asset.browser_download_url;
                const meta = link.querySelector('[data-asset-meta]');
                if (meta) {
                    const size = formatSizeMB(asset.size);
                    meta.textContent = size ? `${tag} · ${size}` : tag;
                }
            } else {
                link.href = release.html_url || RELEASES_URL;
            }
        }

        if (heroBtn) {
            const preferred =
                detectedOs === 'macos'
                    ? assetMap['mac-arm64'] || assetMap['mac-x64']
                    : detectedOs === 'windows'
                      ? assetMap['win-setup'] || assetMap['win-portable']
                      : assetMap['linux-appimage-x64'] || assetMap['linux-deb-amd64'];
            heroBtn.href = preferred?.browser_download_url || release.html_url || RELEASES_URL;
        }
    } catch {
        // Keep static releases/latest fallback links when offline or rate-limited
    }
}

document.addEventListener('DOMContentLoaded', () => {
    const detectedOs = detectPlatform();
    setupTabGroup('downloads', detectedOs);
    setupTabGroup('deploy', 'vps');
    setupCopyButtons();
    void hydrateLatestRelease(detectedOs);
});
