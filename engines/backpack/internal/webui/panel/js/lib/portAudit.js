import { portAudit } from '../api.js';

import { filterPorts } from './filterPorts.js';

export function mountPorts(root) {
  root.innerHTML = `
    <div class="pa-controls"><strong>Port owners & firewall rules</strong>
      <button type="button" class="tl-btn solid">Scan this server</button></div>
    <p>Read-only snapshot of local listeners and tagged tunnel rules. Stopped services can leave temporary gaps. Verify before cleanup.</p>
    <div class="pa-controls" hidden>
      <input type="search" aria-label="Filter ports" placeholder="Port, PID, service or address">
      <label><input type="checkbox"> Needs review only</label>
    </div>
    <p role="status"></p>
    <div class="pa-scroll" hidden><table><thead><tr><th>Socket / rule</th><th>Endpoint</th><th>Owner</th><th>Needs review</th></tr></thead><tbody></tbody></table></div>`;
  const button = root.querySelector('button');
  const search = root.querySelector('[type=search]');
  const review = root.querySelector('[type=checkbox]');
  const status = root.querySelector('[role=status]');
  const body = root.querySelector('tbody');
  const scroll = root.querySelector('.pa-scroll');
  let report;
  function render() {
    if (!report) return;
    const rows = filterPorts(report.Rows, search.value, review.checked);
    const count = report.Rows.filter(r => r.Review).length;
    status.textContent = [rows.length + ' of ' + report.Rows.length + ' shown', count + ' need review', ...report.Warnings].join(' · ');
    body.replaceChildren();
    for (const row of rows) {
      const tr = body.insertRow();
      for (const field of [row.Kind, row.Endpoint, row.Owner, row.Review]) {
        tr.insertCell().textContent = field || '—';
      }
      if (row.Review) tr.className = 'pa-review';
    }
    scroll.hidden = !rows.length;
  }
  search.oninput = review.onchange = render;
  button.onclick = async () => {
    button.disabled = true;
    report = null;
    scroll.hidden = search.parentElement.hidden = true;
    status.textContent = 'Scanning…';
    try {
      report = await portAudit();
      search.parentElement.hidden = false;
      render();
    } catch (err) {
      status.textContent = err.message || 'Scan unavailable';
    } finally {
      button.disabled = false;
    }
  };
}