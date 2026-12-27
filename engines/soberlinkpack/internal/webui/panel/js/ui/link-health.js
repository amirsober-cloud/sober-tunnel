import { isUp, isStopped, isOffline } from '../lib/tstate.js';
import { classifyLink } from '../lib/linkHealth.js';
import { speed } from '../lib/format.js';
import { esc } from '../lib/dom.js';

export function healthRow(t, now) {
  const [label, tone] = classifyLink(t, now);
  const rates = (t.rates || []).filter(r => now - r.t <= 300 && r.t <= now + 5);
  const last = rates.at(-1);
  const max = Math.max(1, ...rates.flatMap(r => [r.in, r.out]));
  const line = key => rates.map(r =>
    (300 - now + r.t).toFixed(1) + ',' + (35 - 32 * r[key] / max).toFixed(1)).join(' ');
  const fresh = last && now - last.t <= 90 && !isStopped(t);
  return `<div class="lh-row">
    <strong>${esc(t.name)}</strong><span class="lh-${tone}">${label}</span>
    <svg viewBox="0 0 306 38" preserveAspectRatio="none" role="img" aria-label="Receive and send rates over the last five minutes">
      <polyline class="lh-in" points="${line('in')}"/><polyline class="lh-out" points="${line('out')}"/>
    </svg>
    <span class="lh-in">↓ ${fresh ? speed(last.in) : '—'}</span>
    <span class="lh-out">↑ ${fresh ? speed(last.out) : '—'}</span>
    <small>${t.ping >= 0 ? t.ping + ' ms' : ''} ${Number.isFinite(t.lossPct) ? t.lossPct.toFixed(1) + '% loss' : ''}</small>
  </div>`;
}

const transitions = new WeakMap();

export function paintHealth(root, tunnels, failed) {
  root.hidden = !tunnels.length || !!failed;
  if (root.hidden) return;
  const now = Date.now() / 1000;
  const before = transitions.get(root) || new Map();
  const next = new Map();
  for (const t of tunnels) {
    const prev = before.get(t.name);
    const recovered = isUp(t) && isOffline(prev) ? now : prev?.recovered;
    next.set(t.name, {state:t.state, recovered});
  }
  transitions.set(root, next);
  const rank = {er:0, wr:1, ok:2, muted:3};
  const rows = tunnels.map(t => ({t, rank:rank[classifyLink(t, now)[1]]})).sort((a,b) => a.rank-b.rank);
  const count = rows.filter(r => r.rank < 2).length;
  root.querySelector('summary').textContent = 'Link health · ' + (count ? count + ' need attention' : 'No alerts');
  root.querySelector('summary').className = count ? 'lh-wr' : '';
  const draw = () => {
    if (!root.open) return;
    root.querySelector('section').innerHTML = rows.map(({t}) => {
      const recovered = next.get(t.name).recovered;
      const note = isUp(t) && now - recovered < 60 ? ' · Reconnected' : '';
      return healthRow({...t, name:t.name + note}, now);
    }).join('');
  };
  root.ontoggle = draw;
  draw();
}