# Magneto changelog

## v0.6.0 · December 18, 2026

- Desktop now runs Electron 45.8.2 and uses asynchronous OS encryption for saved API tokens. Existing encrypted tokens remain readable.
- All 23 MCP tools describe whether they are read-only, can be destructive, are safe to repeat, and interact with external services. Desktop still asks for approval before changes.
- The server updates Laravel for Go to 0.4.0 and the torrent engine to 1.66.2. Dependency updates address advisories in networking, compression and Desktop components.
- The release workflow checks both npm lockfiles, including Electron, and scans the Go application before publishing Linux bundles.

### Upgrading from v0.5.0

Back up the database, vault and application key together. Keep the existing `.env` and follow the [server deployment instructions](README.md#deploying-to-a-cloud-vm-ubuntu--debian). This release adds no database migrations.

Rebuild Desktop separately to pick up the new runtime. The macOS build requires macOS 13 or later on Apple silicon. For source builds, use Go 1.27.5 or later and Node.js 26 LTS.
