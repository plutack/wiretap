# Changelog

## v0.5.4 — Unreleased

- Added an opt-in **Minimize to tray** setting for Linux and Windows. Save it in
  **Settings → Interface** and restart Wiretap. Use **Show Wiretap** or **Quit
  Wiretap** from the tray menu. If the tray is unavailable, the window minimizes
  normally.
- Made multipart attachments easier to choose and replace in the request
  composer. Each attachment shows the filename and size, and the editor
  explains when a missing or oversized attachment blocks **Apply to body**.

## v0.5.3 — 2026-12-18

### Form capture, replay, and export

- Captured requests replay with their original body bytes unless you edit the
  body. Replay transforms are off by default in drafts opened from captures.
- The inspector shows decoded URL-encoded fields and multipart attachment
  metadata. **Copy encoded** copies the original URL-encoded text; **Save
  original body** preserves multipart bytes.
- The composer can create and edit both form types, including repeated fields
  and multipart attachments. Applying multipart edits regenerates the boundary
  and updates `Content-Type` together with the body.
- Multipart and binary exports use file-backed cURL with `wiretap-body.bin`;
  unsupported exporters return an error instead of omitting the body.
- URL-encoded snippets preserve `Content-Type` in Clojure and media-type
  parameters in C# HttpClient.

## v0.5.2 — 2026-10-10

### Graceful shutdown

- Relay shutdown rejects new work, drains accepted HTTP requests within five
  seconds, closes upgraded tunnels, and joins delivery/ACK workers before SQLite.
- Client shutdown has bounded tunnel termination and tracks replay, automatic
  forwarding, scripts, and store operations; the relay writer is joined.
- Interception drains HTTP/CONNECT exchanges and control API handlers, then
  cancels upstream I/O and force-closes stalled connections at the deadline.
- Shell startup cleanup and bounded session finalization run after drain timeouts;
  owned stores close only after their workers leave. GUI/TUI/interception cleanup
  errors are propagated rather than silently discarded.
- Added race-tested draining, forced cancellation, active CONNECT, pre-HELLO tunnel,
  store-close-last, and durable webhook resume-after-restart regressions.

### Upgrade notes

- Restart relay and clients; no new database or tunnel-protocol migration is needed.
- Allow at least seven seconds for relay shutdown and eight seconds for interception
  before SIGKILL. Requests exceeding the drain budget can be interrupted; upstream
  side effects may already have occurred and are not automatically retried.
- An uncooperative worker produces a shutdown error and keeps its store open rather
  than closing it underneath live work. SIGKILL cannot run cleanup.
- Client log destinations remain command-specific; unified logging is deferred.

## v0.5.1 — 2026-10-10

### Structured diagnostics

- Added a shared Go `log/slog` foundation with configurable text/JSON output,
  debug/info/warn/error levels, and defensive redaction of common secret fields.
- Instrumented relay startup, database migration/close, ingress persistence,
  tunnel lifecycle, ACK progress, and HTTP shutdown. HTTP requests receive a
  generated `X-Request-ID` for log correlation. Container logs default to JSON
  on stderr; direct relay runs default to text.
- Added file-backed client diagnostics for desktop, TUI, and operational CLI
  commands, including local store/tunnel lifecycle, reconnect backoff, replay,
  composed requests, scripts, interception/TLS failures, and capture persistence.
- Removed script-error and automatic-forwarding stderr output that could disrupt
  the TUI. Client diagnostic files are bounded to approximately 10 MiB, use
  owner-only permissions on Unix, and reject terminal devices and symlinks.
- Added race-tested privacy, output isolation, WebSocket, and SIGTERM lifecycle
  regressions. Logs omit payloads, raw URLs, headers, credentials, and
  peer-controlled exception text.

### Upgrade notes

- Restart the relay and clients to enable the new diagnostics. No database or
  tunnel-protocol migration is required.
- Configure `WIRETAP_LOG_FORMAT` and `WIRETAP_LOG_LEVEL`, or use the corresponding
  log-format/log-level flags. Clients also accept `--log-file` or
  `WIRETAP_LOG_FILE`; default files live under `<config-dir>/logs/`.
- Client commands now need a writable diagnostic file. Files are reset at the
  size limit, not retained as an audit archive; use separate files for concurrent
  processes. Existing command output stays separate from diagnostic logs.
