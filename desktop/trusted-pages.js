const path = require('node:path');
const { pathToFileURL } = require('node:url');

const splashUrl = pathToFileURL(path.join(__dirname, 'offline.html')).href;

function isServerPage(raw, serverOrigin) {
    const url = URL.parse(raw);
    return Boolean(url && ['http:', 'https:'].includes(url.protocol) && url.origin === serverOrigin);
}

function isSplashPage(raw) {
    const url = URL.parse(raw);
    if (!url) return false;
    url.search = '';
    url.hash = '';
    return url.href === splashUrl;
}

function serverDestination(route, serverOrigin) {
    const url = URL.parse(route, serverOrigin);
    return url && isServerPage(url.href, serverOrigin) ? url.href : new URL('/transfers', serverOrigin).href;
}

module.exports = { isServerPage, isSplashPage, serverDestination };
