const { execFile } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const path = require('node:path');
const { app, BrowserWindow, ipcMain, Menu, nativeImage, Notification, shell, Tray } = require('electron');

const DEFAULT_CONFIG = {
    serverUrl: 'http://localhost:8000',
    vmName: 'Magneto',
    autoStartVm: true,
    theme: 'orange',
    windowBounds: { width: 1280, height: 840 },
};

const VMPAL_HELPER = '/Applications/VMPal.app/Contents/Helpers/VMPalMachine.app/Contents/MacOS/VMPalMachine';

let mainWindow = null;
let tray = null;
let config = { ...DEFAULT_CONFIG };
let activeTransfersCount = 0;
let pendingMagnetUrl = null;
let pendingTorrentPath = null;
let isQuitting = false;

// Ensure single instance...
const gotLock = app.requestSingleInstanceLock();
if (!gotLock) {
    app.quit();
}

function configPath() {
    return path.join(app.getPath('userData'), 'config.json');
}

function loadConfig() {
    try {
        const raw = fs.readFileSync(configPath(), 'utf8');
        const parsed = JSON.parse(raw);
        config = {
            ...DEFAULT_CONFIG,
            ...parsed,
            windowBounds: { ...DEFAULT_CONFIG.windowBounds, ...parsed.windowBounds },
        };
    } catch {
        config = { ...DEFAULT_CONFIG };
    }
    config.serverUrl = normalizeServerUrl(config.serverUrl) || DEFAULT_CONFIG.serverUrl;
}

function saveConfigToDisk() {
    try {
        fs.mkdirSync(path.dirname(configPath()), { recursive: true });
        fs.writeFileSync(configPath(), JSON.stringify(config, null, 2));
    } catch {
        // Best-effort persistence
    }
}

function normalizeServerUrl(raw) {
    try {
        const parsed = new URL(String(raw || '').trim());
        if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
            return null;
        }
        return parsed.origin;
    } catch {
        return null;
    }
}

function probeHealth(serverOrigin, timeoutMs = 1500) {
    return new Promise((resolve) => {
        const normalized = normalizeServerUrl(serverOrigin);
        if (!normalized) {
            resolve(false);
            return;
        }
        const target = new URL('/up', normalized);
        const mod = target.protocol === 'https:' ? https : http;
        const req = mod.get(target, { timeout: timeoutMs }, (res) => {
            res.resume();
            resolve(res.statusCode >= 200 && res.statusCode < 400);
        });
        req.on('timeout', () => {
            req.destroy();
            resolve(false);
        });
        req.on('error', () => resolve(false));
    });
}

function startVmpalVm(vmName) {
    const safeName = String(vmName || 'Magneto').trim() || 'Magneto';
    return new Promise((resolve) => {
        const cliBin = fs.existsSync(VMPAL_HELPER) ? VMPAL_HELPER : 'vmpal';
        const args =
            cliBin === VMPAL_HELPER
                ? ['--cli', 'start', safeName, '--background']
                : ['start', safeName, '--background'];

        execFile(cliBin, args, { timeout: 60_000 }, (err, _stdout, stderr) => {
            if (!err) {
                resolve({ ok: true });
                return;
            }
            // Fall back to opening VMPal.app if CLI isn't available...
            if (fs.existsSync('/Applications/VMPal.app')) {
                void shell.openPath('/Applications/VMPal.app');
            }
            resolve({
                ok: false,
                message: (stderr || err.message || 'Could not start VM').trim(),
            });
        });
    });
}

function isOnMagnetoServer() {
    if (!mainWindow || mainWindow.isDestroyed()) {
        return false;
    }
    const current = mainWindow.webContents.getURL();
    return current.startsWith(config.serverUrl);
}

function focusMainWindow() {
    if (!mainWindow || mainWindow.isDestroyed()) {
        createWindow();
        return;
    }
    if (mainWindow.isMinimized()) {
        mainWindow.restore();
    }
    mainWindow.show();
    mainWindow.focus();
}

async function openServerOrSplash(targetPath = '/') {
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    const healthy = await probeHealth(config.serverUrl);
    if (healthy) {
        const dest = new URL(targetPath, config.serverUrl).toString();
        await mainWindow.loadURL(dest);
    } else {
        await mainWindow.loadFile(path.join(__dirname, 'offline.html'));
    }
}

function openServerSettings() {
    focusMainWindow();
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    void mainWindow.loadFile(path.join(__dirname, 'offline.html'), {
        query: { mode: 'settings' },
    });
}