- This release instruments existing shutdown behavior; full WebSocket draining
  and bounded client shutdown remain follow-up work.

## v0.5.0 — 2026-09-27

### Large payload inspection

- Collapsed large payload values into chips in the body viewer. Base64 and hex
  runs of 2 KiB or more show the value's kind and size, with a thumbnail for
  recognised images, and render inline only when clicked. The surrounding body
  keeps its structure, and multi-megabyte payloads no longer freeze the
  inspector or the traffic viewer.
- Bounded the webhook detail body end to end: `GetWebhook` returns a 256 KiB
  preview with a truncation flag, and a new `GetWebhookBody` binding serves the
  complete value on demand.
- Large webhook code snippets are generated on demand instead of whenever a row
  is selected.

### Relay delivery

- Fixed the tunnel read limit, which used the websocket library's 32 KiB
  default. Any webhook body over roughly 24 KiB closed the session, and because
  the relay resumes from the last acknowledged sequence, the same row was
  re-pushed forever — pinning that project's cursor and stalling every project
  sharing the tunnel. The limit is now 16 MiB, above the relay's 10 MiB ingress
  cap.

### Terminal dashboard

- Polled list projections instead of full rows. The dashboard re-queried the
  full-row searches every 500ms, so each tick read and copied up to 100 request
  and response bodies — each up to the 10 MiB ingress cap — purely so the detail
  pane could render without a refetch. With large payloads that was around a
  second of work per half-second tick, so the view fell permanently behind.
  Lists now read summary projections, load a full row once when it is opened
  (which also serves replay, export, and copy), and skip rebuilding a list whose
  rows cannot have changed.
- Made the ingress and traffic tables hold their columns still. The flexible
  column was truncated but never padded, so the payload and transfer columns
  moved from row to row with the length of each URL or route, and the row used
  only a fraction of the terminal. Every column is now padded to a fixed width,
  the sizes and timestamps are right-aligned, the URL or route absorbs the spare
  width, and a header line labels the columns.

### Upgrade notes

- Restart a running desktop or `wiretap tui` to pick up the read-limit fix.
  Cursors pinned by an oversized webhook resume on the next connect; no
  webhooks are lost and no manual cleanup is required.

## v0.4.2 — 2026-09-25

### Desktop search controls

- Moved the traffic body-search toggle into the search field so its scope is
  clear and the control stays close to the query it changes.
- Replaced the browser-dependent search clear affordance with a consistently
  aligned button that keeps focus in the field after clearing. The command
  palette's **Clear filters** action now also clears the visible query and body
  scope.
- Added a visible command-palette button with the `Ctrl K` shortcut in the top
  bar, while `/` now focuses search without conflicting with the palette. The
  palette traps keyboard focus while open and restores it when closed.
- Tightened the search toolbar layout and added narrow-window wrapping so the
  tabs, search field, and scope controls remain usable in smaller windows.

## v0.4.1 — 2026-09-24

### Interception coverage

- Fixed plain-HTTP traffic bypassing the interception proxy. curl refuses the
  uppercase `HTTP_PROXY` for `http://` URLs (a deliberate injection guard), so
  exporting only the uppercase form left plain HTTP unproxied for every client
  that was not one of the curl, git or node shims: requests succeeded, nothing
  was captured. Both cases are now exported, and `wiretap_stop_interception`
  restores both.
- Fixed `NO_PROXY` excluding every loopback address, which hid local services
  from capture — a webhook receiver or local API on another port never reached
  the proxy. It now excludes only the addresses wiretap itself bound, derived
  from the real ports rather than assumed ones, so any other loopback service
  stays interceptable. The curl shim's `--noproxy` uses the same derived list.
- Added a guard so the proxy refuses a request aimed at its own listener rather
  than dialling itself, covering clients that ignore `host:port` entries in
  `NO_PROXY`.

### Upgrade notes

- Restart a running `wiretap intercept start` session to pick these up. Shells
  attached to a session started on an earlier version keep the old environment
  until they are reopened.

## v0.4.0 — 2026-09-18

### Local history search

- Moved traffic and webhook filtering out of the desktop frontend and into
  SQLite, so search and the method and status lenses now match the whole local
  history instead of only the newest page of rows.
- Added case-insensitive substring matching across method, URL, and status for
  traffic captures, and across source, method, route, and source IP for
  webhooks.
