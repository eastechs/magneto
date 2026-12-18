const { execFile } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const path = require('node:path');
const {
    app,
    dialog,
    safeStorage,
    BrowserWindow,
    ipcMain,
    Menu,
    nativeImage,
    Notification,
    shell,
    Tray,
} = require('electron');
const { clientToken, runStdioMcpServer, startHttpMcpServer } = require('./mcp');

const { isServerPage, isSplashPage, serverDestination } = require('./trusted-pages');

const IS_STDIO_MCP = process.argv.includes('--mcp');

const DEFAULT_CONFIG = {
    serverUrl: 'http://localhost:42080',
    vmName: 'Magneto',
    autoStartVm: true,
    theme: 'orange',
    mcpEnabled: false,
    mcpPort: 42070,
    apiToken: '',
    windowBounds: { width: 1280, height: 840 },
};

const VMPAL_HELPER = '/Applications/VMPal.app/Contents/Helpers/VMPalMachine.app/Contents/MacOS/VMPalMachine';

let mainWindow = null;
let tray = null;
let config = { ...DEFAULT_CONFIG };
let encryptedToken = '';
let activeTransfersCount = 0;
let pendingMagnetUrl = null;
let pendingTorrentPath = null;
let isQuitting = false;
let httpMcpHandle = null;
let mcpStatus = { running: false, url: null, error: null };
let nextDownloadId = 1;
const desktopDownloads = new Map();
const downloadItems = new Map();
const allowedDownloadPaths = new Set();
let downloadsBroadcastTimer = null;

// Single-instance lock applies only to the GUI app, never headless --mcp stdio workers...
if (!IS_STDIO_MCP) {
    const gotLock = app.requestSingleInstanceLock();
    if (!gotLock) {
        app.quit();
    }
}

function configPath() {
    return path.join(app.getPath('userData'), 'config.json');
}

async function secureStorageAvailable() {
    return (
        (await safeStorage.isAsyncEncryptionAvailable()) &&
        (process.platform !== 'linux' || safeStorage.getSelectedStorageBackend() !== 'basic_text')
    );
}

async function approveWrite(method, endpoint, body, origin) {
    const targets = body?.paths ?? [
        body?.path,
        body?.name,
        body?.destination,
        body?.target_dir,
        body?.hours && String(body.hours) + ' hours',
    ];
    const details = targets
        .filter(Boolean)
        .map((item) => JSON.stringify(item))
        .join('\n');
    const { response } = await dialog.showMessageBox({
        type: 'warning',
        title: 'Magneto MCP',
        message: 'Allow this agent to change Magneto?',
        detail: [origin, method + ' ' + endpoint, details].filter(Boolean).join('\n'),
        buttons: ['Cancel', 'Allow once'],
        defaultId: 0,
        cancelId: 0,
    });
    return response === 1;
}

async function loadConfig() {
    let shouldReEncrypt = false;
    try {
        const raw = fs.readFileSync(configPath(), 'utf8');
        const parsed = JSON.parse(raw);
        if (parsed.encryptedToken) {
            encryptedToken = parsed.encryptedToken;
            parsed.apiToken = '';
            try {
                if (await secureStorageAvailable()) {
                    const decrypted = await safeStorage.decryptStringAsync(Buffer.from(encryptedToken, 'base64'));
                    parsed.apiToken = decrypted.result;
                    shouldReEncrypt = decrypted.shouldReEncrypt;
                }
            } catch {
                // Keep the configured server even if its keychain entry is unavailable.
                parsed.mcpEnabled = false;
            }
            delete parsed.encryptedToken;
        }
        config = {
            ...DEFAULT_CONFIG,
            ...parsed,
            windowBounds: { ...DEFAULT_CONFIG.windowBounds, ...parsed.windowBounds },
        };
    } catch {
        config = { ...DEFAULT_CONFIG };
    }
    const requestedOrigin = normalizeServerUrl(process.env.MAGNETO_URL || config.serverUrl);
    const origin = requestedOrigin || DEFAULT_CONFIG.serverUrl;
    if (!requestedOrigin || normalizeServerUrl(config.serverUrl) !== origin) {
        config.apiToken = '';
        encryptedToken = '';
    }
    config.serverUrl = origin;
    if (config.apiToken && !IS_STDIO_MCP && (!encryptedToken || shouldReEncrypt)) {
        await setApiToken(config.apiToken);
        saveConfigToDisk();
    }
    if (requestedOrigin && process.env.MAGNETO_API_TOKEN) {
        config.apiToken = process.env.MAGNETO_API_TOKEN.trim();
    }
    config.mcpPort = normalizePort(config.mcpPort) || DEFAULT_CONFIG.mcpPort;
}

