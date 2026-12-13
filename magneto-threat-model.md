# Magneto threat model

## Executive summary

Protect first-run registration before publishing a VM. Once the owner exists, the main risks in both deployment modes come from material the owner asks Magneto to fetch. A source can influence where the server connects, how much storage it consumes and which files reach the vault. Prioritize outbound network restrictions and disk budgets, then decide whether unscanned files may be extracted or shared. Enabling desktop MCP adds a separate route to the owner's API privileges.

## Remediation on dev · 2026-12-12

The original assessment below describes `ac0ac2a`. The working tree adds these controls. See [Security and upgrades](README.md#security-and-upgrades) before rollout.

| Risk | Change | Remaining deployment responsibility |
| --- | --- | --- |
| TM-001 | Short-lived setup code, one owner slot for CLI and web, loopback VM template and trusted proxy list | Keep the key private and check existing bind addresses. |
| TM-002 | Public destination checks on HTTP sockets and redirects, torrent filtering, initial media DNS checks and systemd worker restrictions | Verify firewall enforcement, especially for native subprocesses and non-systemd VMs. |
| TM-003 | Reserve checks while writing, torrent size checks and feed-specific file version records for pruning | Isolate the vault with a quota and monitor free space. |
| TM-004 | Clean scan required by default for extraction and sharing, staged extraction and conservative partial results | Enable scanning and treat raw owner downloads as untrusted. |
| TM-005 | Opt-in authenticated HTTP MCP, separate client token, OS-backed token storage and interactive approval for changes | Trust clients with read access and protect client configuration. |
| TM-006 | Expiring, revocable grants bound to opened file versions and quarantine history | Reissue legacy links and scrub proxy query logs. |
| TM-007 | HTTPS callbacks without redirects, generic errors and transfer IDs by default | Protect webhook secrets and decide whether hash lookups are acceptable. |
| TM-008 | Pinned actions, attested release bundles, verified tag deployment and root-owned installed code | Restrict release tags and verify attestations in the release environment. |

## Scope and assumptions

Reviewed `dev` at `ac0ac2a` on 2026-12-12. These are design risks based on source and the local route inventory. No live deployment was assessed.

- **Confirmed baseline.** One trusted owner, occasional signed links, both public HTTPS behind a reverse proxy and private VM access. A link recipient should receive only the intended file. Additional CLI-created accounts are outside this trust model.
- **Defaults.** The VM template uses SQLite, database sessions and queues, a 512 MiB free-space threshold, automatic extraction and the `noop` scanner. Treat subscribed RSS feeds, pruning, real scanners, webhooks and desktop MCP as conditional. See `deploy/env.vm.example`, `services/services.go` and `desktop/main.js`.
- **In scope.** The Go service, React client, vault, worker, scheduler, Electron client, deployment and artifact handoff described below. Assume private filenames, sources and content. No regulated data classification assumed.
- **Excluded.** Internal security of external providers, operating systems, proxy software and dependencies, independent tenant isolation, and compromise of the operator's root account. Development servers, `docs/`, fixtures and example listeners are outside production scope.

**Open questions that change priority**

- Can anyone except the operator reach setup or connect directly to the backend? If yes, treat first registration as urgent.
- Can the VM reach sensitive internal services, and do downloads share capacity with the database? Enforced isolation reduces TM-002 and TM-003 respectively.
- Are unscanned downloads acceptable, and can other local users or unattended agents access the desktop? These determine the release policy and MCP priority.

## System model

### Primary components

- **Runtime.** `main.go` starts Laravel for Go v0.2.0 (`go.mod`). `bootstrap/app.go` wires web, API, channel and health routes, session auth, Inertia, SQLite/PostgreSQL, services and jobs. `resources/js/pages/` contains the React UI. `services/services.go` constructs one vault, downloader, scanner, feed client and webhook client.
- **Background work.** `jobs/process_transfer.go` loads work by transfer ID with one try and a 24-hour timeout. `actions/transfers.go` coordinates downloads, scanning, extraction and notification. `commands/schedule.go` schedules feed checks every ten minutes and expiry cleanup hourly. `deploy/magneto-worker.service` runs three worker slots. `deploy/start-agentos.sh` uses supervised processes instead of systemd.
- **Desktop.** `desktop/main.js` hosts the server UI, handles OS file and magnet events and can start a local VM. `desktop/preload.js` bridges selected actions. `desktop/mcp.js` translates tool calls to REST requests.
- **Build and deployment.** `.github/workflows/release.yml` builds Linux amd64 and arm64 bundles with Go and npm, runs vet and tests, then publishes checksums and artifacts on version tags. `deploy/deploy-vm.sh` separately builds locally and transfers files by SSH. `desktop/package.json` defines separate Electron packaging. Development processes in `package.json` and tests in `tests/feature/` are supporting evidence only.

### Data flows and trust boundaries

- **B1 · Browser or recipient → proxy → Go.** HTTPS at the public edge, HTTP on the assumed protected backend or localhost forward. The template binds all interfaces. Loopback and private proxy ranges are trusted. Session cookies and CSRF checks protect web mutations. Login limits failures by email and IP to five per minute. Signed GETs check expiry, path and quarantine generation. See `bootstrap/app.go`, `handlers/sessions/sessions.go`, `routes/web.go` and installed v0.2.0 `docs/middleware.md`.
- **B2 · OS or agent → Electron → API.** Local files, magnet links and IPC cross into the desktop. The renderer uses sandboxing, isolated context and sender checks. MCP uses stdio or optional loopback HTTP with Host, supplied Origin and 2 MiB JSON checks. The desktop adds the bearer token over the configured HTTP(S) connection. The API compares its SHA-256 digest. See `desktop/main.js`, `desktop/mcp.js` and `handlers/apitokens/apitokens.go`.
- **B3 · Web and scheduler → database and queue → worker.** Typed inputs become transfer rows and job IDs. Feed GUID deduplication and transactions protect scheduling. The VM uses local file permissions for SQLite and shares the `magneto` identity across services. Remote PostgreSQL transport protection depends on deployment. See `actions/rss.go`, `jobs/process_transfer.go` and `deploy/`.
- **B4 · Fetchers ↔ external sources.** Owner URLs, HTTP(S) redirects, RSS/Atom XML, torrent metadata, tracker and peer traffic influence requests and file bytes. Feed reads have a 30-second timeout and 10 MiB cap. Direct downloads check schemes and limit redirects. Peers are untrusted even with uploads disabled. Media URLs go to yt-dlp via argument arrays. See `rss/rss.go`, `downloader/downloader.go` and `downloader/ytdlp.go`.
- **B5 · Web and worker → vault → readers.** Filesystem writes, archive members, trash, quarantine and ZIP streams cross a shared root. Path normalization, reserved names, symlink checks, extraction limits and pending-quarantine checks constrain access. The root is separate from framework storage by default. See `vault/vault.go`, `handlers/vaultaccess/vaultaccess.go` and `actions/quarantine.go`.
- **B6 · Service → scanners, webhook and logs.** ClamAV receives bytes over Unix socket or TCP. VirusTotal receives SHA-256 hashes over HTTPS. HTTP(S) webhook JSON includes names, paths and errors with optional HMAC. Poll failures reach the database and console. See `scanner/`, `actions/webhook.go`, `actions/rss.go` and `commands/poll_rss.go`.
- **B7 · Maintainer → build → VM.** Developer-controlled source, dependencies, binaries, assets and setup scripts cross GitHub release or SSH boundaries. The publish job alone receives repository write permission. VM setup installs services and generates the application key. See `.github/workflows/release.yml` and `deploy/setup-vm.sh`.

#### Diagram

```mermaid
flowchart TD
  User["Owner or link holder"] -->|Web| Edge["Proxy or local forward"]
  Agent["Local agent"] -->|MCP| Desktop["Electron"]
  Desktop -->|API| Edge
  Edge --> VM["Go web service"]
  Timer["Scheduler"] --> DB["Database and queue"]
  VM --> DB
  DB --> Worker["Worker"]
  Timer -->|Feeds| Sources["Remote sources and peers"]
  Sources -->|Content| Worker
  VM --> Vault["Vault and quarantine"]
  Worker --> Vault
  Worker -->|Data| External["Scanners and webhooks"]
  Build["Release or local build"] -->|Install| VM
```

## Assets and security objectives

| Asset | Why it matters | Security objective (C/I/A) |
| --- | --- | --- |
| Owner identity, sessions, API token, application key | Control of settings, automation, signing and vault access | C, I |
| Vault, trash, quarantine records and links | Prevent disclosure, unintended deletion and release of held files | C, I, A |
| Transfer records, feeds, webhook URLs and logs | Can reveal interests, private locations and access credentials | C, I |
| Worker slots, storage, bandwidth and database | Exhaustion can stop downloads and owner recovery | A, I |
| VM network position, scanner credentials and build artifacts | Protect adjacent services and software installed with privileges | C, I, A |

## Attacker model

### Capabilities

An internet visitor can reach published routes. A recipient can reuse or forward a valid link. A publisher can control responses to selected downloads or subscribed feeds. Peers supply network data during torrent activity. Local programs can contact enabled loopback services. A compromised build input is a separate, lower-likelihood scenario.

### Non-capabilities

An anonymous visitor has no assumed owner session, API key, arbitrary job submission, VM shell or ability to forge signatures. A publisher cannot automatically read fetched responses. Private forwarding does not imply public reachability. Operators choose destinations, credentials, pruning and integrations. Developers control release inputs. A parser receiving hostile data alone does not establish code execution.

## Entry points and attack surfaces

| Surface | How reached | Trust boundary | Notes | Evidence (repo path / symbol) |
| --- | --- | --- | --- | --- |
| Public HTTP | Home, login, setup, health, API version, fallbacks | B1 | First account closes registration. Fallback routes return 404. | `routes/web.go`, `routes/api.go`, `bootstrap/app.go` |
| Signed files and framework mounts | Shared download, public and private storage | B1, B5 | Keep vault outside public disk. Local private disk uses temporary signatures. | `handlers/fileshares/fileshares.go`, `go.mod` and installed `docs/filesystem.md` |
| Account and channel actions | Logout, profile, theme, preferences, password, devices, token, broadcast auth | B1, B2 | Current password required for password and device changes. Example channel is private. | `handlers/passwords/passwords.go`, `routes/channels.go`, `routes/web.go` |
| Transfer UI and API | Status, summary, upload, inspection, batch links, retry, scan, deletion and cleanup | B1–B5 | Upload limits of 512 MiB for transfers and 32 MiB for web torrent inspection. Bookmarklet opens the transfer UI. | `routes/web.go`, `routes/api.go`, `resources/js/pages/Settings/Index.tsx` |
| Vault operations | Browse, search, folders, move, rename, extract, share, download, preview, ZIP, trash and restore | B1, B2, B5 | API can issue shares. Direct preview, download and ZIP routes are web-only. SVG preview uses sandbox CSP. | `routes/api.go`, `handlers/filepreviews/filepreviews.go`, `handlers/filebundles/filebundles.go` |
| Feed and download engines | Feed CRUD, check, pause, scheduler, HTTP, media, torrent peers and DHT | B3–B5 | Checks can run in web or scheduler. Torrent listener defaults to 42069 with ephemeral fallback. | `handlers/rssfeedchecks/rssfeedchecks.go`, `commands/poll_rss.go`, `downloader/downloader.go` |
| Integrations and errors | Scans, completion and test callbacks, console and saved errors | B4, B6 | External destinations see different subsets of file data. | `scanner/`, `actions/webhook.go`, `commands/poll_rss.go` |
| Desktop | Launch arguments, open-file, open-url, download actions, config, VM helper, stdio, HTTP health and MCP | B2 | Local HTTP defaults off. Desktop token setup can enable it. | `desktop/main.js`, `desktop/mcp.js` |
| Administration and delivery | CLI account creation, queue work, feed polling, trash purge, migration, builds and installation | B3, B5, B7 | Additional accounts share the vault. Scheduled purge deletes expired items. | `commands/`, `services/services.go`, `deploy/`, `.github/workflows/release.yml` |

## Top abuse paths

1. **TM-001 · Claim ownership (B1, B3).** A fresh VM becomes reachable before provisioning → an unintended visitor registers first → the operator loses control of setup.
2. **TM-002 · Reach internal services (B3, B4).** An approved source redirects a fetch or a subscribed feed supplies a new destination → the service connects from its own network → a private endpoint receives an unintended request. Disclosure also requires a way to observe results.
3. **TM-003 · Exhaust capacity (B3, B4, B5).** Remote content consumes more space than anticipated → concurrent writes or extraction consume the reserve → jobs and database writes stall. Optional feed pruning can delete older files.
4. **TM-004 · Distribute unverified content (B4, B5, B6).** A publisher supplies an archive → scanning is skipped or a manual extraction runs → the owner shares an unchecked file that a recipient trusts and opens.
5. **TM-005 · Misuse delegated authority (B2, B5).** An untrusted local program reaches enabled HTTP MCP → the desktop acts with its saved API token → private files are shared or deleted.
6. **TM-006 · Disclose a file beyond intent (B1, B5).** A recipient forwards a valid URL or retains it while the owner replaces the file at its path → the server accepts a still-current signature and generation → an unintended reader obtains the file.
7. **TM-007 · Expose metadata (B3, B6).** A transfer fails → a configured webhook or retained log contains sensitive details → a recipient outside the vault learns private names or source information.
8. **TM-008 · Compromise installation (B7, B3).** A compromised build input alters a bundle → the operator installs it → modified code runs with service access to vault and database.

## Threat model table

**High priority** covers public enrollment while setup is open (TM-001), outbound access to sensitive services (TM-002), shared storage exhaustion (TM-003), unchecked content reaching readers (TM-004) and delegated access when MCP is enabled (TM-005).

**Medium priority** covers signed link reuse (TM-006), metadata disclosure (TM-007) and build integrity (TM-008). Ratings assume the prerequisites in each row. Detection ideas are proposed controls.

| Threat ID | Threat source | Prerequisites | Threat action | Impact | Impacted assets | Existing controls (evidence) | Gaps | Recommended mitigations | Detection ideas | Likelihood | Impact severity | Priority |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| TM-001 | Unintended visitor | Empty user table and reachable setup | Claim first account | Unauthorized ownership | Identity, vault, automation | User count and unique owner slot in `handlers/registrations/registrations.go` and `database/migrations/2026_12_10_000001_add_registration_owner_to_users.go` | Uniqueness cannot identify the operator | Provision privately before exposure. Restrict setup to a local administrator or single-use bootstrap secret. Restrict backend access to the proxy. | Alert on first account creation and unexpected setup traffic | Medium during public setup, low on isolated VM | High because ownership grants persistent control | high |
| TM-002 | Source or feed publisher | Selected URL or subscribed feed and sensitive network reachability | Direct a server-side fetch to an unintended destination | Private service interaction, possible data exposure | VM network, internal services | HTTP(S) validation and redirect bounds in `downloader/downloader.go`, feed limits in `rss/rss.go` | Scheme checks do not constrain resolved destinations across clients | Restrict web, scheduler and worker egress. Reject unapproved private and metadata destinations at connection time and on redirects. Isolate media tools and peer traffic. | Count denied destinations by process and address class without logging full URLs | Medium because sources influence follow-up requests | High where internal services trust VM traffic | high |
| TM-003 | Remote publisher or peer | Accepted large transfer, concurrent work or expansion | Consume disk or trigger optional pruning | Outage or irreversible deletion | Vault, database, queue | Preflight in `actions/transfers.go`, 50 GiB and 100,000-entry extraction caps in `vault/vault.go` | Per-archive ceilings do not reserve aggregate space. Pruning considers the target directory. | Give vault its own quota. Reserve space across jobs and enforce during writes. Limit pruning to feed-owned items in dedicated folders. | Alert on free bytes, inodes, queue age and prune events | Medium because sizes can change during transfer | High if the database shares storage or pruning deletes unrelated content | high |
| TM-004 | Untrusted publisher | User opens or redistributes unverified output | Pass harmful content to a reader | Possible endpoint harm | Downloaded files, client safety | Failed scans stop automatic extraction. Detections trigger quarantine. Release requires clean results in `actions/transfers.go` and `actions/quarantine.go`. | `scanner/scanner.go` defaults to skipped. `scanner/clamav.go` skips files over 25 MiB. `handlers/fileextractions/fileextractions.go` checks pending holds without scanning output. | Keep files staged until policy permits release. Route manual extraction through the same scan policy. Require explicit acceptance for unchecked output. | Track skipped bytes and shares issued before clean results | Medium because default scanning skips and opening requires user action | High if a trusted download harms a recipient | high |
| TM-005 | Local process or overprivileged agent | HTTP MCP enabled with valid token, or an authorized agent acting outside intent | Invoke share or destructive tools | Disclosure or deletion | Vault, trash, API authority | Loopback, Host and Origin checks in `desktop/mcp.js`, token revocation in `handlers/apitokens/apitokens.go` | No distinct HTTP client credential. File mode 0600 on config creation does not scope token powers. | Prefer stdio for one client. Authenticate HTTP clients, scope tokens, protect stored tokens with OS credentials and confirm destructive actions. | Audit caller, tool, outcome and unusual share volume | Medium on shared desktops, absent for disabled transports | High because the API can issue links and empty trash | high |
| TM-006 | Link holder or log reader | Unexpired link, reachable service and forwarding or ordinary path reuse | Use a valid capability beyond owner intent | Unintended file access | File contents, share metadata | 1–168 hour expiry, no-store and quarantine generation in `handlers/fileshares/fileshares.go` and `actions/quarantine.go` | Generation follows quarantine history. Ordinary replacement is not bound to immutable file identity. | Issue revocable grants tied to file versions. Invalidate on replacement and redact signed queries at the proxy. | Record grant IDs and unusual reuse without signatures | Low with occasional short shares | High for private replacement content | medium |
| TM-007 | Integration or log reader | Configured callback, scanner or log access | Retain or intercept sensitive metadata | Privacy loss | Names, source details, hashes, errors | Optional HMAC in `actions/webhook.go`, HTTPS hash lookup in `scanner/virustotal.go` | HMAC provides no confidentiality. Raw error strings may include sensitive context. | Require HTTPS for remote callbacks, prefer local scanner sockets, redact errors and minimize payload fields. | Track callback failures and destination changes without payloads | Low with integrations off and restricted logs | Medium because metadata can reveal private activity | medium |
| TM-008 | Compromised dependency or release principal | Control over trusted build input | Alter distributed software | Service compromise | Artifacts, application key, data | npm ci, Go vet, tests, scoped publishing and checksums in `.github/workflows/release.yml` | Same-channel checksums cannot independently attest provenance | Pin actions to reviewed commits, restrict release tags and verify attestations before install. | Alert on unexpected tag creators or provenance mismatches | Low because developer or build trust must fail | High because installations inherit access | medium |

## Criticality calibration

Rankings combine likelihood with consequence after existing controls. The critical examples illustrate when to escalate. Neither was observed.

| Level | Meaning for Magneto | Examples |
| --- | --- | --- |
| Critical | Immediate, credible loss of the entire instance or release channel | Confirmed public takeover in progress, verified malicious release installed across VMs |
| High | Plausible owner-level loss, serious endpoint harm or sustained outage | Public first-run ownership claim, downloads exhausting a shared database volume |
| Medium | Narrow exposure or serious impact requiring uncommon access | Forwarded share revealing private content, callback leaking a private filename |
| Low | Limited harm with little additional access | Public framework version disclosure, isolated health status observation |

**Deployment adjustments.** Close TM-001 after verifying the owner and registration lock. Private ingress also limits link reach but leaves outbound content risks intact. Lower TM-002 if egress isolation is verified and TM-003 if storage and retention are isolated. RSS increases unattended activity. TM-005 applies only to enabled delegation. A scanner reduces TM-004 only to the extent that its coverage and release policy match the files in use.

**Control references.** The proposed network restrictions follow [OWASP guidance on server-side requests](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html). Storage budgets include expanded content per [OWASP file upload guidance](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html). The [MCP transport specification](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) recommends authenticating local HTTP connections alongside origin checks.

## Focus paths for security review

| Path | Why it matters | Related Threat IDs |
| --- | --- | --- |
| `deploy/env.vm.example` | Compare bind address, volume layout and scanner defaults with deployed settings. | TM-001, TM-003, TM-004 |
| `bootstrap/app.go` | Verify proxy trust matches the actual path to the backend. | TM-001, TM-006 |
| `handlers/registrations/registrations.go` | Confirm only the operator can reach initial enrollment. | TM-001 |
| `actions/rss.go` | Check how publisher-controlled links become future work. | TM-002, TM-003, TM-007 |
| `downloader/` | Review outbound policy and byte budgets across HTTP, torrent and media tools. | TM-002, TM-003 |
| `actions/transfers.go` | Check scan outcomes and space checks before every publication step. | TM-003, TM-004 |
| `vault/vault.go` | Verify aggregate extraction budgets and pruning scope. | TM-003, TM-004 |
| `scanner/` | Review skipped, unknown and mixed verdicts and data sent outside the VM. | TM-004, TM-007 |
| `handlers/fileextractions/fileextractions.go` | Compare manual extraction with automatic quarantine enforcement. | TM-004 |
| `desktop/mcp.js` | Confirm each caller has authority for the requested operation. | TM-005 |
| `desktop/main.js` | Check token persistence, IPC senders and configured origin changes. | TM-005 |
| `handlers/fileshares/fileshares.go` | Verify grants expire or stop working when intended content changes. | TM-005, TM-006 |
| `actions/quarantine.go` | Preserve revocation across release, deletion and path reuse. | TM-004, TM-006 |
| `actions/webhook.go` | Limit delivered metadata and enforce destination policy. | TM-002, TM-007 |
| `.github/workflows/release.yml` | Trace provenance from source revision to published bundle. | TM-008 |
| `deploy/setup-vm.sh` | Verify trusted installation inputs and first-start sequencing. | TM-001, TM-008 |

## Notes on use

- [x] Grouped the routes returned by `go run . route:list` and covered non-HTTP, desktop, background and installation entry points.
- [x] Mapped B1 through B7 to abuse paths and separated runtime, development and release assumptions.
- [x] Applied the confirmed single-owner, dual-deployment baseline and identified remaining operator decisions.

Revisit this model before adding independent users, exposing MCP beyond loopback or changing which files may be served. Verify the deployed firewall, mount layout and scanner configuration separately.