- Added optional request and response body matching on the traffic tab. It is
  off by default, because body content is not indexed, and reads only a bounded
  prefix of each body.
- Added a match total so a filtered list reports how many results exist beyond
  the page it is showing.
- Added the same filters to the TUI search and to the interception control API
  (`?q=`, `?method=`, `?status=`), which now also returns `total` and
  `has_more`.
- Stopped loading body payloads while listing captures, so a filtered scan no
  longer reads every body in the database.

### Interception session reconciliation

- Closed out interception sessions left open by a crash or a forced kill on the
  next app start, backfilling the end time from the session's last captured
  request and falling back to its start time when it captured nothing.
- Added an `interrupted` marker so a session that ended without a clean shutdown
  stays distinguishable from one that was stopped normally.
- Left the session owned by a live process untouched, with a short grace window
  so a session that is still starting is never reconciled.
- Showed the capture count for interrupted sessions in the sidebar, in the
  warning color, instead of hiding it behind the interrupted marker.

### Relay ingress reliability

- Fixed concurrent webhooks failing with `SQLITE_BUSY` and returning `500` on
  the relay. Sequence allocation and storage now wait for the write lock instead
  of failing immediately, and every pooled connection carries the timeout and
  foreign-key settings rather than only the first one.
- Fixed foreign keys being unenforced on connections opened after startup, which
  could leave orphaned subscriptions and webhooks behind a deleted project or
  client.
- Changed the ingress response to `200 OK` with `{"status":"received"}`. It no
  longer echoes the allocated sequence number.

### Development tooling

- Added Prettier for the hand-written frontend, with `npm run format` and
  `npm run format:check`.

### Upgrade notes

- Anything reading `seq` from the ingress response body must be updated: the
  response is now `{"status":"received"}`. The `200 OK` status is unchanged.
- Upgrade `wiretap-relay` to pick up the concurrency fix. No relay database
  migration is required.

## v0.3.2 — 2026-09-16

### Portable relay client handoff

- Added a versioned relay client file containing the tunnel URL, client ID,
  one-time token, and initial project subscriptions.
- Added **Download credentials** after client creation in the Relay server GUI.
- Added `wiretap config import <client-file>` with an explicit `--force` guard
  before replacing a different local identity.
- Added credential-file import to the Relay connection GUI, with confirmation
  before replacement and keyring-first token storage.
- Made GUI imports reconnect only the isolated background WebSocket tunnel;
  the desktop, local store, interception sessions, and GUI remain running.

## v0.3.1 — 2026-09-15

### Multiple intercepted shells

- Added `wiretap intercept attach` to open any number of concurrent shells on
  one active interception proxy and capture session.
- Added `--shell` selection for attached Bash, Fish, PowerShell, and Git Bash
  shells without depending on the owner's startup-file configuration.
- Made attached shells verify the active control API and close when the owning
  interception process stops, avoiding stale proxy environments.
- Persisted resolved proxy and control API addresses in the interception
  runtime record, while retaining compatibility with older PID files.
- Fixed ephemeral-port interception so generated shell variables, tool shims,
  and stored session metadata use the actual bound proxy address.
- Fixed first-run interception by creating the Wiretap config directory before
  opening its default SQLite store.

## v0.3.0 — 2026-09-14

### Shared project delivery

- Replaced the single-owner relay model with independent client subscriptions,
  allowing one webhook project to deliver to multiple desktops.
- Added a separate delivery cursor and pending count for every subscriber so
  one offline or slow client cannot advance another client's delivery state.
- Made tunnel membership authoritative at the relay and synchronized project
  changes into connected desktops automatically.
- Added an automatic, transactional database migration that preserves existing
  projects, owners as first subscribers, queued webhooks, and cursors.

### Relay administration and retention

- Added CLI and GUI controls to subscribe or unsubscribe clients, with an
  explicit option to include retained history for a new subscriber.
- Changed desktop project removal into an unsubscribe operation. It no longer
  deletes the project or its retained relay history.
- Kept project deletion as an explicit administrator action, and changed client
  revocation to remove only that client's subscriptions.
- Added paginated relay webhook inspection, targeted or all-subscriber replay,
  and deletion by selected sequence, inclusive sequence range, or whole project.
- Added GUI selection and batch deletion for retained relay webhooks.