async function setApiToken(token) {
    const origin = config.serverUrl;
    if (token !== config.apiToken || !token) encryptedToken = '';
    config.apiToken = token;
    if (!token || token === process.env.MAGNETO_API_TOKEN?.trim()) return;
    try {
        if (!(await secureStorageAvailable())) return;
        const encrypted = await safeStorage.encryptStringAsync(token);
        // A user can switch servers or clear the token while the keychain responds.
        if (config.serverUrl === origin && config.apiToken === token) encryptedToken = encrypted.toString('base64');
    } catch {
        // Keep the token in memory when the OS key store is locked.
    }
}

function saveConfigToDisk() {
    try {
        fs.mkdirSync(path.dirname(configPath()), { recursive: true });
        const { apiToken, ...stored } = config;
        if (encryptedToken) stored.encryptedToken = encryptedToken;
        const tmp = configPath() + '.' + process.pid;
        fs.writeFileSync(tmp, JSON.stringify(stored, null, 2), { mode: 0o600 });
        fs.renameSync(tmp, configPath());
        return !apiToken || Boolean(stored.encryptedToken);
    } catch {
        return false;
    }
}

function normalizeServerUrl(raw) {
    try {
        const parsed = new URL(String(raw || '').trim());
        if (parsed.username || parsed.password) return null;
        if (
            parsed.protocol !== 'https:' &&
            !(parsed.protocol === 'http:' && ['127.0.0.1', 'localhost', '[::1]'].includes(parsed.hostname))
        ) {
            return null;
        }
        return parsed.origin;
    } catch {
        return null;
    }
}

function normalizePort(raw) {
    const n = Number(raw);
    if (!Number.isInteger(n) || n < 1024 || n > 65535) {
        return null;
    }
    return n;
}

function isLocalUrl(raw) {
    try {
        const u = new URL(raw);
        return u.hostname === 'localhost' || u.hostname === '127.0.0.1';
    } catch {
        return false;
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
            if (!IS_STDIO_MCP && fs.existsSync('/Applications/VMPal.app')) {
                void shell.openPath('/Applications/VMPal.app');
            }
            resolve({
                ok: false,
                message: (stderr || err.message || 'Could not start VM').trim(),
            });
        });
    });
}

async function ensureServerReady() {
    if (await probeHealth(config.serverUrl, 1500)) {
        return true;
    }
    if (!config.autoStartVm || !isLocalUrl(config.serverUrl)) {
        return false;
    }
    const res = await startVmpalVm(config.vmName);
    if (!res.ok) {
        return false;
    }
    for (let i = 0; i < 15; i++) {
        await new Promise((r) => setTimeout(r, 1500));
        if (await probeHealth(config.serverUrl, 1500)) {
            return true;
        }
    }
    return false;
}

async function reconcileHttpMcpServer() {
    if (httpMcpHandle) {
        await httpMcpHandle.close();
        httpMcpHandle = null;
    }
    if (!config.mcpEnabled) {
        mcpStatus = { running: false, url: null, error: null };
        updateTrayMenu();
        return mcpStatus;
    }
    try {
        httpMcpHandle = await startHttpMcpServer({
            port: config.mcpPort,
            getConfig: () => config,
            ensureServerReady,
            approveWrite,
        });
        mcpStatus = { running: true, url: httpMcpHandle.url, error: null };
    } catch (err) {
        mcpStatus = {
            running: false,
            url: null,
            error: err instanceof Error ? err.message : String(err),
        };
    }
    updateTrayMenu();
    return mcpStatus;
}

