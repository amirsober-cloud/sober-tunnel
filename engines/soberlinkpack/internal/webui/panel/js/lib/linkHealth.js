import { isUp, isStopped, isOffline } from '../lib/tstate.js';
// All rates are bytes/s. Never infer a dead link solely from a one-way transfer.
export function classifyLink(t, now) {
  if (t.failed) return ['Service failed', 'er'];
  if (t.hub?.nodes > 0 && t.hub.offline === t.hub.nodes) return ['All exits offline', 'er'];
  if (t.hub?.offline > 0) return ['Some exits offline', 'wr'];
  if (t.staleCore) return ['Metrics stale', 'wr'];
  if (isStopped(t)) return ['Stopped', 'muted'];
  if (t.serviceDown || t.unrunnable) return ['Service unavailable', 'er'];
  const samples = t.rates || [];
  const last = samples.at(-1);
  const recent = last && now >= last.t - 5 && now - last.t <= 90;
  let start = last?.t;
  if (recent) {
    for (let i = samples.length - 1; i >= 0; i--) {
      const r = samples[i];
      if (r.out <= 0 || r.in !== 0 || start - r.t > 65) break;
      start = r.t;
    }
  }
  if (isOffline(t)) {
    return recent && last.t - start >= 30 ? ['No reply', 'er'] : ['Disconnected', 'er'];
  }
  if (isUp(t) && t.lossPct >= 5) return ['Degraded', 'wr'];
  if (!recent) return isUp(t) ? ['Online', 'ok'] : ['Waiting for data', 'muted'];
  if (last.t - start >= 30) return ['Send only · verify peer', 'wr'];
  if (!last.in && !last.out) return ['Idle', 'muted'];
  return isUp(t) ? ['Healthy', 'ok'] : ['Traffic observed', 'ok'];
}

// Only compare snapshots from the same process, never bridge a polling gap.
export function sampleCore(previous, current) {
  if (!current) return {};
  const old = previous?.live;
  const dt = (current.timestamp - old?.timestamp) / 1000;
  const fresh = { live: current, rates: [] };
  if (!old || current.started !== old.started || dt < 0 || dt > 30 ||
      current.sent < old.sent || current.received < old.received) return fresh;
  if (dt === 0) return previous;
  const rate = { t: current.timestamp / 1000, in: (current.received - old.received) / dt,
    out: (current.sent - old.sent) / dt };
  return { live: current, rates: [...previous.rates.slice(-29), rate] };
}