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

async function connectClient(t, deps) {
    const { Client } = require('@modelcontextprotocol/sdk/client/index.js');
    const { InMemoryTransport } = require('@modelcontextprotocol/sdk/inMemory.js');
    const { createMagnetoMcpServer } = require('./mcp');
    const server = createMagnetoMcpServer(deps);
    const client = new Client({ name: 'fixture', version: '1' });
    const [a, b] = InMemoryTransport.createLinkedPair();
    await server.connect(a);
    await client.connect(b);
    t.after(async () => {
        await client.close();
        await server.close();
    });
    return client;
}

void test('clients receive explicit safety hints for every Magneto tool', async (t) => {
    const client = await connectClient(t, { getConfig: () => ({}) });
    const { tools } = await client.listTools();
    const expected = new Map();
    function group(names, hints) {
        for (const name of names) expected.set('magneto_' + name, hints);
    }

    group(['status', 'list_transfers', 'list_files', 'search_files', 'list_rss', 'list_trash'], {
        readOnlyHint: true,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: false,
    });
    group(['add_transfer', 'retry_transfer', 'rescan_transfer', 'add_rss', 'check_rss', 'toggle_rss'], {
        readOnlyHint: false,
        destructiveHint: true,
        idempotentHint: false,
        openWorldHint: true,
    });
    group(['clear_finished_transfers', 'rename_file', 'move_files', 'delete_files', 'delete_rss', 'empty_trash'], {
        readOnlyHint: false,
        destructiveHint: true,
        idempotentHint: true,
        openWorldHint: false,
    });
    group(['create_folder', 'restore_trash'], {
        readOnlyHint: false,
        destructiveHint: false,
        idempotentHint: true,
        openWorldHint: false,
    });
    // A repeated call after cancellation can remove the transfer from history.
    group(['delete_transfer'], {
        readOnlyHint: false,
        destructiveHint: true,
        idempotentHint: false,
        openWorldHint: false,
    });
    // Both operations can send content hashes to the configured VirusTotal scanner.
    group(['extract_archive', 'share_file'], {
        readOnlyHint: false,
        destructiveHint: false,
        idempotentHint: false,
        openWorldHint: true,
    });

    for (const tool of tools) {
        assert.ok(expected.has(tool.name), tool.name);
        assert.deepEqual(tool.annotations, expected.get(tool.name), tool.name);
        expected.delete(tool.name);
    }
    assert.deepEqual([...expected.keys()], []);
});

void test('denied agent changes stop before contacting the server', async (t) => {
    const approvals = [];
    let attempted = false;
    const client = await connectClient(t, {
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
