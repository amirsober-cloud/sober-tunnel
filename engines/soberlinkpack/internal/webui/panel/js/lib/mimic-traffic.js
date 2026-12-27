// Only the presentation uses MB; the API and stored counters remain in bytes.
const MB = 1024 * 1024;
const WINDOW_MS = 120000;
export const formatMB = value => (value / MB).toLocaleString(undefined, {
  minimumFractionDigits: 2, maximumFractionDigits: 2,
});

export function readTraffic(state, data, now = Date.now()) {
  const fresh = data && Number.isFinite(data.timestamp) &&
    now - data.timestamp >= -5000 && now - data.timestamp < 5000 &&
    Number.isFinite(data.sent) && Number.isFinite(data.received) &&
    data.sent >= 0 && data.received >= 0;
  if (!fresh) return { previous: null, samples: [], fresh: false };
  const prev = state.previous;
  if (!prev || data.started !== prev.started || data.timestamp < prev.timestamp ||
      data.sent < prev.sent || data.received < prev.received ||
      data.timestamp - prev.timestamp > 5000) {
    return { previous: data, samples: [], fresh: true };
  }
  if (data.timestamp === prev.timestamp) return state;
  const seconds = (data.timestamp - prev.timestamp) / 1000;
  const sample = { t: data.timestamp, sent: (data.sent - prev.sent) / seconds,
    received: (data.received - prev.received) / seconds };
  const samples = [...state.samples, sample]
    .filter(p => p.t >= data.timestamp - WINDOW_MS).slice(-60);
  return { previous: data, samples, fresh: true };
}

// Overview receives aggregate counters in the shared stats poll. Unlike the
// instance endpoint, they have no sample timestamp of their own. Only sample
// once per stats response (other store events can repaint the overview).
export function readFleetTraffic(state, stats, now = Date.now()) {
  const cam = stats?.camouflage;
  if (!cam || !Number.isFinite(cam.sent) || !Number.isFinite(cam.received) ||
      cam.sent < 0 || cam.received < 0 || !cam.running) {
    return { previous: null, samples: [], stats, cam };
  }
  if (stats === state.stats) return state;
  const previous = state.previous;
  const next = { t: now, sent: cam.sent, received: cam.received,
    total: cam.total, running: cam.running };
  if (!previous || next.total !== previous.total || next.running !== previous.running ||
      next.sent < previous.sent || next.received < previous.received ||
      now <= previous.t || now - previous.t > 15000) {
    return { previous: next, samples: [], stats, cam };
  }
  const dt = (now - previous.t) / 1000;
  const sample = { t: now, sent: (next.sent - previous.sent) / dt,
    received: (next.received - previous.received) / dt };
  const samples = [...state.samples, sample]
    .filter(p => p.t >= now - WINDOW_MS).slice(-60);
  return { previous: next, samples, stats, cam };
}

const SERIES = [
  { key: 'received', name: 'Received', colour: 'var(--sc1)' },
  { key: 'sent', name: 'Sent', colour: 'var(--sc2)' },
];

function linePath(points) {
  let path = 'M' + points[0].join(' ');
  for (let i = 1; i < points.length; i++) {
    const [x0, y0] = points[i - 1], [x1, y1] = points[i];
    const mid = (x0 + x1) / 2;
    // Horizontal control points smooth the curve without inventing peaks.
    path += ` C${mid} ${y0},${mid} ${y1},${x1} ${y1}`;
  }
  return path;
}

export function trafficChart(samples, id = 'mimic') {
  if (samples.length < 2) return '<p class="mimic-traffic-empty">Waiting for traffic samples…</p>';
  const w = 680, h = 160, top = 8, bottom = 150;
  const max = Math.max(MB / 100, ...samples.flatMap(p => [p.sent, p.received]));
  const end = samples.at(-1).t, start = Math.max(samples[0].t, end - WINDOW_MS);
  const span = Math.max(1, end - start);
  const x = t => Math.max(0, (t - start) / span * w);
  const timeLabel = ms => ms >= 60000 ? (ms / 60000).toFixed(1).replace(/\.0$/, '') + ' min ago' : Math.round(ms / 1000) + ' sec ago';
  const y = v => bottom - v / max * (bottom - top);
  const ticks = [1, .75, .5, .25, 0];
  const grid = ticks.map(f => `<line x1="0" y1="${y(max*f)}" x2="${w}" y2="${y(max*f)}" class="mimic-grid"/>`).join('');
  const defs = SERIES.map(s => `<linearGradient id="${id}-grad-${s.key}" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="${s.colour}" stop-opacity=".4"/><stop offset="100%" stop-color="${s.colour}" stop-opacity="0"/></linearGradient>`).join('');
  const bands = SERIES.map(s => {
    const points = samples.map(p => [x(p.t), y(p[s.key])]);
    const line = linePath(points);
    return `<path stroke="none" fill="url(#${id}-grad-${s.key})" d="${line} L${w} ${bottom} L${points[0][0]} ${bottom} Z"/><path class="mimic-chart-line" fill="none" stroke="${s.colour}" d="${line}"/>`;
  }).join('');
  return `<div class="mimic-chart-body"><div class="mimic-chart-axis">${ticks.map(f => `<span>${formatMB(max*f)}</span>`).join('')}</div><svg viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="Received and sent traffic in MB/s"><defs>${defs}</defs>${grid}${bands}</svg></div><div class="mimic-chart-times"><span>${timeLabel(span)}</span><span>${timeLabel(span/2)}</span><span>Latest</span></div>`;
}
