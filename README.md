# Sober Tunnel

A shared management panel for SoberLinkPack (the adapted BackPack engine) and the independent Camouflage core.

- Reverse/direct port forwarding, TCP, WebSocket/TLS, KCP, QUIC, UDP,
  transport fallback, and a separate layer-3 engine from BackPack.
- Protocol camouflage, authenticated encrypted connections, dynamic pools,
  draining, SOCKS5 TCP/UDP, TUN, DNS and gateway mode from Camouflage.
- One web panel: the existing transport/management screens plus **Camouflage**
  for local or SSH-managed remote instances. The complete native JSON remains
  editable, including advanced fields. Both ends must run this combined build
  to manage camouflage through the fleet API.

The management entrypoint lives in `engines/backpack`. Camouflage instances run
the independent `sober-tunnel-mimic --foreground --config <file>` executable,
with a separate systemd service per instance. The panel manages both engines.
The original `cmd/client` and `cmd/server` are retained as the earlier prototype;
they are not the entrypoint for the integrated product.

See the [BackPack 2.1 comparison and separate build](docs/backpack-2.1.md).

See [connection security](docs/connection-security.md) for admission limits,
authentication monitoring, the optional temporary block and Fail2Ban samples.

### Prototype authentication

Upgrade both prototype binaries together. Set `SOBER_TUNNEL_KEY` to the same
64 hex characters on both hosts. Generate 32 random bytes once with
`openssl rand -hex 32` and distribute the result through a secret manager.
Use a unique key per pair. Anyone holding it can impersonate either endpoint
and request forwarding to any TCP destination reachable by the server.
The prototype requires mutual TLS 1.3 inside TCP, KCP and QUIC connections.
Older unauthenticated peers cannot connect. Rotate the key by restarting both
ends with a new value. The integrated engines do not use this variable.

## نصب از GitHub

روی سرور Linux دارای systemd، با کاربر root اجرا کنید:

```sh
bash <(curl -fsSL https://raw.githubusercontent.com/amirsober-cloud/sober-tunnel/main/install.sh)
```

نصب‌کننده به‌طور پیش‌فرض بستهٔ آمادهٔ آخرین Release را برای Linux `amd64` یا
`arm64` دانلود می‌کند، چک‌سام SHA-256 آن را بررسی می‌کند و هر دو فایل اجرایی را
نصب می‌کند. این مسیر به Go نیاز ندارد. نصب خودکار پیش‌نیازها روی Debian/Ubuntu
پشتیبانی می‌شود. در توزیع‌های دیگر ابتدا `git`، `curl`، `tar`، `python3` و
`ca-certificates` را نصب کنید.

`SOBER_VERSION` یک نسخهٔ منتشرشدهٔ مشخص را انتخاب می‌کند.
`SOBER_INSTALL_MODE=source` ساخت از سورس را فعال می‌کند و به نسخهٔ Go مشخص‌شده
در `go.work` یا نسخه‌ای جدیدتر نیاز دارد.
بعد از نصب، دستور `sober-tunnel` آدرس پنل و مشخصات ورود را نشان می‌دهد.
پنل بدون گواهی با HTTP باز می‌شود؛ پس از تنظیم گواهی معتبر می‌توانید HTTPS را فعال کنید.

موتور camouflage از بخش **Tunnels → Add tunnel → Camouflage** ساخته
و مدیریت می‌شود. فرم‌های اصلی، Persona، توکن pairing، تست اتصال و سرعت و
تنظیمات آمادهٔ x-ui در پنل قرار دارند. ابزار native هم با نام
`sober-tunnel-mimic` نصب می‌شود؛ تونل‌های Camouflage با همین هستهٔ مستقل و سرویس جداگانه اجرا می‌شوند.
راهنمای اتصال از SOCKS محلی `127.0.0.1` در [راهنمای x-ui](docs/x-ui.md) آمده است.

## v0.4.0 migration

Upgrade both PCK endpoints together. Camouflage TCP continuation is optional and
disabled by default; enable it only after both ends are upgraded. See the
[migration notes](docs/v2-integration.md) and [validation report](docs/validation-v0.4.0.md).

## Build and install

Requires Go 1.26.12 or newer. Production management requires Linux + systemd. Source builds also require a C compiler, flex and bison; the build verifies and statically links pinned libpcap. Published binaries need no compiler or libpcap installation.

```sh
bash scripts/build.sh
sudo bash scripts/install.sh
sudo sober-tunnel
```

On Windows, cross-build with a Linux C cross-compiler in `CC` and a matching static libpcap installation in `LIBPCAP_PREFIX`:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build.ps1
```

To create the Linux release archive and `build/SHA256SUMS` on Windows:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/package.ps1 -Architecture amd64
```

