---
title: Releases and downloads
description: Download Wiretap v0.5.4, verify artifacts, and review recent changes.
---

## Current release: v0.5.4

Released December 20, 2026.

- **Desktop system tray**. Enable **Minimize to tray** on Linux or Windows to keep Wiretap running in the background. The tray menu lets you restore the window or quit. [Customize the desktop](/guides/desktop-themes/#minimize-to-the-system-tray)
- **Multipart attachment editing**. Choose or replace files directly from the attachment row, see their name and size, and see what prevents you from applying the form. [Compose and replay requests](/guides/request-composer/#edit-or-export-a-form)

[View the full changelog](https://github.com/plutack/wiretap/blob/main/CHANGELOG.md)

[Open the v0.5.4 release](https://github.com/plutack/wiretap/releases/tag/v0.5.4) · [View every release](https://github.com/plutack/wiretap/releases) · [Download checksums](https://github.com/plutack/wiretap/releases/download/v0.5.4/SHA256SUMS)

### Assets

| Platform | Artifact |
| --- | --- |
| Linux x86-64 | [`wiretap_0.5.4_linux_amd64.tar.gz`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_linux_amd64.tar.gz) |
| Linux ARM64 | [`wiretap_0.5.4_linux_arm64.tar.gz`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_linux_arm64.tar.gz) |
| AppImage x86-64 | [`wiretap_0.5.4_x86_64.AppImage`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_x86_64.AppImage) |
| AppImage ARM64 | [`wiretap_0.5.4_aarch64.AppImage`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_aarch64.AppImage) |
| Arch Linux x86-64 | [`wiretap-0.5.4-x86_64.pkg.tar.zst`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap-0.5.4-x86_64.pkg.tar.zst) |
| Windows x86-64 | [`wiretap_0.5.4_windows_x86_64-installer.exe`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_windows_x86_64-installer.exe) |
| Windows portable x86-64 | [`wiretap_0.5.4_windows_x86_64.zip`](https://github.com/plutack/wiretap/releases/download/v0.5.4/wiretap_0.5.4_windows_x86_64.zip) |

See [Install Wiretap](/getting-started/install/) for runtime dependencies and verification steps.

## Recent releases

### v0.5.3

Released December 18, 2026. Captured URL-encoded and multipart forms replay with their original bytes. The desktop can inspect and edit form fields, save multipart bodies, and export binary payloads as file-backed cURL. See [Compose and replay requests](/guides/request-composer/#edit-or-export-a-form) for details.

### v0.5.2

Adds bounded relay/client shutdown, HTTP/CONNECT draining and forced cancellation, worker joining before database closure, and durable webhook restart-resume regression tests. See [Relay shutdown](/guides/host-relay/#graceful-shutdown-v052) and [Client shutdown](/reference/cli/#graceful-client-shutdown-v052) for interruption and deployment budgets.

### v0.5.1

Adds shared `slog` configuration, JSON relay logs with request correlation, and bounded file-backed client diagnostics that do not disrupt TUI rendering. See [Client diagnostic logs](/reference/cli/#client-diagnostic-logs) for configuration.

### v0.5.0

Collapses large base64 and hex payload values into on-demand chips, bounds the webhook detail body, raises the tunnel read limit so webhooks over 32 KiB no longer stall delivery, and makes the terminal dashboard poll summary projections with fixed, labelled table columns.

### v0.4.2

Improves the desktop search toolbar by embedding the Traffic body-search scope, replacing the native clear control, exposing `Ctrl K`, and keeping the controls usable in narrow windows.

### v0.4.1

Fixes plain-HTTP and loopback traffic bypassing interception: both proxy variable cases are now exported, and `NO_PROXY` excludes only wiretap's own listeners.

### v0.4.0

Moves traffic and webhook search into SQLite so filters cover the whole local history, closes out interception sessions left behind by a crash, and fixes relay webhooks rejected under concurrent load.

### v0.3.2

Adds portable relay client credential download and import, with keyring-first
storage and an isolated tunnel reconnect instead of an application restart.

### v0.3.1

Adds multiple concurrent shells to one local interception session.

### v0.3.0

Adds multi-subscriber project delivery, independent delivery cursors, and relay webhook retention management.

### v0.2.15

Adds the Astro Starlight documentation site and renames the relay project-reclaim flag to `--client-id`.

### v0.2.14

Adds System, Wiretap, Nord, and Catppuccin themes and broadens bounded syntax highlighting while retaining large-payload safeguards.

### v0.2.13

Uses the Linux Secret Service default collection for client and relay-admin credentials while preserving the protected-file fallback for unattended clients.

### v0.2.12

Consolidates Wiretap secrets under one native keyring service and verifies relay-admin tokens immediately after saving.

### v0.2.11

Adds named relay-admin profiles and keyring-first storage for the desktop client token.

### v0.2.10

Reorganizes Settings around workflows and completes project creation, reassignment, deletion, and automatic tunnel synchronization.

### v0.2.9

Adds relay administration to the desktop and portable transform import, export, and duplication.

For detailed history, read the repository [changelog](https://github.com/plutack/wiretap/blob/main/CHANGELOG.md) or the notes attached to each GitHub release.
