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
        const tag = release.tag_name || 'v0.2.0';
        const badgeEl = document.getElementById('release-tag-badge');
        if (badgeEl) {
            badgeEl.textContent = `${tag} · Open Source (MIT)`;
        }
    } catch {
        // Keep static fallback tag when offline or rate-limited
    }
}

function setupCarousels() {
    const carousels = document.querySelectorAll('[data-carousel]');
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
    const supportsSiblingCount =
        typeof CSS !== 'undefined' && typeof CSS.supports === 'function' && CSS.supports('order: sibling-count()');
    const supportsScrollEnd = 'onscrollend' in window;

    for (const root of carousels) {
        const track = root.querySelector('[data-carousel-track]');
        const markersNav = root.querySelector('[data-carousel-markers]');
        const statusEl = root.querySelector('[data-carousel-status]');
        const captionEl = root.querySelector('[data-carousel-caption]');
        const prevBtn = root.querySelector('[data-direction="previous"]');
        const nextBtn = root.querySelector('[data-direction="next"]');
        if (!track) continue;

        const slides = Array.from(track.children);
        if (slides.length === 0) continue;

        const looping = slides.length >= 3;
        if (looping && !supportsSiblingCount) {
            track.style.setProperty('--children-count', String(slides.length));
        }

        const markers = [];
        if (markersNav) {
            markersNav.innerHTML = '';
            slides.forEach((slide, idx) => {
                const btn = document.createElement('button');
                btn.type = 'button';
                btn.dataset.slideIndex = String(idx);
                btn.setAttribute('aria-label', slide.dataset.markerName || `Go to slide ${idx + 1}`);
                btn.className =
                    'inline-flex min-h-8 items-center gap-1.5 rounded-full border px-3 py-1 text-xs transition cursor-pointer touch-manipulation focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-orange-400';

                const dot = document.createElement('span');
                dot.setAttribute('aria-hidden', 'true');
                dot.className = 'h-1.5 w-1.5 rounded-full transition';

                const text = document.createElement('span');
                text.textContent = slide.dataset.markerLabel || String(idx + 1);

                btn.append(dot, text);
                markersNav.appendChild(btn);
                markers.push({ btn, dot });
            });
        }

        let activeIndex = 0;
        let lastSettledIndex = 0;
        let pendingTarget = null;
        let requestedFromScrollLeft = null;
        let inDomOrderTrip = false;
        let queuedStep = null;
        let scrollRaf = 0;
        let settleTimer = 0;
        let unlockFrames = 0;

        function getVisualSlides() {
            return slides
                .map((el, domIndex) => ({ el, domIndex, left: el.offsetLeft }))
                .sort((a, b) => a.left - b.left);
        }

        function slideDeltaFromCenter(slideEl) {
            const trackRect = track.getBoundingClientRect();
            const slideRect = slideEl.getBoundingClientRect();
            const trackCenter = trackRect.left + trackRect.width / 2;
            const slideCenter = slideRect.left + slideRect.width / 2;
            return slideCenter - trackCenter;
        }

        function nearestDomIndex() {
            let bestIndex = 0;
            let bestDist = Number.POSITIVE_INFINITY;
            for (let i = 0; i < slides.length; i++) {
                const dist = Math.abs(slideDeltaFromCenter(slides[i]));
                if (dist < bestDist) {
                    bestDist = dist;
                    bestIndex = i;
                }
            }
            return bestIndex;
        }

        function renderActiveUI(index) {
            activeIndex = index;
            markers.forEach(({ btn, dot }, idx) => {
                const active = idx === index;
                if (active) {
                    btn.setAttribute('aria-current', 'true');
                } else {
                    btn.removeAttribute('aria-current');
                }
                btn.classList.toggle('border-orange-400/50', active);
                btn.classList.toggle('bg-orange-400/15', active);
                btn.classList.toggle('text-orange-200', active);
                btn.classList.toggle('font-semibold', active);
                btn.classList.toggle('ring-1', active);
                btn.classList.toggle('ring-orange-400/30', active);

                btn.classList.toggle('border-zinc-800', !active);
                btn.classList.toggle('bg-zinc-900/60', !active);
                btn.classList.toggle('text-zinc-400', !active);
                btn.classList.toggle('hover:border-zinc-700', !active);
                btn.classList.toggle('hover:text-zinc-200', !active);

                dot.classList.toggle('bg-orange-400', active);
                dot.classList.toggle('bg-zinc-600', !active);
            });

            if (captionEl) {
                const slide = slides[index];
                const title = slide.dataset.slideTitle || '';
                const caption = slide.dataset.slideCaption || '';
                captionEl.textContent = '';

                if (title) {
                    const strong = document.createElement('strong');
                    strong.className = 'font-medium text-zinc-200';
                    strong.textContent = title;
                    captionEl.append(strong);
                    if (caption) {
                        captionEl.append(` — ${caption}`);
                    }
                } else if (caption) {
                    captionEl.append(caption);
                }

                const counter = document.createElement('span');
                counter.className = 'ml-1.5 font-mono text-zinc-500';
                counter.textContent = `${index + 1} / ${slides.length}`;
                captionEl.append(counter);
            }
        }

        function applyCurrentParking(nextCurrentValue, { lockOverflow = true } = {}) {
            if (!looping) return;
            const currentProp = track.style.getPropertyValue('--current').trim();
            const desiredProp = nextCurrentValue === null ? '' : String(nextCurrentValue);
            if (currentProp === desiredProp) return;

            const anchorEl = slides[nearestDomIndex()];
            const beforeOffset = anchorEl.offsetLeft;

            if (unlockFrames) {
                cancelAnimationFrame(unlockFrames);
                unlockFrames = 0;
            }

            track.style.scrollSnapType = 'none';
            if (lockOverflow) {
                track.style.overflowX = 'hidden';
            }

            if (nextCurrentValue === null) {
                track.style.removeProperty('--current');
            } else {
                track.style.setProperty('--current', String(nextCurrentValue));
            }

            const afterOffset = anchorEl.offsetLeft;
            const diff = afterOffset - beforeOffset;
            if (diff !== 0) {
                const prevBehavior = track.style.scrollBehavior;
                track.style.scrollBehavior = 'auto';
                track.scrollLeft += diff;
                track.style.scrollBehavior = prevBehavior;
            }

            track.style.removeProperty('scroll-snap-type');
            if (lockOverflow) {
                unlockFrames = requestAnimationFrame(() => {
                    unlockFrames = requestAnimationFrame(() => {
                        track.style.removeProperty('overflow-x');
                        unlockFrames = 0;
                    });
                });
            }
        }

        function scrollToSlide(targetDomIndex) {
            const targetEl = slides[targetDomIndex];
            if (!targetEl) return;
            const delta = slideDeltaFromCenter(targetEl);
            renderActiveUI(targetDomIndex);

            if (Math.abs(delta) < 1) {
                pendingTarget = null;
                requestedFromScrollLeft = null;
                return;
            }

            pendingTarget = targetDomIndex;
            requestedFromScrollLeft = track.scrollLeft;
            track.scrollBy({
                left: delta,
                behavior: reducedMotion.matches ? 'instant' : 'smooth',
            });
        }

        function stepVisual(deltaStep) {
            if (inDomOrderTrip) {
                queuedStep = deltaStep;
                return;
            }

            const visual = getVisualSlides();
            const baseDomIndex = pendingTarget !== null ? pendingTarget : nearestDomIndex();
            const visualPos = visual.findIndex((item) => item.domIndex === baseDomIndex);
            if (visualPos === -1) return;

            const nextPos = visualPos + deltaStep;
            if (nextPos < 0 || nextPos >= visual.length) return;

            scrollToSlide(visual[nextPos].domIndex);
        }

        function goToMarker(targetDomIndex) {
            const currentDom = pendingTarget !== null ? pendingTarget : nearestDomIndex();
            if (targetDomIndex === currentDom && !inDomOrderTrip) return;

            queuedStep = null;
            if (looping) {
                inDomOrderTrip = true;
                applyCurrentParking(null, { lockOverflow: false });
            }
            scrollToSlide(targetDomIndex);
        }

        function handleSettle() {
            if (
                pendingTarget !== null &&
                requestedFromScrollLeft !== null &&
                Math.abs(track.scrollLeft - requestedFromScrollLeft) < 1 &&
                Math.abs(slideDeltaFromCenter(slides[pendingTarget])) > 2
            ) {
                return;
            }

            const settled = nearestDomIndex();
            if (pendingTarget !== null && settled !== pendingTarget) {
                const distToPending = Math.abs(slideDeltaFromCenter(slides[pendingTarget]));
                if (distToPending > 4) {
                    // Stale settle from an earlier scroll before the pending scroll landed
                    return;
                }
            }

            pendingTarget = null;
            requestedFromScrollLeft = null;
            renderActiveUI(settled);

            const hadQueuedStep = queuedStep !== null;
            const stepToReplay = queuedStep;
            queuedStep = null;
            inDomOrderTrip = false;

            if (looping) {
                applyCurrentParking(settled, { lockOverflow: !hadQueuedStep });
            }

            if (settled !== lastSettledIndex) {
                lastSettledIndex = settled;
                if (statusEl) {
                    const title = slides[settled].dataset.slideTitle || `Slide ${settled + 1}`;
                    statusEl.textContent = `Slide ${settled + 1} of ${slides.length}: ${title}`;
                }
            }

            if (hadQueuedStep && stepToReplay !== null) {
                stepVisual(stepToReplay);
            }
        }

        prevBtn?.addEventListener('click', () => stepVisual(-1));
        nextBtn?.addEventListener('click', () => stepVisual(1));

        markers.forEach(({ btn }, idx) => {
            btn.addEventListener('click', () => goToMarker(idx));
        });

        track.addEventListener('scroll', () => {
            if (!supportsScrollEnd) {
                window.clearTimeout(settleTimer);
                settleTimer = window.setTimeout(handleSettle, 140);
            }
            if (pendingTarget !== null) return;
            if (scrollRaf) return;
            scrollRaf = requestAnimationFrame(() => {
                scrollRaf = 0;
                const nearest = nearestDomIndex();
                if (nearest !== activeIndex) {
                    renderActiveUI(nearest);
                }
            });
        });

        if (supportsScrollEnd) {
            track.addEventListener('scrollend', handleSettle);
        }

        track.addEventListener('keydown', (e) => {
            if (e.target !== track) return;
            if (e.key === 'ArrowRight') {
                e.preventDefault();
                stepVisual(1);
            } else if (e.key === 'ArrowLeft') {
                e.preventDefault();
                stepVisual(-1);
            }
        });

        renderActiveUI(0);
        if (looping) {
            applyCurrentParking(0, { lockOverflow: false });
        }
    }
}

document.addEventListener('DOMContentLoaded', () => {
    const detectedOs = detectPlatform();
    setupTabGroup('desktop', detectedOs);
    setupTabGroup('deploy', 'vps');
    setupCopyButtons();
    setupCarousels();
    void hydrateLatestRelease();
});
