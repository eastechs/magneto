import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import zlib from 'node:zlib';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const assetsDir = path.join(__dirname, '..', 'assets');
fs.mkdirSync(assetsDir, { recursive: true });

// Minimal zero-dependency PNG encoder using Node's built-in zlib...
function crc32(buf) {
    let c = 0xffffffff;
    for (let i = 0; i < buf.length; i++) {
        c ^= buf[i];
        for (let k = 0; k < 8; k++) {
            c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
        }
    }
    return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type, data) {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length, 0);
    const typeBuf = Buffer.from(type, 'ascii');
    const crcBuf = Buffer.alloc(4);
    crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
    return Buffer.concat([len, typeBuf, data, crcBuf]);
}

function encodePNG(width, height, rgba) {
    const raw = Buffer.alloc(height * (1 + width * 4));
    for (let y = 0; y < height; y++) {
        const rowStart = y * (1 + width * 4);
        raw[rowStart] = 0;
        rgba.copy(raw, rowStart + 1, y * width * 4, (y + 1) * width * 4);
    }
    const ihdr = Buffer.alloc(13);
    ihdr.writeUInt32BE(width, 0);
    ihdr.writeUInt32BE(height, 4);
    ihdr[8] = 8; // bit depth
    ihdr[9] = 6; // RGBA
    ihdr[10] = 0;
    ihdr[11] = 0;
    ihdr[12] = 0;

    return Buffer.concat([
        Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
        pngChunk('IHDR', ihdr),
        pngChunk('IDAT', zlib.deflateSync(raw, { level: 9 })),
        pngChunk('IEND', Buffer.alloc(0)),
    ]);
}

function clamp(v, lo, hi) {
    return v < lo ? lo : v > hi ? hi : v;
}

function smoothstep(edge0, edge1, x) {
    const t = clamp((x - edge0) / (edge1 - edge0), 0, 1);
    return t * t * (3 - 2 * t);
}

// Signed distance to a rounded rectangle centered at (0, 0)
function sdRoundedBox(px, py, bx, by, r) {
    const qx = Math.abs(px) - bx + r;
    const qy = Math.abs(py) - by + r;
    return Math.hypot(Math.max(qx, 0), Math.max(qy, 0)) + Math.min(Math.max(qx, qy), 0) - r;
}

// Signed distance to the Magneto U-magnet shape (normalized coordinates [-1, 1])
function magnetPixel(nx, ny, aa, templateOnly) {
    // Rotate slightly to match Lucide's Magnet icon silhouette...
    const angle = 0.62;
    const ca = Math.cos(angle);
    const sa = Math.sin(angle);
    const rx = nx * ca - ny * sa;
    const ry = nx * sa + ny * ca;

    const outerR = 0.46;
    const innerR = 0.22;
    const legTop = -0.34;
    const arcY = 0.06;

    // Exact seamless union of bottom semicircle ring + two straight arms:
    // Project point onto the U-centerline, then measure distance minus half-thickness.
    const midR = (outerR + innerR) / 2;
    const halfW = (outerR - innerR) / 2;

    let d;
    if (ry >= arcY) {
        // Semicircle arc centered at (0, arcY) with radius midR
        d = Math.abs(Math.hypot(rx, ry - arcY) - midR) - halfW;
    } else {
        // Two vertical segments at x = ±midR, y in [legTop, arcY]
        const ax = Math.abs(rx) - midR;
        const dyTop = legTop - ry;
        if (ry < legTop) {
            // Flat-ish rounded cap at top of each pole
            d = sdRoundedBox(Math.abs(rx) - midR, ry - (legTop + arcY) / 2, halfW, (arcY - legTop) / 2, 0.03);
        } else {
            d = Math.abs(ax) - halfW;
            // Smooth join near top cap
            if (dyTop > -0.04) {
                d = Math.max(
                    d,
                    sdRoundedBox(Math.abs(rx) - midR, ry - (legTop + arcY) / 2, halfW, (arcY - legTop) / 2, 0.03),
                );
            }
        }
    }

    const alpha = 1 - smoothstep(-aa, aa, d);
    if (alpha <= 0) {
        return null;
    }

    if (templateOnly) {
        return [0, 0, 0, alpha];
    }

    // Crisp metallic pole tips at the top of the two arms with orange-400 -> orange-600 gradient...
    const tipLine = legTop + 0.14;
    const tipBlend = smoothstep(tipLine - aa, tipLine + aa, ry);
    const grad = clamp((ny + 0.6) / 1.2, 0, 1);
    const bodyR = 251 - grad * 17;
    const bodyG = 146 - grad * 58;
    const bodyB = 60 - grad * 48;

    const tipR = 244;
    const tipG = 244;
    const tipB = 245;

    const r = Math.round(tipR * (1 - tipBlend) + bodyR * tipBlend);
    const g = Math.round(tipG * (1 - tipBlend) + bodyG * tipBlend);
    const b = Math.round(tipB * (1 - tipBlend) + bodyB * tipBlend);
    return [r, g, b, alpha];
}