Use `-Architecture arm64` for ARM servers. Each archive includes both executables
and the distribution licenses. Native systemd and network integration tests must
run on Linux; cross-building on Windows does not execute those checks.

Installation is an explicit step on the target Linux host; no upstream installer
is invoked. The CLI shows the generated panel login and secret URL. Normal
tunnels use the existing Tunnels screen. The Camouflage screen supports server
selection, native setup/edit forms, pairing, diagnostics, preflight checks,
x-ui exports, advanced JSON, validation/save, start/stop/restart/delete, and logs.
Configure the foreign exit first; copy its token into the Iran hub's node
configuration and set the actual foreign endpoint. A running camouflage instance
must be stopped before its config can be edited.

```sh
sober-tunnel --check-mimic --mimic-config /path/to/instance.json
sober-tunnel --mimic-config /path/to/instance.json
sober-tunnel -c /path/to/tunnel.toml
sober-tunnel --webui
```

Configs live under `/etc/sober-tunnel`; camouflage JSON and per-instance TLS
caches live under its `mimic/` directory. Backups include that directory.
Restoring a backup registers camouflage services but leaves starting them as an
explicit panel action. New installations do not migrate or alter existing
BackPack/Camouflage deployments, SSH settings, or firewall rules automatically.

From v0.2.2, release builds and the build scripts embed this distribution's
public key from `docs/release-public-key.txt`. Menu **8 → Check For Updates**
verifies the release's Ed25519 signature and archive checksum before installation.
The archive download allows 30 minutes overall and retries up to five times
after a network error or 60 seconds without progress. It alternates direct
and relay routes when both are available. An explicitly selected relay stays
in use. If retries run out, run Check For Updates again to resume the same
signed archive. Servers that ignore byte ranges cause a fresh download.
Versions through v0.2.1 lack this key: run the one-line installer once to upgrade
them, then reopen `sudo sober-tunnel`. Future updates work from menu 8.
Offline installation from your own build remains available. A release archive must
contain both `sober-tunnel` and `sober-tunnel-mimic`, named
`sober-tunnel_linux_<arch>.tar.gz`. Build it with `bash scripts/package.sh`.
Updates and pre-update snapshots keep the two executables together. When
upgrading v0.1.4 or earlier, run the source installer once: that older updater
only knew about the main binary.

### Staggered tunnel refresh

A paired restart schedule normally refreshes both endpoints at the same UTC
minute. If simultaneous refresh makes recovery slower on your route, keep the
interval and offset one endpoint with a systemd timer drop-in. Each refresh can
still interrupt sessions on that tunnel.

For example, to move one endpoint of a two-hour schedule from minute 57 to
minute 52, edit its `backpack-restart-<name>.timer` with `sudo systemctl edit`.
Use an empty `OnCalendar=` first to clear the original schedule.

```ini
[Timer]
OnCalendar=
OnCalendar=*-*-* 00/2:52:00 UTC
```

Restart the timer unit to load the new schedule and compare both endpoints'
next trigger times with `systemctl list-timers`. Apply this change to the timer
unit while the tunnel service continues running.

## Validation status

The Linux build, native package suite, transport end-to-end suite, JavaScript
checks and real Chromium workflow passed. Isolated runtime checks also carried
HTTPS through Xray → local SOCKS → camouflage, and through a real kernel TUN
with its DNS forwarder. See the [v0.1.5 validation report](docs/validation-2026-11-10.md)
and [integration status](docs/integration-status.md) for the exact evidence and
remaining live-route checks. No actual Iran server was available for those checks.

## Terminal camouflage management

Run `sudo sober-tunnel` and choose **10) Camouflage**, or **Manage → Camouflage**.
Set up the foreign exit first, export its pairing token, then set up the Iran hub.
The terminal menu uses the same named instances and systemd services as the web
panel. It exposes the native setup/edit flags (including mimic/persona settings),
node management, JSON import/view, start/stop/restart/delete, logs, pairing and
native probe/connection/speed/IP diagnostics. Preview validates settings before
saving; saving does not start a tunnel. Stop an instance before saving edits.
JSON previews and pairing output contain credentials; use a private terminal.
## Release installer

By default, the one-line installer downloads the latest GitHub Release bundle
for Linux `amd64` or `arm64`, verifies its SHA-256 checksum, and installs both
executables. This mode requires no Go toolchain.

Set `SOBER_VERSION` to a published tag to select a specific release bundle.
Set `SOBER_INSTALL_MODE=source` to build the checkout using the Go version
specified in `go.work` or newer. `SOBER_VERSION` applies only to release mode.
