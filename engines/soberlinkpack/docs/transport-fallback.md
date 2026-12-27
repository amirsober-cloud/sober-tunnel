# Transport fallback

A tunnel is pinned to one carrier. When that carrier is the one being filtered,
the tunnel retries it for ever and the operator is the failover mechanism.

A **fallback chain** is a list of carriers the tunnel may move to on its own.

```toml
[client]
transport            = "wss"
fallback_transports  = ["quic", "wssmux", "stealth"]
fallback_dwell       = 60      # seconds; optional, this is the default
```

```toml
[server]
transport            = "wss"
fallback_transports  = ["quic", "wssmux", "stealth"]
fallback_dwell       = 60
```

## Compatibility of standby choices

The management UI and CLI offer only compatible reverse stream transports. Direct/L3 and native tunnels, UDP-only forwarding, managed helpers, explicit encryption layers, TLS-terminating proxy/simple-auth or CDN edge settings, and active load balancing are not eligible for new transport chains. A protected transport only offers protected candidates. The server also checks PROXY protocol support; the client checks its outbound proxy. Raw packet carriers are not newly offered as standby choices because they require independent path preparation. Legacy selections remain visible and removable; unrelated edits do not automatically delete them. A standby uses the same forwarded services and peer identity, not a second independent tunnel or a separate exit server.

A new TLS or KCP/mux standby is prepared before the chain is saved; its settings are retained in the config and paired values are included in the setup link. The existing controller tries the primary first, then runs one candidate at a time. It does not automatically migrate an established healthy standby back to the primary; that would require coordinated failback and may interrupt active sessions.

## Both ends need the same list

This is the one way to configure it wrongly, so it is worth saying plainly: the
two ends never tell each other which carrier they are on. A list on the client
alone leaves the server listening for a single carrier, and the tunnel spends
its time dialling an ear that is not there.

Put the same carriers in the same order on both ends.

## How they meet without negotiating

The server holds each candidate for the whole dwell. The client gives each
candidate `dwell / number-of-candidates`, so the client tries every carrier at
least once inside one server dwell. They therefore meet within one dwell, with
no handshake, no shared clock and nothing new on the wire.

The client's window has a floor of five seconds, so a carrier is never rejected
for being slower than a dial timeout.

## Why one carrier at a time

Starting a transport on the server binds the forwarded ports. Two live
candidates would fight over them and the second would lose, so candidates run in
sequence — which costs nothing, because only one can be carrying traffic anyway.
The outgoing candidate is cancelled and given time to release its ports before
the next one binds.

## Recovery after an established transport drops

After detecting that the control channel is down, each side gives the current
transport up to one `fallback_dwell` to reconnect, with a minimum of five seconds
and a maximum of five minutes. If the channel comes back during that window,
the grace period resets. Otherwise the chain tries the next transport. Total
outage time also includes failure detection and establishing the replacement
connection. Existing sessions need to reconnect after a transport change.

For reverse QUIC with a real standby, the wire idle timeout is capped by the
configured dwell (with a 30-second minimum cap), and the QUIC PING interval
is shortened accordingly. This prevents long keepalive presets from delaying
failure detection for several minutes. Single-carrier QUIC retains its previous
timers. Dwell alone is not a promise of total recovery time.

## Relationship to backup addresses

`fallback_addrs` answers *this address stopped answering* — a filtered IP, a
blocked port, a different CDN edge. `fallback_transports` answers *this protocol
stopped getting through* — the server is perfectly reachable and it is the shape
of the traffic that is being blocked. They are independent and a tunnel may use
both.

## From the menu

`Manage tunnels → <tunnel> → Transport fallback chain`, on either end.

## Where it lives

`internal/tunnel/chain` is the whole mechanism; the package comment carries the
reasoning. `internal/client/client.go` and `internal/server/server.go` each hand
it a `startTransport` and a way to ask whether the control channel is up.

---

<div dir="rtl">

