const http = require('node:http');
const { createHmac, timingSafeEqual } = require('node:crypto');

function clientToken(cfg) {
    if (!cfg.apiToken) return '';
    return createHmac('sha256', cfg.apiToken)
        .update('magneto:local-mcp:' + cfg.serverUrl)
        .digest('hex');
}

function authenticated(req, cfg) {
    const token = clientToken(cfg);
    if (!token) return false;
    const actual = Buffer.from(req.headers.authorization || '');
    const expected = Buffer.from('Bearer ' + token);
    return actual.length === expected.length && timingSafeEqual(actual, expected);
}
const { McpServer } = require('@modelcontextprotocol/sdk/server/mcp.js');
const { StdioServerTransport } = require('@modelcontextprotocol/sdk/server/stdio.js');
const { StreamableHTTPServerTransport } = require('@modelcontextprotocol/sdk/server/streamableHttp.js');
const { z } = require('zod');

function textResult(data, isError = false) {
    const text = typeof data === 'string' ? data : JSON.stringify(data, null, 2);
    return {
        isError,
        content: [{ type: 'text', text }],
    };
}

async function callMagnetoApi({ getConfig, ensureServerReady, approveWrite }, method, endpoint, body) {
    const cfg = getConfig();
    if (!cfg.apiToken) {
        throw new Error(
            'Magneto API token is not configured in Magneto Desktop. Open Magneto → Settings → Generate API token, then click "Use for Desktop MCP" (or paste it in Magneto → AI Agents / MCP).',
        );
    }

    const server = new URL(cfg.serverUrl);
    if (
        server.protocol !== 'https:' &&
        !(server.protocol === 'http:' && ['127.0.0.1', 'localhost', '[::1]'].includes(server.hostname))
    ) {
        throw new Error('MCP requires HTTPS for remote servers.');
    }
    if (method !== 'GET' && !(await approveWrite?.(method, endpoint, body, server.origin))) {
        throw new Error('Magneto change was not authorized.');
    }

    if (ensureServerReady) {
        const ready = await ensureServerReady();
        if (!ready) {
            throw new Error(`Magneto server at ${cfg.serverUrl} is not reachable.`);
        }
    }

    const url = new URL(endpoint, cfg.serverUrl);
    const headers = {
        Accept: 'application/json',
        Authorization: `Bearer ${cfg.apiToken}`,
    };
    const init = { method, headers, redirect: 'error' };
    if (body !== undefined) {
        headers['Content-Type'] = 'application/json';
        init.body = JSON.stringify(body);
    }

    const res = await fetch(url, init);
    const raw = await res.text();
    let parsed = null;
    try {
        parsed = raw ? JSON.parse(raw) : null;
    } catch {
        parsed = null;
    }

    if (!res.ok) {
        const detail =
            parsed?.message ||
            (parsed?.errors ? JSON.stringify(parsed.errors) : null) ||
            raw.slice(0, 400) ||
            `HTTP ${res.status}`;
        throw new Error(`Magneto API ${method} ${endpoint} failed (${res.status}): ${detail}`);
    }

    return parsed ?? { ok: true };
}