function deliverMagnet(magnetUrl) {
    if (!magnetUrl || !magnetUrl.toLowerCase().startsWith('magnet:?')) {
        return;
    }
    focusMainWindow();
    if (!isOnMagnetoServer()) {
        pendingMagnetUrl = magnetUrl;
        void openServerOrSplash(`/transfers?magnet=${encodeURIComponent(magnetUrl)}`);
        return;
    }
    mainWindow.webContents.send('magneto:open-magnet', magnetUrl);
}

function deliverTorrentFile(filePath) {
    if (!filePath || !filePath.toLowerCase().endsWith('.torrent')) {
        return;
    }
    focusMainWindow();
    if (!isOnMagnetoServer()) {
        pendingTorrentPath = filePath;
        void openServerOrSplash('/transfers');
        return;
    }
    try {
        const stat = fs.statSync(filePath);
        if (stat.size > 16 * 1024 * 1024) {
            return;
        }
        const base64 = fs.readFileSync(filePath).toString('base64');
        mainWindow.webContents.send('magneto:open-torrent', {
            name: path.basename(filePath),
            base64,
        });
    } catch {
        // Ignore unreadable file
    }
}

function navigateTo(pathname) {
    focusMainWindow();
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    if (isOnMagnetoServer()) {
        void mainWindow.loadURL(new URL(pathname, config.serverUrl).toString());
    } else {
        void openServerOrSplash(pathname);
    }
}

function triggerNewTransfer() {
    focusMainWindow();
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    if (isOnMagnetoServer()) {
        mainWindow.webContents.send('magneto:open-new-transfer');
    } else {
        void openServerOrSplash('/transfers');
    }
}

function createWindow() {
    const { width, height, x, y } = config.windowBounds;
    mainWindow = new BrowserWindow({
        width,
        height,
        x,
        y,
        minWidth: 920,
        minHeight: 620,
        backgroundColor: '#09090b',
        titleBarStyle: process.platform === 'darwin' ? 'hiddenInset' : 'default',
        trafficLightPosition: { x: 16, y: 19 },
        show: false,
        webPreferences: {
            preload: path.join(__dirname, 'preload.js'),
            contextIsolation: true,
            nodeIntegration: false,
            sandbox: true,
        },
    });

    mainWindow.once('ready-to-show', () => {
        mainWindow.show();
    });

    mainWindow.on('resize', persistWindowBounds);
    mainWindow.on('move', persistWindowBounds);

    mainWindow.on('close', (event) => {
        // On macOS, keep Magneto alive in the menu bar / Dock unless explicitly quitting...
        if (process.platform === 'darwin' && !isQuitting) {
            event.preventDefault();
            mainWindow.hide();
        }
    });

    mainWindow.webContents.setWindowOpenHandler(({ url }) => {
        if (url.startsWith(config.serverUrl)) {
            return { action: 'allow' };
        }
        if (/^https?:\/\//i.test(url)) {
            void shell.openExternal(url);
        }
        return { action: 'deny' };
    });

    mainWindow.webContents.on('will-navigate', (event, url) => {
        if (url.startsWith(config.serverUrl) || url.startsWith('file://')) {
            return;
        }
        event.preventDefault();
        if (/^https?:\/\//i.test(url)) {
            void shell.openExternal(url);
        }
    });

    mainWindow.webContents.on('did-fail-load', (_event, errorCode, _desc, validatedURL) => {
        // Ignore aborted navigations (-3); otherwise fall back to offline screen...
        if (errorCode === -3) {
            return;
        }
        if (validatedURL && validatedURL.startsWith(config.serverUrl)) {
            void mainWindow.loadFile(path.join(__dirname, 'offline.html'));
        }
    });

    mainWindow.webContents.on('did-finish-load', () => {
        if (!isOnMagnetoServer()) {
            return;
        }
        if (pendingMagnetUrl) {
            const url = pendingMagnetUrl;
            pendingMagnetUrl = null;
            mainWindow.webContents.send('magneto:open-magnet', url);
        }
        if (pendingTorrentPath) {
            const file = pendingTorrentPath;
            pendingTorrentPath = null;
            deliverTorrentFile(file);
        }
    });

    // Track file downloads with macOS Dock progress bar & completion bounce...
    mainWindow.webContents.session.on('will-download', (_event, item) => {
        item.on('updated', () => {
            if (!mainWindow || mainWindow.isDestroyed()) return;
            const total = item.getTotalBytes();
            if (total > 0) {
                mainWindow.setProgressBar(item.getReceivedBytes() / total);
            }
        });
        item.once('done', (_doneEvent, state) => {
            if (mainWindow && !mainWindow.isDestroyed()) {
                mainWindow.setProgressBar(-1);
            }
            if (state === 'completed' && process.platform === 'darwin' && app.dock) {
                app.dock.downloadFinished(item.getSavePath());
            }
        });
    });

    void openServerOrSplash('/');
}