## خلاصهٔ فارسی

یک تونل به **یک** حامل سنجاق شده است. وقتی همان حامل چیزی است که فیلتر می‌شود،
تونل تا ابد همان را دوباره امتحان می‌کند و در عمل *اپراتور* مکانیزم failover
است. **زنجیرهٔ fallback** فهرستی از حامل‌هاست که تونل خودش می‌تواند به آن‌ها برود:

```toml
transport           = "wss"
fallback_transports = ["quic", "wssmux", "stealth"]
fallback_dwell      = 60      # ثانیه، اختیاری — همین پیش‌فرض است
```

**هر دو طرف باید همان فهرست را با همان ترتیب داشته باشند.** این تنها راهِ اشتباه
تنظیم‌کردنش است و صریح گفته می‌شود: دو طرف هیچ‌وقت به هم نمی‌گویند روی کدام حامل
هستند. فهرست فقط روی کلاینت یعنی سرور هنوز منتظر یک حامل است و تونل وقتش را صرف
زنگ‌زدن به گوشی می‌کند که آنجا نیست.

**چطور بدون مذاکره همدیگر را پیدا می‌کنند:** سرور هر کاندید را کل `dwell` نگه
می‌دارد؛ کلاینت به هر کاندید `dwell ÷ تعداد کاندیدها` وقت می‌دهد، پس داخل یک
dwellِ سرور همهٔ حامل‌ها را دست‌کم یک‌بار امتحان می‌کند. نتیجه: حداکثر ظرف یک
dwell به هم می‌رسند، بدون handshake، بدون ساعت مشترک و بدون هیچ چیز تازه‌ای روی
سیم. پنجرهٔ کلاینت کفِ پنج ثانیه دارد تا حاملی فقط به‌خاطر کندتربودن از یک dial
timeout رد نشود.

**چرا هر بار یک حامل:** بالاآوردن یک ترنسپورت روی سرور پورت‌های forward را
می‌گیرد؛ دو کاندید زنده سر همان پورت‌ها دعوا می‌کنند و دومی می‌بازد. پس پشت سر هم
اجرا می‌شوند — که هزینه‌ای ندارد، چون در هر حال فقط یکی می‌تواند ترافیک حمل کند.

**بازیابی پس از قطع اتصال برقرارشده:** پس از تشخیص قطع کانال کنترل، هر سمت به
ترابری فعلی به اندازهٔ `fallback_dwell` فرصت اتصال دوباره می‌دهد. حداقل مهلت
پنج ثانیه و حداکثر آن پنج دقیقه است. اگر کانال در این مهلت برگردد، شمارش انتظار
از نو شروع می‌شود. در غیر این صورت، زنجیره سراغ ترابری بعدی می‌رود. زمان قطعی
شامل تشخیص قطع و برقراری ترابری جایگزین هم می‌شود. اتصال‌های قبلی پس از تغییر
ترابری باید دوباره برقرار شوند.
برای QUIC دارای مسیر پشتیبان، مهلت سکوت به مقدار dwell محدود می‌شود (با کف ۳۰ ثانیه
برای سقف مهلت) و پینگ متناسب کوتاه می‌شود. QUIC بدون مسیر پشتیبان دست‌نخورده است.

**نسبتش با آدرس‌های پشتیبان:** `fallback_addrs` جوابِ «این آدرس دیگر جواب نمی‌دهد»
است (IP فیلترشده، پورت بسته، edge دیگری از CDN). `fallback_transports` جوابِ «این
پروتکل دیگر رد نمی‌شود» است — سرور کاملاً در دسترس است و *شکل* ترافیک بلاک شده.
مستقل‌اند و یک تونل می‌تواند هر دو را داشته باشد.

**از منو:** `Manage tunnels → <tunnel> → Transport fallback chain`، روی هر دو سر.

</div>

---
[← Back to the docs index](README.md)

---

*Last verified against Backpack v1.9.0.*
