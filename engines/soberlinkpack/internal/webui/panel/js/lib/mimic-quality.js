// The status file is local telemetry, not a ping to an external site.
// Missing, stale, and legacy samples must never be shown as healthy or zero.
const count = n => Number.isSafeInteger(n) && n >= 0;
const fresh = (timestamp, now, maxAge) => Number.isFinite(timestamp) &&
  timestamp > 0 && now - timestamp >= -5000 && now - timestamp <= maxAge;

export function readQuality(snapshot, now = Date.now()) {
  const hub = snapshot?.hub, q = hub?.quality;
  if (!fresh(snapshot?.timestamp, now, 5000) || !fresh(q?.taken, now, 20000) ||
      !Array.isArray(q?.nodes) || q.nodes.length !== hub.nodes ||
      q.nodes.some(n => !n || !count(n.tcp?.active) || !count(n.udp?.active) ||
        !count(n.tcp?.fresh_weak) || n.tcp.fresh_weak > n.tcp.active)) return null;
  if (q.tcp_unavailable !== q.nodes.filter(n => n.tcp.active === 0).length ||
      q.udp_unavailable !== q.nodes.filter(n => n.udp.active === 0).length ||
      q.fresh_weak !== q.nodes.reduce((sum,n) => sum+n.tcp.fresh_weak,0)) return null;
  return q;
}

function poolState(p) {
  if (!count(p?.active) || !count(p?.min) || !count(p?.fresh_weak)) return 'Unknown';
  if (!p.active) return 'Unavailable';
  if (p.fresh_weak > 0) return 'Degraded';
  if (p.active < p.min) return 'Below target';
  return 'Active';
}

const number = n => count(n) ? String(n) : '—';
const ms = us => count(us) ? (us/1000).toFixed(1)+' ms' : '—';

export function qualityHTML(q, esc) {
  if (!q) return '<p class="mimic-traffic-status">Quality unavailable (older engine, exit-only, or stale data).</p>';
  if (!q.nodes.length) return '<p>No exit nodes configured.</p>';
  const pool = (p, label, quality) => {
    const state = poolState(p);
    const cls = state === 'Active' ? 'ok' : state === 'Unavailable' ? 'down' : 'warn';
    const r = p?.rtt, t = p?.retransmission;
    const rtt = r?.samples > 0 ? ms(r.mean_us) : '—';
    const variation = r?.samples > 0 ? ms(r.variation_us) : '—';
    const ret = t?.samples > 0 && count(t.sent_segments) && t.sent_segments > 0 && count(t.retransmitted)
      ? (100*t.retransmitted/t.sent_segments).toFixed(2)+'%' : '—';
    return `<div class="mimic-quality-pool"><div><strong>${label}</strong> <span class="mimic-quality-state ${cls}">${state}</span></div>
      <dl><dt>Active / target min</dt><dd>${number(p?.active)} / ${number(p?.min)}</dd>
      <dt>Draining</dt><dd>${number(p?.draining)}</dd>
      ${quality ? `<dt>Carrier RTT / variation</dt><dd>${rtt} / ${variation}</dd>
      <dt>TCP retransmissions / weak pipes</dt><dd>${ret} / ${number(p?.fresh_weak)}</dd>` : ''}
      <dt>Admitted / rejected streams</dt><dd>${number(p?.admission_ok)} / ${number(p?.admission_failed)}</dd>
      <dt>Empty episodes / recovered</dt><dd>${number(p?.empty_episodes)} / ${number(p?.recoveries)}</dd>
      <dt>Last observed refill</dt><dd>${count(p?.last_recovery_ms) ? p.last_recovery_ms+' ms' : '—'}</dd></dl></div>`;
  };
  return `<div class="mimic-quality-summary">TCP unavailable nodes: ${q.tcp_unavailable} · UDP unavailable nodes: ${q.udp_unavailable} · Weak TCP pipes: ${q.fresh_weak}</div>
    ${q.nodes.map(n => `<article class="mimic-quality-node"><h4>${esc(String(n.alias ?? 'Node'))}</h4>
    <div class="mimic-quality-grid">${pool(n.tcp,'TCP',true)}${pool(n.udp,'UDP',false)}</div></article>`).join('')}
    <small>Carrier RTT and retransmission are passive TCP socket observations, not end-to-end delay or packet loss. Counts are since process start; idle or unavailable samples are shown as —.</small>`;
}

export function overviewQuality(q) {
  if (!q || !count(q.hubs) || q.hubs === 0 || !count(q.nodes) ||
      !count(q.tcpUnavailable) || !count(q.udpUnavailable) || !count(q.freshWeak)) {
    return 'Pool quality unavailable';
  }
  return `${q.hubs} hubs reporting · TCP unavailable: ${q.tcpUnavailable}/${q.nodes} · UDP unavailable: ${q.udpUnavailable}/${q.nodes} · Weak TCP: ${q.freshWeak}`;
}
