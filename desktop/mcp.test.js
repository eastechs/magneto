const assert = require('node:assert/strict');
const test = require('node:test');
const { startHttpMcpServer } = require('./mcp');

void test('local MCP health accepts local clients and rejects an unrelated browser origin', async (t) => {
    const server = await startHttpMcpServer({ port: 0, getConfig: () => ({}) });
    t.after(() => server.close());
    const url = new URL('/health', server.url);
    const health = await fetch(url);
    assert.equal(health.status, 200);
    assert.equal((await health.json()).endpoint, server.url);
    const forbidden = await fetch(url, { headers: { Origin: 'https://unrelated.example' } });
    assert.equal(forbidden.status, 403);
});

void test('HTTP MCP requires a distinct credential bound to the current API token and origin', async (t) => {
    const { clientToken } = require('./mcp');
    const cfg = { apiToken: 'mg_fixture', serverUrl: 'https://magneto.test' };
    const server = await startHttpMcpServer({ port: 0, getConfig: () => cfg });
    t.after(() => server.close());
    const call = (token) => fetch(server.url, { method: 'POST', headers: { Authorization: 'Bearer ' + token } });
    const token = clientToken(cfg);
    for (const invalid of ['', cfg.apiToken, 'wrong']) assert.equal((await call(invalid)).status, 401);
    assert.equal((await fetch(server.url, { headers: { Authorization: 'Bearer ' + token } })).status, 405);
    cfg.apiToken = 'mg_rotated';
    assert.equal((await call(token)).status, 401);
    cfg.apiToken = '';
    assert.equal((await call('')).status, 401);
});

void test('denied agent changes stop before contacting the server', async (t) => {
    const { Client } = require('@modelcontextprotocol/sdk/client/index.js');
    const { InMemoryTransport } = require('@modelcontextprotocol/sdk/inMemory.js');
    const { createMagnetoMcpServer } = require('./mcp');
    const approvals = [];
    let attempted = false;
    const server = createMagnetoMcpServer({
        getConfig: () => ({ apiToken: 'mg_fixture', serverUrl: 'https://magneto.test' }),
        ensureServerReady: () => {
            attempted = true;
            return false;
        },
        approveWrite: (...args) => {
            approvals.push(args);
            return false;
        },
    });
    const client = new Client({ name: 'fixture', version: '1' });
    const [a, b] = InMemoryTransport.createLinkedPair();
    await server.connect(a);
    await client.connect(b);
    t.after(async () => {
        await client.close();
        await server.close();
    });
    for (const [name, args] of [
        ['magneto_delete_files', { paths: ['private.txt'] }],
        ['magneto_share_file', { path: 'private.txt' }],
        ['magneto_empty_trash', {}],
    ]) {
        const result = await client.callTool({ name, arguments: args });
        assert.equal(result.isError, true);
        assert.match(result.content[0].text, /not authorized/);
    }
    assert.equal(attempted, false);
    assert.deepEqual(
        approvals.map((entry) => entry[1]),
        ['/api/files', '/api/files/share', '/api/trash/empty'],
    );
});