### Desktop interface

- Reworked relay project rows around project actions, subscriber state, and the
  add-subscriber workflow.
- Fixed custom dropdown menus being clipped by cards and scrolling panes by
  positioning menus at the document root with viewport-aware placement.

### Upgrade notes

- Upgrade `wiretap-relay` before using v0.3.0 subscription and retention
  controls. Back up the relay volume before the first start on the new version.
- `wiretap relay projects remove` no longer accepts `--force`; it now removes
  only the current client's subscription.
- New subscribers receive future traffic by default. Administrators must pass
  `--include-history` when retained deliveries should also be sent.

## v0.2.15 — 2026-09-13

### Documentation website

- Added an Astro Starlight documentation site with installation, guided local
  capture and first-webhook walkthroughs, concepts, task-based guides,
  configuration and CLI reference, troubleshooting, and release downloads.
- Reorganized durable user guidance into the site and removed superseded
  engineering investigations and duplicate top-level documentation files.
- Added platform-specific installation guidance and v0.2.15 release notes.

### Relay CLI

- Renamed `wiretap relay projects reclaim --new-client` to the clearer
  `--client-id` flag.

## v0.2.14 — 2026-09-13

### Application themes

- Added System, Wiretap Dark, Wiretap Light, Nord, Catppuccin Mocha, and
  Catppuccin Latte themes to Interface settings.
- Reworked the workbench colours around semantic design tokens so dialogs,
  editors, inspectors, and status states switch palettes consistently.
- Added Microlighter syntax highlighting for supported request and response
  bodies without generating a span for every token.
- Kept the existing 100 KiB syntax-highlighting cap and 256 KiB incremental
  body preview path; large payloads continue to render as bounded plain text.

## v0.2.13 — 2026-09-11

### Desktop default keyring

- Switch the credential-store adapter to ByteNess/keyring.
- Resolve Linux Secret Service's standard `default` alias before opening the
  backend, so Wiretap uses the desktop's configured default collection instead
  of preferring or creating a collection named `login` or `wiretap`.
- Keep relay-admin and client credentials separated by item key within the
  shared operating-system collection.
- Preserve the existing mode-`0600` plaintext-to-keyring migration for desktop
  client credentials; legacy secrets are never copied from another collection.

## v0.2.12 — 2026-09-11

### Keyring reliability hotfix

- Use Zalando's native keyring implementation exclusively under one `wiretap`
  service, with unique account names for relay-admin and client tokens.
- Fix repeated Secret Service collection creation on Linux and the resulting
  `secret not found` failure when reconnecting a saved relay.
- Verify every admin-token write can be read back before saving profile
  metadata, preventing unusable saved-relay entries.
- Clear the relay connection busy state on disconnect so Connect cannot remain
  stuck on **Connecting...** after an unnamed profile is saved.

## v0.2.11 — 2026-09-11

### Saved relay administration

- Added named relay-admin profiles for one-click reconnection from GUI Settings.
- Store admin tokens in the operating system credential store through secure
  native backends, including macOS Keychain, Windows Credential Manager,
  Secret Service, KWallet, and `pass`.
- Keep only the profile label, canonical relay URL, and last-used timestamp in
  Wiretap's local metadata. No plaintext or encrypted-file fallback is used.
- Preserve ephemeral relay administration when a keyring is unavailable or
  the user disables **Remember this relay**.
- Prefer a separate system-keyring entry for the desktop's long-lived relay
  client token, automatically migrate existing credentials, and fall back to
  the protected mode-`0600` file on headless systems without a usable keyring.
- Show the active client-token storage location as status information in Relay
  connection; there is no storage mode for users to configure.

## v0.2.10 — 2026-09-11

### Settings workflow

- Reorganized desktop settings into Relay connection, Capture and delivery,
  Interface, and Relay server workspaces with a persistent navigation rail.
- Added visible connection state, focused save actions, and unsaved-change
  feedback instead of one long configuration form.

### Relay project administration

- Added admin controls and API routes to assign a new project to any existing
  client and to delete a project independently of its client.
- Relay admin mutations refresh the server snapshot automatically. Changes
  affecting this desktop also synchronize its saved projects and reconnect its
  tunnel without rotating its identity.
- Project deletion explicitly warns that queued relay history is removed.