function createMagnetoMcpServer(deps) {
    const server = new McpServer({
        name: 'magneto',
        version: '1.0.0',
    });

    const api = (method, endpoint, body) => callMagnetoApi(deps, method, endpoint, body);

    const wrap = (fn) => async (args) => {
        try {
            const data = await fn(args || {});
            return textResult(data, false);
        } catch (err) {
            return textResult(err instanceof Error ? err.message : String(err), true);
        }
    };

    // --- Status ---
    server.registerTool(
        'magneto_status',
        {
            description:
                'Get Magneto server health, vault disk usage/free space, ClamAV scanner engine, yt-dlp availability/version, active transfers count, and RSS feed count.',
            inputSchema: {},
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(() => api('GET', '/api/status')),
    );

    // --- Transfers ---
    server.registerTool(
        'magneto_list_transfers',
        {
            description:
                'List Magneto downloads/transfers (newest first), optionally filtered by status (e.g. downloading, completed, failed, quarantined).',
            inputSchema: {
                status: z
                    .string()
                    .optional()
                    .describe(
                        'Optional status filter: queued, fetching_metadata, downloading, scanning, extracting, completed, failed, cancelled, quarantined',
                    ),
            },
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(async ({ status }) => {
            const res = await api('GET', '/api/transfers');
            let transfers = Array.isArray(res.transfers) ? res.transfers : [];
            if (status) {
                const want = status.toLowerCase().trim();
                transfers = transfers.filter((t) => String(t.status || '').toLowerCase() === want);
            }
            return { count: transfers.length, transfers };
        }),
    );

    server.registerTool(
        'magneto_add_transfer',
        {
            description:
                'Queue one or more downloads in Magneto: magnet:? links, direct HTTP/HTTPS file URLs, or video/audio pages via yt-dlp (YouTube, Vimeo, Twitch, etc., auto-detected or forced with use_ytdlp).',
            inputSchema: {
                source: z
                    .string()
                    .min(1)
                    .describe('Magnet link, direct URL, or video/audio URL (newline-separated for multiple).'),
                target_dir: z
                    .string()
                    .optional()
                    .describe('Optional destination folder inside the Magneto vault (blank for root).'),
                use_ytdlp: z
                    .boolean()
                    .optional()
                    .describe('Force yt-dlp media extraction for non-auto-detected video/audio sites.'),
                media_format: z
                    .enum(['best', '1080p', '720p', 'audio'])
                    .optional()
                    .describe('Quality preset when downloading via yt-dlp: best (MP4), 1080p, 720p, or audio (MP3).'),
                auto_extract: z
                    .boolean()
                    .optional()
                    .describe('Automatically extract archives (.zip, .tar.*, .rar, .7z) after clean threat scan.'),
                delete_archive_after_extract: z
                    .boolean()
                    .optional()
                    .describe('Delete original archive file after successful extraction.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap((args) => api('POST', '/api/transfers', args)),
    );

    server.registerTool(
        'magneto_delete_transfer',
        {
            description:
                'Cancel an active transfer, or remove a finished/failed/quarantined transfer from history. Set delete_files=true to permanently delete the files (required for quarantined transfers).',
            inputSchema: {
                transfer_id: z.number().int().positive().describe('Numeric ID of the transfer.'),
                delete_files: z
                    .boolean()
                    .optional()
                    .describe('Also permanently delete downloaded/extracted files on disk.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: false },
        },
        wrap(({ transfer_id, delete_files }) => {
            const suffix = delete_files ? '?delete_files=1' : '';
            return api('DELETE', `/api/transfers/${transfer_id}${suffix}`);
        }),
    );

    server.registerTool(
        'magneto_retry_transfer',
        {
            description: 'Retry a failed, cancelled, or completed transfer.',
            inputSchema: {
                transfer_id: z.number().int().positive().describe('Numeric ID of the transfer to retry.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ transfer_id }) => api('POST', `/api/transfers/${transfer_id}/retry`, {})),
    );

    server.registerTool(
        'magneto_rescan_transfer',
        {
            description: 'Re-run the configured malware/threat scanner (e.g. ClamAV) on a transfer’s downloaded files.',
            inputSchema: {
                transfer_id: z.number().int().positive().describe('Numeric ID of the transfer to scan.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ transfer_id }) => api('POST', `/api/transfers/${transfer_id}/scan`, {})),
    );

    server.registerTool(
        'magneto_clear_finished_transfers',
        {
            description:
                'Remove all completed, failed, and cancelled transfers from transfer history (keeps vault files and quarantined items).',
            inputSchema: {},
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(() => api('POST', '/api/transfers/clear-completed', {})),
    );

    // --- Files & Vault ---
    server.registerTool(
        'magneto_list_files',
        {
            description: 'List files and folders inside the Magneto vault at a relative path (empty string for root).',
            inputSchema: {
                path: z.string().optional().describe('Relative folder path inside the vault (omit or "" for root).'),
                sort: z.enum(['name', 'size', 'date']).optional().describe('Sort column.'),
                dir: z.enum(['asc', 'desc']).optional().describe('Sort direction.'),
            },
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ path: relPath, sort, dir }) => {
            const params = new URLSearchParams();
            if (relPath) params.set('path', relPath);
            if (sort) params.set('sort', sort);
            if (dir) params.set('dir', dir);
            const qs = params.toString();
            return api('GET', `/api/files${qs ? `?${qs}` : ''}`);
        }),
    );

    server.registerTool(
        'magneto_search_files',
        {
            description: 'Recursively search for files and folders across the entire Magneto vault by name.',
            inputSchema: {
                query: z.string().min(1).describe('Case-insensitive substring to search for.'),
            },
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ query }) => api('GET', `/api/files?q=${encodeURIComponent(query)}`)),
    );

    server.registerTool(
        'magneto_create_folder',
        {
            description: 'Create a new folder inside the Magneto vault.',
            inputSchema: {
                name: z.string().min(1).describe('New folder name.'),
                parent: z.string().optional().describe('Optional relative parent folder path (omit for root).'),
            },
            annotations: { readOnlyHint: false, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ name, parent }) => api('POST', '/api/folders', { name, parent: parent || '' })),
    );

    server.registerTool(
        'magneto_rename_file',
        {
            description: 'Rename a file or folder inside the Magneto vault.',
            inputSchema: {
                path: z.string().min(1).describe('Relative path of the existing file or folder.'),
                name: z.string().min(1).describe('New basename (no path separators).'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ path: relPath, name }) => api('POST', '/api/files/rename', { path: relPath, name })),
    );

    server.registerTool(
        'magneto_move_files',
        {
            description: 'Move one or more files/folders into another folder in the Magneto vault.',
            inputSchema: {
                paths: z.array(z.string().min(1)).min(1).describe('Relative paths to move.'),
                destination: z.string().describe('Destination folder path inside the vault ("" for root).'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ paths, destination }) => api('POST', '/api/files/move', { paths, destination })),
    );

    server.registerTool(
        'magneto_extract_archive',
        {
            description:
                'Scan and extract an archive into a sibling folder in the vault. If VirusTotal is enabled, scans send file hashes to VirusTotal.',
            inputSchema: {
                path: z.string().min(1).describe('Relative path of the archive file in the vault.'),
                operation: z
                    .string()
                    .regex(/^[0-9a-f]{32}$/)
                    .optional()
                    .describe('Pass the operation returned for a queued extraction to check its result.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: false, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ path: relPath, operation }) => api('POST', '/api/files/extract', { path: relPath, operation })),
    );

    server.registerTool(
        'magneto_share_file',
        {
            description: 'Generate a temporary signed expiring download URL for a single file in the Magneto vault.',
            inputSchema: {
                path: z.string().min(1).describe('Relative path of the file in the vault.'),
                operation: z
                    .string()
                    .regex(/^[0-9a-f]{32}$/)
                    .optional()
                    .describe('Pass the operation returned for a queued share to check its result.'),
                hours: z.number().int().min(1).max(168).optional().describe('Expiration in hours (1-168, default 24).'),
            },
            annotations: { readOnlyHint: false, destructiveHint: false, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ path: relPath, hours, operation }) =>
            api('POST', '/api/files/share', { path: relPath, hours: hours || 24, operation }),
        ),
    );

    server.registerTool(
        'magneto_delete_files',
        {
            description: 'Move files or folders to Trash when enabled, otherwise delete them permanently.',
            inputSchema: {
                paths: z.array(z.string().min(1)).min(1).describe('Relative paths to delete.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ paths }) => api('DELETE', '/api/files', { paths })),
    );

    // --- RSS Automation ---
    server.registerTool(
        'magneto_list_rss',
        {
            description: 'List all configured RSS/Atom automation feeds.',
            inputSchema: {},
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(() => api('GET', '/api/rss')),
    );

    server.registerTool(
        'magneto_add_rss',
        {
            description:
                'Add a new RSS/Atom automation feed (polled every 10 minutes automatically) with optional put.io-style keyword filters ("," = OR, "&" = AND).',
            inputSchema: {
                name: z.string().min(1).describe('Display name for the feed.'),
                url: z.url().describe('HTTP(S) URL of the RSS 2.0 or Atom feed.'),
                target_dir: z.string().optional().describe('Destination folder inside the vault.'),
                only_new: z
                    .boolean()
                    .optional()
                    .describe('If true, mark current feed items as seen and only transfer future items.'),
                prune_oldest_on_low_space: z
                    .boolean()
                    .optional()
                    .describe('If true, permanently delete oldest files in target_dir when disk space is low.'),
                include_keywords: z
                    .string()
                    .optional()
                    .describe('Case-insensitive include rule: "," for OR, "&" for AND (e.g. "720p&ubuntu,debian").'),
                exclude_keywords: z
                    .string()
                    .optional()
                    .describe('Case-insensitive exclude rule: "," for OR, "&" for AND (e.g. "cam,sample").'),
                auto_extract: z.boolean().optional().describe('Auto-extract downloaded archives (default true).'),
                delete_archive_after_extract: z.boolean().optional(),
                use_ytdlp: z.boolean().optional().describe('Force yt-dlp for items in this feed.'),
                media_format: z.enum(['best', '1080p', '720p', 'audio']).optional(),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap((args) => api('POST', '/api/rss', args)),
    );

    server.registerTool(
        'magneto_check_rss',
        {
            description: 'Immediately poll an RSS automation feed and queue any new matching items.',
            inputSchema: {
                feed_id: z.number().int().positive().describe('Numeric ID of the RSS feed.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ feed_id }) => api('POST', `/api/rss/${feed_id}/check`, {})),
    );

    server.registerTool(
        'magneto_toggle_rss',
        {
            description: 'Pause or resume an RSS automation feed.',
            inputSchema: {
                feed_id: z.number().int().positive().describe('Numeric ID of the RSS feed.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
        },
        wrap(({ feed_id }) => api('POST', `/api/rss/${feed_id}/toggle`, {})),
    );

    server.registerTool(
        'magneto_delete_rss',
        {
            description: 'Delete an RSS automation feed.',
            inputSchema: {
                feed_id: z.number().int().positive().describe('Numeric ID of the RSS feed.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ feed_id }) => api('DELETE', `/api/rss/${feed_id}`)),
    );

    // --- Trash ---
    server.registerTool(
        'magneto_list_trash',
        {
            description: 'List files and folders currently in Magneto Trash (kept for 14 days before permanent purge).',
            inputSchema: {},
            annotations: { readOnlyHint: true, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(() => api('GET', '/api/trash')),
    );

    server.registerTool(
        'magneto_restore_trash',
        {
            description: 'Restore a deleted file or folder from Magneto Trash back to the vault.',
            inputSchema: {
                item_id: z.number().int().positive().describe('Numeric ID of the trash item.'),
            },
            annotations: { readOnlyHint: false, destructiveHint: false, idempotentHint: true, openWorldHint: false },
        },
        wrap(({ item_id }) => api('POST', `/api/trash/${item_id}/restore`, {})),
    );

    server.registerTool(
        'magneto_empty_trash',
        {
            description: 'Permanently delete all items currently in Magneto Trash.',
            inputSchema: {},
            annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: true, openWorldHint: false },
        },
        wrap(() => api('POST', '/api/trash/empty', {})),
    );

    return server;
}

function readJsonBody(req, maxBytes = 2 * 1024 * 1024) {
    return new Promise((resolve, reject) => {
        const chunks = [];
        let total = 0;
        req.on('data', (chunk) => {
            total += chunk.length;
            if (total > maxBytes) {
                reject(new Error('Request body too large'));
                req.destroy();
                return;
            }
            chunks.push(chunk);
        });
        req.on('end', () => {
            if (chunks.length === 0) {
                resolve(undefined);
                return;
            }
            try {
                resolve(JSON.parse(Buffer.concat(chunks).toString('utf8')));
            } catch (err) {
                reject(err);
            }
        });
        req.on('error', reject);
    });
}

function isAllowedLocalHost(hostHeader) {
    return /^(?:127\.0\.0\.1|localhost|\[::1\])(?::[0-9]+)?$/i.test(hostHeader || '');
}

function startHttpMcpServer({ port, getConfig, ensureServerReady, approveWrite }) {
    return new Promise((resolve, reject) => {
        const httpServer = http.createServer(async (req, res) => {
            if (!isAllowedLocalHost(req.headers.host)) {
                res.writeHead(403, { 'Content-Type': 'application/json' });
                res.end(JSON.stringify({ error: 'Forbidden host header' }));
                return;
            }

            const origin = req.headers.origin;
            if (origin !== undefined && origin !== `http://${req.headers.host}`) {
                res.writeHead(403).end();
                return;
            }
            const url = URL.parse(req.url || '/', `http://127.0.0.1:${port}`);
            if (!url) {
                res.writeHead(400).end();
                return;
            }

            if (req.method === 'GET' && url.pathname === '/health') {
                res.writeHead(200, { 'Content-Type': 'application/json' });
                res.end(
                    JSON.stringify({
                        ok: true,
                        server: 'magneto-mcp',
                        endpoint: `http://127.0.0.1:${port}/mcp`,
                    }),
                );
                return;
            }

            if (url.pathname !== '/mcp') {
                res.writeHead(404, { 'Content-Type': 'application/json' });
                res.end(JSON.stringify({ error: 'Not found; MCP endpoint is /mcp' }));
                return;
            }

            const cfg = { ...getConfig() };
            if (!authenticated(req, cfg)) {
                res.writeHead(401, { 'WWW-Authenticate': 'Bearer' }).end();
                return;
            }
            if (req.method !== 'POST') {
                res.writeHead(405, { 'Content-Type': 'application/json', Allow: 'POST' });
                res.end(
                    JSON.stringify({
                        jsonrpc: '2.0',
                        error: { code: -32000, message: 'Method not allowed. Use POST /mcp.' },
                        id: null,
                    }),
                );
                return;
            }

            try {
                const parsedBody = await readJsonBody(req);
                const mcpServer = createMagnetoMcpServer({
                    getConfig: () => cfg,
                    ensureServerReady,
                    approveWrite,
                });
                const transport = new StreamableHTTPServerTransport({
                    sessionIdGenerator: undefined,
                });

                res.on('close', () => {
                    void transport.close();
                    void mcpServer.close();
                });

                await mcpServer.connect(transport);
                await transport.handleRequest(req, res, parsedBody);
            } catch (err) {
                if (!res.headersSent) {
                    res.writeHead(500, { 'Content-Type': 'application/json' });
                    res.end(
                        JSON.stringify({
                            jsonrpc: '2.0',
                            error: {
                                code: -32603,
                                message: err instanceof Error ? err.message : 'Internal error',
                            },
                            id: null,
                        }),
                    );
                }
            }
        });

        httpServer.once('error', reject);
        httpServer.listen(port, '127.0.0.1', () => {
            port = httpServer.address().port;
            httpServer.removeListener('error', reject);
            resolve({
                port,
                url: `http://127.0.0.1:${port}/mcp`,
                close: () =>
                    new Promise((done) => {
                        httpServer.close(() => done());
                    }),
            });
        });
    });
}

async function runStdioMcpServer({ getConfig, ensureServerReady, approveWrite }) {
    const mcpServer = createMagnetoMcpServer({ getConfig, ensureServerReady, approveWrite });
    const transport = new StdioServerTransport();
    await mcpServer.connect(transport);
}

module.exports = {
    clientToken,
    createMagnetoMcpServer,
    startHttpMcpServer,
    runStdioMcpServer,
};
