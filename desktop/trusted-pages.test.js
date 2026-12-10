const assert = require('node:assert/strict');
const path = require('node:path');
const test = require('node:test');
const { pathToFileURL } = require('node:url');
const { isServerPage, isSplashPage, serverDestination } = require('./trusted-pages');

void test('navigation stays on the configured HTTP origin', () => {
    const origin = 'https://magneto.test';
    assert.ok(isServerPage(origin + '/files', origin));
    for (const url of ['https://magneto.test.invalid', 'http://magneto.test', 'https://magneto.test:8443', 'invalid']) {
        assert.equal(isServerPage(url, origin), false);
    }
    assert.equal(serverDestination('/files?path=music', origin), origin + '/files?path=music');
    assert.equal(serverDestination('//elsewhere.test', origin), origin + '/transfers');
});

void test('only the bundled splash page can access local settings', () => {
    const splash = pathToFileURL(path.join(__dirname, 'offline.html'));
    assert.ok(isSplashPage(splash + '?mode=mcp'));
    assert.equal(isSplashPage(new URL('other.html', splash).href), false);
    assert.equal(isSplashPage('https://magneto.test/offline.html'), false);
});