## v0.2.9 — 2026-09-11

### Relay server management

- Added a privileged **Relay server** workspace under GUI Settings with
  ephemeral admin-token authentication and live relay health.
- Added client inventory, one-time credential creation, client revocation, and
  project ownership reassignment without changing the current desktop identity.
- Added explicit warnings for client deletion and local-identity revocation.
  Project moves preserve queued webhook history.

### Portable transforms

- Added versioned JSON import and export for every transform trigger.
- Imported transforms open as unsaved drafts for review and test runs before
  they can be persisted.
- Added strict format, version, trigger, field, and 1 MiB size validation.
- Added **Duplicate** to create a disabled, unsaved copy while preserving the
  current program and sample request.

## v0.2.8 — 2026-09-10

### Composer layout

- Made the request and response panels stretch to the same height.
- Centered the empty response state across the full response panel instead of
  leaving an exposed block beneath it.

## v0.2.7 — 2026-09-10

### Compose recipes

- Added user-authored `on_compose` transforms that convert arbitrary source
  text, provider payloads, or log envelopes into complete request drafts.
- Added source file import and clipboard paste, selectable enabled recipes, and
  a configurable target base URL.
- Recipe application is side-effect free: generated method, URL, headers, and
  body return to the manual composer for review before delivery.
- Provider recipes remain local and user-managed. No provider-specific logic is
  hard-coded into Wiretap.

### Composer layout

- Separated manual request authoring from source-recipe preparation with a
  clear mode switch.
- Reworked request and response editing into focused Body and Headers tabs.
- Kept Compose visible while editing a transform from the sidebar.
- Added editable method, URL, headers, body, and response status inputs to the
  transform test bench for every trigger.
- Added explicit empty, validation, preparation, and error states while
  preserving the existing JSON import, captured-request handoff, replay
  transforms, and response inspection workflow.

## v0.2.6 — 2026-09-10

### Request composer

- Added a GUI Compose workspace for arbitrary HTTP requests with editable
  method, URL, multi-value headers, and text or JSON bodies.
- Added plain JSON and request-envelope file import.
- Existing webhooks and captured requests can now be opened as editable
  composer drafts.
- Composed requests can run enabled `on_replay` transforms and display response
  status, headers, content, size, duration, and truncation state.
- Restricted destinations to absolute HTTP(S) URLs, retained the existing
  30-second replay timeout, and bounded response previews to 2 MiB.

## v0.2.5 — 2026-09-10

### Project management

- Separated desktop registration from day-to-day project management.
- Added `wiretap relay projects add <path>` to claim another project using
  saved client credentials without creating a new client ID or token.
- Added `wiretap relay projects remove <path> --force` to release an owned
  project and update the local credentials file.
- Made `--projects` optional during `wiretap relay register`. Initial projects
  remain supported for backward compatibility and convenient first-time setup.
- Made repeated Add requests by the same owner idempotent, so retrying after a
  lost response does not fail or rotate credentials.

### Desktop GUI

- Added a dedicated Projects settings card with individual project rows and an
  Add project action.
- Added project removal with an explicit warning about relay-side history.
- Reframed registration as a one-time desktop identity operation and removed
  the misleading Re-register action from the normal project workflow.
- Restart the relay tunnel automatically after GUI project changes so the new
  subscription set takes effect immediately.

### Relay API and security

- Added `POST /client/projects` and `DELETE /client/projects/{project}`.
- Project mutations use the existing client ID/token over HTTP Basic auth;
  the relay admin token is not stored or required for ordinary project changes.
- A client can remove only a project it owns. Attempts by another client return
  not found without exposing ownership information.
- Removing a project deletes that project's queued relay-side webhook history
  through the existing SQLite foreign-key cascade. Already-downloaded desktop
  history is unaffected.

### Compatibility and limitations

- Existing credentials, relay databases, registrations, and projects continue
  to work without migration or re-registration.
- Upgrade the relay before using the new Add/Remove clients; older relays do
  not provide the new `/client/projects` endpoints.
- A project still has exactly one owning desktop client. Multiple independent
  subscribers and per-subscriber delivery cursors are not included.

### Verification

- Added API client, relay handler, storage, CLI, and GUI integration coverage
  for credential preservation, authorization, optional initial projects,
  project mutation, relay-history cleanup, and tunnel restart behavior.
