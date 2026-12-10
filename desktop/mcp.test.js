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
