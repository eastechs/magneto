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
    openServerSettings() {
        ipcRenderer.send('magneto:open-server-settings');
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
};

if (isLocalSplash) {
    api.getConfig = () => ipcRenderer.invoke('magneto:get-config');
    api.saveConfig = (next) => ipcRenderer.invoke('magneto:save-config', next);
    api.checkHealth = (url) => ipcRenderer.invoke('magneto:check-health', url);
    api.startVm = (vmName) => ipcRenderer.invoke('magneto:start-vm', vmName);
    api.connectNow = () => ipcRenderer.invoke('magneto:connect-now');
}

contextBridge.exposeInMainWorld('magnetoDesktop', api);