function renderAppIcon(size) {
    const buf = Buffer.alloc(size * size * 4);
    const pad = 0.86;
    const radius = 0.22;
    const aa = 2.2 / size;

    for (let y = 0; y < size; y++) {
        const ny = ((y + 0.5) / size) * 2 - 1;
        for (let x = 0; x < size; x++) {
            const nx = ((x + 0.5) / size) * 2 - 1;

            const boxD = sdRoundedBox(nx, ny, pad, pad, radius);
            const bgAlpha = 1 - smoothstep(-aa, aa, boxD);
            if (bgAlpha <= 0) {
                continue;
            }

            // Rich dark zinc-950 -> zinc-900 background with subtle orange border rim
            const bgGrad = clamp((ny + 1) / 2, 0, 1);
            let r = 24 - bgGrad * 15;
            let g = 24 - bgGrad * 15;
            let b = 27 - bgGrad * 16;

            // Subtle inner orange-400 highlight border
            const borderFactor = smoothstep(-0.04, -0.025, boxD) * (1 - smoothstep(-0.008, 0.004, boxD));
            r = r * (1 - borderFactor * 0.45) + 251 * (borderFactor * 0.45);
            g = g * (1 - borderFactor * 0.45) + 146 * (borderFactor * 0.45);
            b = b * (1 - borderFactor * 0.45) + 60 * (borderFactor * 0.45);

            // Overlay magnet glyph
            const fg = magnetPixel(nx * 1.15, ny * 1.15, aa * 1.35, false);
            if (fg) {
                const a = fg[3];
                r = r * (1 - a) + fg[0] * a;
                g = g * (1 - a) + fg[1] * a;
                b = b * (1 - a) + fg[2] * a;
            }

            const idx = (y * size + x) * 4;
            buf[idx] = Math.round(clamp(r, 0, 255));
            buf[idx + 1] = Math.round(clamp(g, 0, 255));
            buf[idx + 2] = Math.round(clamp(b, 0, 255));
            buf[idx + 3] = Math.round(clamp(bgAlpha * 255, 0, 255));
        }
    }

    return encodePNG(size, size, buf);
}

function renderTrayIcon(size) {
    const buf = Buffer.alloc(size * size * 4);
    const aa = 2.0 / size;
    for (let y = 0; y < size; y++) {
        const ny = ((y + 0.5) / size) * 2 - 1;
        for (let x = 0; x < size; x++) {
            const nx = ((x + 0.5) / size) * 2 - 1;
            const fg = magnetPixel(nx * 0.85, ny * 0.85, aa, true);
            if (!fg) {
                continue;
            }
            const idx = (y * size + x) * 4;
            buf[idx] = 0;
            buf[idx + 1] = 0;
            buf[idx + 2] = 0;
            buf[idx + 3] = Math.round(clamp(fg[3] * 255, 0, 255));
        }
    }
    return encodePNG(size, size, buf);
}

// Minimal zero-dependency multi-resolution Windows .ico encoder (PNG-in-ICO)...
function encodeICO(entries) {
    const header = Buffer.alloc(6);
    header.writeUInt16LE(0, 0); // reserved
    header.writeUInt16LE(1, 2); // type = 1 (icon)
    header.writeUInt16LE(entries.length, 4);

    const dirEntries = [];
    let offset = 6 + entries.length * 16;
    for (const { size, png } of entries) {
        const entry = Buffer.alloc(16);
        entry[0] = size >= 256 ? 0 : size;
        entry[1] = size >= 256 ? 0 : size;
        entry[2] = 0; // palette colors
        entry[3] = 0; // reserved
        entry.writeUInt16LE(1, 4); // color planes
        entry.writeUInt16LE(32, 6); // bits per pixel
        entry.writeUInt32LE(png.length, 8);
        entry.writeUInt32LE(offset, 12);
        dirEntries.push(entry);
        offset += png.length;
    }

    return Buffer.concat([header, ...dirEntries, ...entries.map((e) => e.png)]);
}

// 1. Write standard PNG, Windows/Linux colored tray icon, and macOS tray template icons
fs.writeFileSync(path.join(assetsDir, 'icon.png'), renderAppIcon(512));
fs.writeFileSync(path.join(assetsDir, 'tray.png'), renderAppIcon(32));
fs.writeFileSync(path.join(assetsDir, 'trayTemplate.png'), renderTrayIcon(18));
fs.writeFileSync(path.join(assetsDir, 'trayTemplate@2x.png'), renderTrayIcon(36));

// 2. Build multi-resolution Windows .ico (16..256px)
const icoSizes = [16, 32, 48, 64, 128, 256];
fs.writeFileSync(
    path.join(assetsDir, 'icon.ico'),
    encodeICO(icoSizes.map((size) => ({ size, png: renderAppIcon(size) }))),
);

// 3. Build multi-resolution macOS .icns via iconutil (if on macOS)
if (process.platform === 'darwin') {
    const iconsetDir = path.join(assetsDir, 'icon.iconset');
    fs.rmSync(iconsetDir, { recursive: true, force: true });
    fs.mkdirSync(iconsetDir, { recursive: true });

    const sizes = [16, 32, 128, 256, 512];
    for (const s of sizes) {
        fs.writeFileSync(path.join(iconsetDir, `icon_${s}x${s}.png`), renderAppIcon(s));
        fs.writeFileSync(path.join(iconsetDir, `icon_${s}x${s}@2x.png`), renderAppIcon(s * 2));
    }

    execFileSync('iconutil', ['-c', 'icns', iconsetDir, '-o', path.join(assetsDir, 'icon.icns')]);
    fs.rmSync(iconsetDir, { recursive: true, force: true });
}

console.log('Generated Magneto desktop icons (PNG, ICO, ICNS, tray) in', assetsDir);