function getStdioCommandInfo() {
    if (app.isPackaged) {
        return {
            command: process.execPath,
            args: ['--mcp'],
        };
    }
    return {
        command: process.execPath,
        args: [__dirname, '--mcp'],
    };
}

function isOnMagnetoServer() {
    if (!mainWindow || mainWindow.isDestroyed()) {
        return false;
    }
    const current = mainWindow.webContents.getURL();
    return isServerPage(current, config.serverUrl);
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
        const dest = serverDestination(targetPath, config.serverUrl);
        await mainWindow.loadURL(dest);
    } else {
        await mainWindow.loadFile(path.join(__dirname, 'offline.html'));
    }
}

function openDesktopSettings(mode = 'settings') {
    focusMainWindow();
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    void mainWindow.loadFile(path.join(__dirname, 'offline.html'), {
        query: { mode },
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
        const limit = Number(process.env.MAGNETO_TORRENT_METADATA_MB || 32);
        if (!Number.isSafeInteger(limit) || limit <= 0 || stat.size > limit * 1024 * 1024) {
            dialog.showErrorBox(
                'Cannot open torrent',
                'Check the torrent size and the MAGNETO_TORRENT_METADATA_MB setting (default 32 MiB).',
            );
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
        void mainWindow.loadURL(serverDestination(pathname, config.serverUrl));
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
    const windowIconPath = path.join(__dirname, 'assets', 'icon.png');
    mainWindow = new BrowserWindow({
        width,
        height,
        x,
        y,
        minWidth: 920,
        minHeight: 620,
        backgroundColor: '#09090b',
        icon: process.platform !== 'darwin' && fs.existsSync(windowIconPath) ? windowIconPath : undefined,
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
        if (process.platform === 'darwin' && !isQuitting) {
            event.preventDefault();
            mainWindow.hide();
        }
    });

    mainWindow.webContents.setWindowOpenHandler(({ url }) => {
        if (isServerPage(url, config.serverUrl)) {
            return { action: 'allow' };
        }
        if (/^https?:\/\//i.test(url)) {
            void shell.openExternal(url);
        }
        return { action: 'deny' };
    });

    const guardNavigation = (event) => {
        const { url } = event;
        if (isServerPage(url, config.serverUrl) || isSplashPage(url)) {
            return;
        }
        event.preventDefault();
        if (/^https?:\/\//i.test(url)) {
            void shell.openExternal(url);
        }
    };
    mainWindow.webContents.on('will-navigate', guardNavigation);
    mainWindow.webContents.on('will-redirect', guardNavigation);

    mainWindow.webContents.on('did-fail-load', (_event, errorCode, _desc, validatedURL) => {
        if (errorCode === -3) {
            return;
        }
        if (validatedURL && isServerPage(validatedURL, config.serverUrl)) {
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

    mainWindow.webContents.session.on('will-download', (_event, item) => {
        const id = String(nextDownloadId++);
        const startedAt = Date.now();
        let lastSampleAt = startedAt;
        let lastSampleBytes = 0;

        const record = {
            id,
            filename: item.getFilename() || 'download',
            savePath: item.getSavePath() || '',
            receivedBytes: item.getReceivedBytes() || 0,
            totalBytes: item.getTotalBytes() || 0,
            speedBytesPerSec: 0,
            state: item.isPaused() ? 'paused' : 'progressing',
            startedAt,
            finishedAt: null,
        };

        desktopDownloads.set(id, record);
        downloadItems.set(id, item);
        trimDownloadHistory();
        syncWindowDownloadProgress();
        broadcastDownloadsNow();

        item.on('updated', (_updateEvent, state) => {
            const now = Date.now();
            const received = item.getReceivedBytes() || 0;
            const total = item.getTotalBytes() || 0;
            const savePath = item.getSavePath() || record.savePath;
            if (savePath) {
                record.savePath = savePath;
                allowedDownloadPaths.add(savePath);
            }
            record.filename = item.getFilename() || record.filename;
            record.receivedBytes = received;
            record.totalBytes = total;

            const elapsedSec = (now - lastSampleAt) / 1000;
            if (elapsedSec >= 0.4) {
                const delta = Math.max(0, received - lastSampleBytes);
                record.speedBytesPerSec = Math.round(delta / elapsedSec);
                lastSampleAt = now;
                lastSampleBytes = received;
            }

            if (state === 'interrupted') {
                record.state = 'interrupted';
                record.speedBytesPerSec = 0;
            } else if (item.isPaused()) {
                record.state = 'paused';
                record.speedBytesPerSec = 0;
            } else {
                record.state = 'progressing';
            }

            syncWindowDownloadProgress();
            scheduleDownloadsBroadcast();
        });

        item.once('done', (_doneEvent, state) => {
            const savePath = item.getSavePath() || record.savePath;
            if (savePath) {
                record.savePath = savePath;
                allowedDownloadPaths.add(savePath);
            }
            record.filename = item.getFilename() || record.filename;
            record.receivedBytes = item.getReceivedBytes() || record.receivedBytes;
            record.totalBytes =
                item.getTotalBytes() || (state === 'completed' ? record.receivedBytes : record.totalBytes);
            record.speedBytesPerSec = 0;
            record.state = state;
            record.finishedAt = Date.now();
            downloadItems.delete(id);

            syncWindowDownloadProgress();
            broadcastDownloadsNow();

            if (state === 'completed') {
                if (process.platform === 'darwin' && app.dock && savePath) {
                    app.dock.downloadFinished(savePath);
                }
                if (Notification.isSupported()) {
                    const note = new Notification({
                        title: 'Download finished',
                        body: record.filename,
                    });
                    if (savePath) {
                        note.on('click', () => shell.showItemInFolder(savePath));
                    }
                    note.show();
                }
            }
        });
    });

    void openServerOrSplash('/');
}

function getDownloadSnapshot() {
    return Array.from(desktopDownloads.values()).sort((a, b) => b.startedAt - a.startedAt);
}

function trimDownloadHistory() {
    const all = getDownloadSnapshot();
    const finished = all.filter((d) => d.state !== 'progressing' && d.state !== 'paused');
    if (finished.length > 15) {
        for (const stale of finished.slice(15)) {
            desktopDownloads.delete(stale.id);
        }
    }
}

function syncWindowDownloadProgress() {
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    const active = Array.from(desktopDownloads.values()).filter(
        (d) => d.state === 'progressing' || d.state === 'paused',
    );
    if (active.length === 0) {
        mainWindow.setProgressBar(-1);
        return;
    }
    const known = active.filter((d) => d.totalBytes > 0);
    if (known.length === active.length) {
        const total = known.reduce((sum, d) => sum + d.totalBytes, 0);
        const received = known.reduce((sum, d) => sum + d.receivedBytes, 0);
        mainWindow.setProgressBar(total > 0 ? Math.min(1, received / total) : 0);
    } else {
        // Streaming archive (e.g. Folder ZIP) where Content-Length is unknown: show indeterminate progress...
        mainWindow.setProgressBar(2);
    }
}

function broadcastDownloadsNow() {
    clearTimeout(downloadsBroadcastTimer);
    downloadsBroadcastTimer = null;
    if (!mainWindow || mainWindow.isDestroyed()) {
        return;
    }
    if (isOnMagnetoServer() || isSplashPage(mainWindow.webContents.getURL())) {
        mainWindow.webContents.send('magneto:downloads-changed', getDownloadSnapshot());
    }
}

function scheduleDownloadsBroadcast() {
    if (downloadsBroadcastTimer) {
        return;
    }
    downloadsBroadcastTimer = setTimeout(() => {
        broadcastDownloadsNow();
    }, 250);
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
                              click: () => openDesktopSettings('settings'),
                          },
                          {
                              label: 'AI Agents (MCP Server)…',
                              click: () => openDesktopSettings('mcp'),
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
                { label: 'Trash', accelerator: 'CmdOrCtrl+4', click: () => navigateTo('/trash') },
                { label: 'Settings', accelerator: 'CmdOrCtrl+5', click: () => navigateTo('/settings') },
                ...(process.platform !== 'darwin'
                    ? [
                          { type: 'separator' },
                          {
                              label: 'Change Server URL…',
                              accelerator: 'CmdOrCtrl+,',
                              click: () => openDesktopSettings('settings'),
                          },
                          {
                              label: 'AI Agents (MCP Server)…',
                              click: () => openDesktopSettings('mcp'),
                          },
                      ]
                    : []),
                { type: 'separator' },
                { role: process.platform === 'darwin' ? 'close' : 'quit' },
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
    const isMac = process.platform === 'darwin';
    const preferred = isMac ? 'trayTemplate.png' : 'tray.png';
    let trayIconPath = path.join(__dirname, 'assets', preferred);
    if (!fs.existsSync(trayIconPath)) {
        trayIconPath = path.join(__dirname, 'assets', 'icon.png');
    }
    if (!fs.existsSync(trayIconPath)) {
        return;
    }
    const img = nativeImage.createFromPath(trayIconPath);
    if (isMac) {
        img.setTemplateImage(true);
    }
    tray = new Tray(img);
    tray.setToolTip('Magneto');
    if (!isMac) {
        tray.on('click', () => focusMainWindow());
    }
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

    const mcpLabel = mcpStatus.running ? `MCP: On (:${config.mcpPort})` : 'MCP: Off';

    tray.setContextMenu(
        Menu.buildFromTemplate([
            { label: statusLabel, enabled: false },
            { label: mcpLabel, enabled: false },
            { type: 'separator' },
            { label: 'Open Magneto', click: () => focusMainWindow() },
            { label: 'New Transfer…', click: () => triggerNewTransfer() },
            { type: 'separator' },
            { label: 'Files', click: () => navigateTo('/files') },
            { label: 'Transfers', click: () => navigateTo('/transfers') },
            { label: 'RSS Automation', click: () => navigateTo('/rss') },
            { label: 'Trash', click: () => navigateTo('/trash') },
            { type: 'separator' },
            { label: 'AI Agents (MCP Server)…', click: () => openDesktopSettings('mcp') },
            { label: 'Change Server URL…', click: () => openDesktopSettings('settings') },
            ...(process.platform === 'darwin'
                ? [
                      {
                          label: `Start VMPal VM (${config.vmName})`,
                          click: () => void startVmpalVm(config.vmName),
                      },
                  ]
                : []),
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

function isMainFrame(event) {
    return (
        mainWindow &&
        !mainWindow.isDestroyed() &&
        event.sender === mainWindow.webContents &&
        event.senderFrame &&
        event.senderFrame === mainWindow.webContents.mainFrame
    );
}

function isTrustedSender(event) {
    return (
        isMainFrame(event) &&
        (isServerPage(event.senderFrame.url, config.serverUrl) || isSplashPage(event.senderFrame.url))
    );
}

// IPC Handlers
ipcMain.on('magneto:set-active-count', (event, count) => {
    if (!isTrustedSender(event)) return;
    const next = Math.max(0, Number(count) || 0);
    activeTransfersCount = next;

    if (process.platform === 'darwin' && app.dock) {
        app.dock.setBadge(next > 0 ? String(next) : '');
    }
    updateTrayMenu();
});

ipcMain.on('magneto:notify', (event, payload) => {
    if (!isTrustedSender(event)) return;
    if (!Notification.isSupported()) {
        return;
    }
    const title = String(payload?.title || 'Magneto').slice(0, 120);
    const body = String(payload?.body || '').slice(0, 300);
    const route = typeof payload?.route === 'string' && payload.route.startsWith('/') ? payload.route : '/transfers';
    const note = new Notification({ title, body });
    note.on('click', () => navigateTo(route));
    note.show();
});

ipcMain.on('magneto:open-server-settings', (event) => {
    if (!isTrustedSender(event)) return;
    openDesktopSettings('settings');
});

ipcMain.on('magneto:open-mcp-settings', (event) => {
    if (!isTrustedSender(event)) return;
    openDesktopSettings('mcp');
});

ipcMain.on('magneto:set-theme', (event, theme) => {
    if (!isTrustedSender(event)) return;
    const clean = String(theme || '')
        .trim()
        .toLowerCase();
    if (/^(sky|cyan|teal|emerald|indigo|violet|pink|rose|amber|orange)$/.test(clean)) {
        config.theme = clean;
        saveConfigToDisk();
    }
});

ipcMain.handle('magneto:get-downloads', (event) => {
    if (!isTrustedSender(event)) {
        return [];
    }
    return getDownloadSnapshot();
});

ipcMain.on('magneto:download-action', (event, payload) => {
    if (!isTrustedSender(event)) {
        return;
    }
    const action = String(payload?.action || '');
    const id = String(payload?.id || '');

    if (action === 'clear-completed') {
        for (const [key, rec] of desktopDownloads.entries()) {
            if (rec.state !== 'progressing' && rec.state !== 'paused') {
                desktopDownloads.delete(key);
            }
        }
        broadcastDownloadsNow();
        return;
    }

    const record = desktopDownloads.get(id);
    const item = downloadItems.get(id);

    switch (action) {
        case 'pause':
            if (item && !item.isPaused()) {
                item.pause();
                if (record) {
                    record.state = 'paused';
                    record.speedBytesPerSec = 0;
                }
                broadcastDownloadsNow();
            }
            break;
        case 'resume':
            if (item && item.canResume()) {
                item.resume();
                if (record) {
                    record.state = 'progressing';
                }
                broadcastDownloadsNow();
            }
            break;
        case 'cancel':
            if (item) {
                item.cancel();
            }
            break;
        case 'dismiss':
            if (record && record.state !== 'progressing' && record.state !== 'paused') {
                desktopDownloads.delete(id);
                broadcastDownloadsNow();
            }
            break;
        case 'show':
            if (record?.savePath && allowedDownloadPaths.has(record.savePath) && fs.existsSync(record.savePath)) {
                shell.showItemInFolder(record.savePath);
            }
            break;
        case 'open':
            if (record?.savePath && allowedDownloadPaths.has(record.savePath) && fs.existsSync(record.savePath)) {
                void shell.openPath(record.savePath);
            }
            break;
    }
});

ipcMain.handle('magneto:set-api-token', async (event, token) => {
    if (!isTrustedSender(event)) {
        return { ok: false, message: 'Unauthorized origin' };
    }
    const clean = String(token || '').trim();
    if (!clean.startsWith('mg_')) {
        return { ok: false, message: 'Token must start with mg_' };
    }
    await setApiToken(clean);
    if (!saveConfigToDisk()) return { ok: false, message: 'Secure storage unavailable. Token is in memory only.' };
    const status = await reconcileHttpMcpServer();
    return { ok: true, mcpStatus: status };
});

function assertSplashSender(event) {
    const senderUrl = event.senderFrame?.url || '';
    return isMainFrame(event) && isSplashPage(senderUrl);
}

ipcMain.handle('magneto:get-config', (event) => {
    if (!assertSplashSender(event)) return null;
    return {
        serverUrl: config.serverUrl,
        vmName: config.vmName,
        autoStartVm: config.autoStartVm,
        theme: config.theme || 'orange',
        mcpEnabled: Boolean(config.mcpEnabled),
        mcpPort: config.mcpPort,
        clientToken: clientToken(config),
        hasApiToken: Boolean(config.apiToken),
        apiTokenPrefix: config.apiToken ? `${config.apiToken.slice(0, 10)}••••` : '',
        mcpStatus,
        stdioInfo: getStdioCommandInfo(),
    };
});

ipcMain.handle('magneto:save-config', async (event, next) => {
    if (!assertSplashSender(event)) return { ok: false, message: 'Unauthorized' };
    const normalized = normalizeServerUrl(next?.serverUrl);
    if (!normalized) {
        return { ok: false, message: 'Use HTTPS for remote servers or HTTP on localhost.' };
    }
    if (config.serverUrl !== normalized) {
        config.apiToken = '';
        encryptedToken = '';
    }
    config.serverUrl = normalized;
    config.vmName = String(next?.vmName || 'Magneto').trim() || 'Magneto';
    config.autoStartVm = Boolean(next?.autoStartVm);
    saveConfigToDisk();
    buildMenu();
    updateTrayMenu();
    return { ok: true, config: { serverUrl: normalized } };
});

ipcMain.handle('magneto:save-mcp-config', async (event, next) => {
    if (!assertSplashSender(event)) return { ok: false, message: 'Unauthorized' };
    const port = normalizePort(next?.mcpPort ?? config.mcpPort);
    if (!port) {
        return { ok: false, message: 'MCP port must be an integer between 1024 and 65535.' };
    }
    config.mcpEnabled = Boolean(next?.mcpEnabled);
    config.mcpPort = port;
    if (next?.clearToken) {
        await setApiToken('');
    } else if (typeof next?.apiToken === 'string' && next.apiToken.trim() !== '') {
        await setApiToken(next.apiToken.trim());
    }
    const persisted = saveConfigToDisk();
    const status = await reconcileHttpMcpServer();
    return {
        ok: true,
        clientToken: clientToken(config),
        persisted,
        mcpStatus: status,
        hasApiToken: Boolean(config.apiToken),
        apiTokenPrefix: config.apiToken ? `${config.apiToken.slice(0, 10)}••••` : '',
    };
});

ipcMain.handle('magneto:test-mcp-api', async (event) => {
    if (!assertSplashSender(event)) return { ok: false, message: 'Unauthorized' };
    if (!config.apiToken) {
        return {
            ok: false,
            message: 'Save a Magneto API token first (Settings → Generate API token).',
        };
    }
    try {
        const res = await fetch(new URL('/api/status', config.serverUrl), {
            redirect: 'error',
            headers: {
                Accept: 'application/json',
                Authorization: `Bearer ${config.apiToken}`,
            },
        });
        if (!res.ok) {
            return { ok: false, message: `Server returned HTTP ${res.status}. Check your API token.` };
        }
        const data = await res.json();
        return {
            ok: true,
            message: `Authenticated as ${data?.user?.name || 'owner'} · Scanner: ${data?.scanner_engine || 'noop'} · Active transfers: ${data?.active_transfers ?? 0}`,
        };
    } catch (err) {
        return { ok: false, message: err instanceof Error ? err.message : String(err) };
    }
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

if (!IS_STDIO_MCP) {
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
        if (httpMcpHandle) {
            void httpMcpHandle.close();
        }
    });

    app.on('activate', () => {
        focusMainWindow();
    });
}

void app.whenReady().then(async () => {
    await loadConfig();

    if (IS_STDIO_MCP) {
        if (process.platform === 'darwin' && app.dock) {
            app.dock.hide();
        }
        await runStdioMcpServer({
            getConfig: () => config,
            ensureServerReady,
            approveWrite,
        });
        return;
    }

    if (app.isPackaged) {
        app.setAsDefaultProtocolClient('magnet');
    }
    // Capture magnet: links or .torrent files passed on cold launch (Windows / Linux)...
    const initialMagnet = process.argv.find((a) => a.toLowerCase().startsWith('magnet:?'));
    if (initialMagnet) {
        pendingMagnetUrl = initialMagnet;
    }
    const initialTorrent = process.argv.find((a) => a.toLowerCase().endsWith('.torrent') && fs.existsSync(a));
    if (initialTorrent) {
        pendingTorrentPath = initialTorrent;
    }
    buildMenu();
    createTray();
    await reconcileHttpMcpServer();
    createWindow();
});
