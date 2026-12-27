import { healthRow } from './link-health.js';
import { sampleCore } from '../lib/linkHealth.js';
import { esc } from '../lib/dom.js';
import * as api from '../api.js';

// Mounted inside Tunnels, alongside the existing transport cards.
export function mountMimicFleet(host) {
  let closed=false,timer;
  const history = new Map();
  function liveRow(item) {
    const live = item.active && item.live && item.live.ageMs >= 0 && item.live.ageMs < 15000 ? item.live : null;
    const sample = sampleCore(history.get(item.name), live);
    history.set(item.name, sample);
    return healthRow({name:item.name, hub:live?.hub, failed:item.failed, staleCore:!!(item.active && item.live && !live), state:item.active ? 'unknown' : 'stopped', rates:sample.rates},
      live ? live.timestamp / 1000 : Date.now()/1000);
  }
  async function load() {
    try {
      const items=await api.mimicInstances();if(closed)return;
      const names = new Set(items.map(i => i.name));
      for (const name of history.keys()) if (!names.has(name)) history.delete(name);
      host.innerHTML=`<div class="sech2"><h3>Camouflage</h3><span>${items.length}</span><span class="sp"></span><a class="sb primary" href="#/tunnels/camouflage">Add camouflage tunnel</a></div>`+
        (items.length?'<div class="mimic-fleet">'+items.map(i=>`<a class="tl-card" href="#/tunnels/camouflage?name=${encodeURIComponent(i.name)}">${liveRow(i)}<p>${esc(i.role)} · ${i.active?'Running':'Stopped'}</p><span>Manage · Pairing · Tests · x-ui</span></a>`).join('')+'</div>':'<p>Create an Iran SOCKS5 hub or a foreign exit from Add tunnel.</p>');
    }catch(e){if(!closed)host.textContent='Camouflage: '+e.message;}
    if(!closed)timer=setTimeout(load,10000);
  }
  load();return()=>{closed=true;clearTimeout(timer);};
}
