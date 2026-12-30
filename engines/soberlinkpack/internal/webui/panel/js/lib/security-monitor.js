import * as api from '../api.js';
import { esc } from './dom.js';

// No timers and no request at mount. Only explicit Check/Refresh/Reveal uses
// the shared server-side 60-second cache, including across browser tabs.
export function bindSecurityMonitor(host) {
  host.classList.add('security-monitor');
  host.innerHTML = `<div class="security-monitor-head"><b>Security Monitor · Fail2Ban</b>
    <div><button type="button" class="btn2" data-sec-refresh>Check status</button>
    <button type="button" class="btn2" data-sec-reveal hidden>Show full IPs</button></div></div>
    <p class="hint">Read only · on demand · shared 60-second cache</p>
    <div data-sec-result aria-live="polite">Not checked yet.</div>`;
  const refresh=host.querySelector('[data-sec-refresh]');
  const reveal=host.querySelector('[data-sec-reveal]');
  const out=host.querySelector('[data-sec-result]');
  let busy=false,full=false;
  async function load(showFull) {
    if (busy) return;
    busy=true;refresh.disabled=true;reveal.disabled=true;
    out.textContent='Reading…';
    try {
      const r=await api.securityReport(showFull);
      if (!host.isConnected) return;
      full=showFull;
      const cards=(entries)=>`<div class="security-monitor-grid">${entries.map(([label,count])=>
        `<div><b>${esc(count ?? 'N/A')}</b><small>${esc(label)}</small></div>`).join('')}</div>`;
      const rows=(r.jails||[]).map(j=>`<details class="security-jail"><summary><b>${esc(j.name)}</b> · ${esc(j.banned??'N/A')} currently banned · ${esc(j.state||'unavailable')}</summary>
        <p>Total reported since jail start: ${esc(j.totalBanned??'N/A')}</p>
        ${j.listAvailable ? (j.addresses?.length ? `<div class="security-ip-list">${j.addresses.map(ip=>`<code>${esc(ip)}</code>`).join('')}</div>` : '<p>No addresses in returned list.</p>') : '<p>Address list unavailable.</p>'}
        ${j.truncated ? '<p>Partial list · maximum 50 addresses per jail.</p>' : ''}
        </details>`).join('');
      const labels={auth_failed:'Failed proof',replay_detected:'Replay',temporary_block:'Temporary block',failure_threshold:'Failure threshold',auth_throttled:'Throttled',unverified_peer:'Unverified peer'};
      const events=(r.recent||[]).map(x=>`<div class="arow"><div><b>${esc(labels[x.event]||x.event)} · ${esc(x.ip)}</b><small>${esc(x.last)} UTC · ${esc(x.realm)} · port ${esc(x.port)}</small></div><strong>×${esc(x.count)}</strong></div>`).join('');
      out.innerHTML=`<p><b>${r.fail2banOK?'Fail2Ban reachable':'Fail2Ban unavailable or not readable'}</b> · checked ${esc(r.jailsChecked||'—')} UTC</p>
        ${cards((r.jails||[]).map(j=>[j.name,j.banned]))}${rows}
        <p class="hint">Per-IP ban times and causes are not reported by this status snapshot. Missing/unavailable is not zero.</p>
        <details><summary>Tunnel security events (separate from active bans)</summary>
          ${r.journalOK?cards([['Failed proofs',r.failures],['Replays',r.replays],['Block events',r.blocks]])+
          '<p class="hint">Up to 1,000 recent tunnel entries over 24 hours; sampled and rate limited. Checked '+esc(r.checked)+' UTC.</p>'+events:'<p>Journal unavailable.</p>'}
        </details>`;
      reveal.hidden=false;reveal.textContent=full?'Mask IPs':'Show full IPs';
    } catch {
      out.textContent='Could not load the security report. Try again.';
      full=false;reveal.hidden=true;
    } finally {busy=false;refresh.disabled=false;reveal.disabled=false;refresh.textContent='Refresh';}
  }
  refresh.addEventListener('click',()=>load(false));
  reveal.addEventListener('click',()=>load(!full));
}