let boundsSaveTimer = null;
function persistWindowBounds() {
    if (!mainWindow || mainWindow.isDestroyed() || mainWindow.isMinimized() || mainWindow.isFullScreen()) {
        return;
    }
    clearTimeout(boundsSaveTimer);
    boundsSaveTimer = setTimeout(() => {
        if (!mainWindow || mainWindow.isDestroyed()) return;
        config.windowBounds = mainWindow.getBounds();
        saveConfigToDisk();
    }, 400);
}

function buildMenu() {
    const template = [
        ...(process.platform === 'darwin'
            ? [
                  {
                      label: app.name,
                      submenu: [
                          { role: 'about' },
                          { type: 'separator' },
                          {
                              label: 'Change Server URL…',
                              accelerator: 'CmdOrCtrl+,',
                              click: () => openServerSettings(),
                          },
                          {
                              label: `Start VMPal VM (${config.vmName})`,
                              click: () => void startVmpalVm(config.vmName),
                          },
                          { type: 'separator' },
                          { role: 'services' },
                          { type: 'separator' },
                          { role: 'hide' },
                          { role: 'hideOthers' },
                          { role: 'unhide' },
                          { type: 'separator' },
                          { role: 'quit' },
                      ],
                  },
              ]
            : []),
        {
            label: 'File',
            submenu: [
                {
                    label: 'New Transfer…',
                    accelerator: 'CmdOrCtrl+N',
                    click: () => triggerNewTransfer(),
                },
                { type: 'separator' },
                { label: 'Files', accelerator: 'CmdOrCtrl+1', click: () => navigateTo('/files') },
                { label: 'Transfers', accelerator: 'CmdOrCtrl+2', click: () => navigateTo('/transfers') },
                { label: 'RSS Automation', accelerator: 'CmdOrCtrl+3', click: () => navigateTo('/rss') },
                { label: 'Settings', accelerator: 'CmdOrCtrl+4', click: () => navigateTo('/settings') },
                { type: 'separator' },
                { role: 'close' },
            ],
        },
        { role: 'editMenu' },
        {
            label: 'View',
            submenu: [
                { role: 'reload' },
                { role: 'forceReload' },
                { role: 'toggleDevTools' },
                { type: 'separator' },
                { role: 'resetZoom' },
                { role: 'zoomIn' },
                { role: 'zoomOut' },
                { type: 'separator' },
                { role: 'togglefullscreen' },
            ],
        },
        {
            label: 'History',
            submenu: [
                {
                    label: 'Back',
                    accelerator: 'CmdOrCtrl+[',
                    click: () => mainWindow?.webContents.navigationHistory.goBack(),
                },
                {
                    label: 'Forward',
                    accelerator: 'CmdOrCtrl+]',
                    click: () => mainWindow?.webContents.navigationHistory.goForward(),
                },
            ],
        },
        { role: 'windowMenu' },
    ];

    Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

function createTray() {
    const trayIconPath = path.join(__dirname, 'assets', 'trayTemplate.png');
    if (!fs.existsSync(trayIconPath)) {
        return;
    }
    const img = nativeImage.createFromPath(trayIconPath);
    img.setTemplateImage(true);
    tray = new Tray(img);
    tray.setToolTip('Magneto');
    updateTrayMenu();
}

function updateTrayMenu() {
    if (!tray) {
        return;
    }
    const statusLabel =
        activeTransfersCount > 0
            ? `${activeTransfersCount} active transfer${activeTransfersCount === 1 ? '' : 's'}`
            : 'No active transfers';

    tray.setContextMenu(
        Menu.buildFromTemplate([
            { label: statusLabel, enabled: false },
            { type: 'separator' },
            { label: 'Open Magneto', click: () => focusMainWindow() },
            { label: 'New Transfer…', click: () => triggerNewTransfer() },
            { type: 'separator' },
            { label: 'Files', click: () => navigateTo('/files') },
            { label: 'Transfers', click: () => navigateTo('/transfers') },
            { label: 'RSS Automation', click: () => navigateTo('/rss') },
            { type: 'separator' },
            { label: 'Change Server URL…', click: () => openServerSettings() },
            { label: `Start VMPal VM (${config.vmName})`, click: () => void startVmpalVm(config.vmName) },
            { type: 'separator' },
            {
                label: 'Quit Magneto',
                click: () => {
                    isQuitting = true;
                    app.quit();
                },
            },
        ]),
    );
}

// IPC Handlers
ipcMain.on('magneto:set-active-count', (_event, count) => {
    const next = Math.max(0, Number(count) || 0);
    const prev = activeTransfersCount;
    activeTransfersCount = next;

    if (process.platform === 'darwin' && app.dock) {
        app.dock.setBadge(next > 0 ? String(next) : '');
    }
    updateTrayMenu();

    if (prev > 0 && next === 0 && Notification.isSupported()) {
        const note = new Notification({
            title: 'Magneto',
            body: 'All active transfers have finished.',
        });
        note.on('click', () => navigateTo('/transfers'));
        note.show();
    }
});

ipcMain.on('magneto:open-server-settings', () => {
    openServerSettings();
});

ipcMain.on('magneto:set-theme', (_event, theme) => {
    const clean = String(theme || '')
        .trim()
        .toLowerCase();
    if (/^(sky|cyan|teal|emerald|indigo|violet|pink|rose|amber|orange)$/.test(clean)) {
        config.theme = clean;
        saveConfigToDisk();
    }
});

function assertSplashSender(event) {
    const senderUrl = event.senderFrame?.url || '';
    return senderUrl.startsWith('file://');
}

ipcMain.handle('magneto:get-config', (event) => {
    if (!assertSplashSender(event)) return null;
    return {
        serverUrl: config.serverUrl,
        vmName: config.vmName,
        autoStartVm: config.autoStartVm,
        theme: config.theme || 'orange',
    };
});

ipcMain.handle('magneto:save-config', (event, next) => {
    if (!assertSplashSender(event)) return { ok: false, message: 'Unauthorized' };
    const normalized = normalizeServerUrl(next?.serverUrl);
    if (!normalized) {
        return { ok: false, message: 'Enter a valid http:// or https:// server URL.' };
    }
    config.serverUrl = normalized;
    config.vmName = String(next?.vmName || 'Magneto').trim() || 'Magneto';
    config.autoStartVm = Boolean(next?.autoStartVm);
    saveConfigToDisk();
    buildMenu();
    updateTrayMenu();
    return { ok: true, config };
});

ipcMain.handle('magneto:check-health', async (event, url) => {
    if (!assertSplashSender(event)) return false;
    return probeHealth(url || config.serverUrl);
});

ipcMain.handle('magneto:start-vm', async (event, vmName) => {
    if (!assertSplashSender(event)) return { ok: false, message: 'Unauthorized' };
    return startVmpalVm(vmName || config.vmName);
});

ipcMain.handle('magneto:connect-now', async (event) => {
    if (!assertSplashSender(event)) return false;
    await openServerOrSplash('/');
    return true;
});

// macOS protocol & file handlers (can fire before app is ready!)
app.on('open-url', (event, url) => {
    event.preventDefault();
    if (app.isReady() && mainWindow) {
        deliverMagnet(url);
    } else {
        pendingMagnetUrl = url;
    }
});

app.on('open-file', (event, filePath) => {
    event.preventDefault();
    if (app.isReady() && mainWindow) {
        deliverTorrentFile(filePath);
    } else {
        pendingTorrentPath = filePath;
    }
});

app.on('second-instance', (_event, argv) => {
    focusMainWindow();
    const magnetArg = argv.find((a) => a.toLowerCase().startsWith('magnet:?'));
    if (magnetArg) {
        deliverMagnet(magnetArg);
    }
    const torrentArg = argv.find((a) => a.toLowerCase().endsWith('.torrent'));
    if (torrentArg) {
        deliverTorrentFile(torrentArg);
    }
});

app.on('before-quit', () => {
    isQuitting = true;
});

app.on('activate', () => {
    focusMainWindow();
});

void app.whenReady().then(() => {
    loadConfig();
    if (app.isPackaged) {
        app.setAsDefaultProtocolClient('magnet');
    }
    buildMenu();
    createTray();
    createWindow();
});
