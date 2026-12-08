const REPO = 'eastechs/magneto';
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

async function hydrateLatestRelease() {
    try {
        const res = await fetch(API_URL, { headers: { Accept: 'application/vnd.github+json' } });
        if (!res.ok) return;
        const release = await res.json();
        const tag = release.tag_name || 'v0.1.0';
        const badgeEl = document.getElementById('release-tag-badge');
        if (badgeEl) {
            badgeEl.textContent = `${tag} · Open Source (MIT)`;
        }
    } catch {
        // Keep static fallback tag when offline or rate-limited
    }
}

document.addEventListener('DOMContentLoaded', () => {
    const detectedOs = detectPlatform();
    setupTabGroup('desktop', detectedOs);
    setupTabGroup('deploy', 'vps');
    setupCopyButtons();
    void hydrateLatestRelease();
});
