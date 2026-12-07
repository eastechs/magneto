const { contextBridge, ipcRenderer } = require('electron');

const isLocalSplash = window.location.protocol === 'file:';

const api = {
    isDesktop: true,
    platform: process.platform,
    setActiveCount(count) {
        ipcRenderer.send('magneto:set-active-count', Number(count) || 0);
    },
    setTheme(theme) {
        ipcRenderer.send('magneto:set-theme', String(theme || 'orange'));
    },
    notify(payload) {
        ipcRenderer.send('magneto:notify', payload);
    },
    setApiToken(token) {
        return ipcRenderer.invoke('magneto:set-api-token', String(token || ''));
    },
    openServerSettings() {
        ipcRenderer.send('magneto:open-server-settings');
    },
    openMcpSettings() {
        ipcRenderer.send('magneto:open-mcp-settings');
    },
    onOpenNewTransfer(callback) {
        const listener = () => callback();
        ipcRenderer.on('magneto:open-new-transfer', listener);
        return () => ipcRenderer.removeListener('magneto:open-new-transfer', listener);
    },
    onOpenMagnet(callback) {
        const listener = (_event, magnetUrl) => callback(magnetUrl);
        ipcRenderer.on('magneto:open-magnet', listener);
        return () => ipcRenderer.removeListener('magneto:open-magnet', listener);
    },
    onOpenTorrent(callback) {
        const listener = (_event, payload) => callback(payload);
        ipcRenderer.on('magneto:open-torrent', listener);
        return () => ipcRenderer.removeListener('magneto:open-torrent', listener);
    },
    getDownloads() {
        return ipcRenderer.invoke('magneto:get-downloads');
    },
    onDownloadsChanged(callback) {
        const listener = (_event, downloads) => callback(downloads);
        ipcRenderer.on('magneto:downloads-changed', listener);
        return () => ipcRenderer.removeListener('magneto:downloads-changed', listener);
    },
    downloadAction(action, id = '') {
        ipcRenderer.send('magneto:download-action', { action, id });
    },
};

if (isLocalSplash) {
    api.getConfig = () => ipcRenderer.invoke('magneto:get-config');
    api.saveConfig = (next) => ipcRenderer.invoke('magneto:save-config', next);
    api.saveMcpConfig = (next) => ipcRenderer.invoke('magneto:save-mcp-config', next);
    api.testMcpApi = () => ipcRenderer.invoke('magneto:test-mcp-api');
    api.checkHealth = (url) => ipcRenderer.invoke('magneto:check-health', url);
    api.startVm = (vmName) => ipcRenderer.invoke('magneto:start-vm', vmName);
    api.connectNow = () => ipcRenderer.invoke('magneto:connect-now');
}

contextBridge.exposeInMainWorld('magnetoDesktop', api);
