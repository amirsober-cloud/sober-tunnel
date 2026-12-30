import * as api from '../api.js';
import { openScreen } from '../ui/screen.js';

export function smartStandbyView() {
  openScreen('smart-standby', {
    bind: (root) => {
      const q = sel => root.querySelector(sel);
      const primary = q('[data-smart-primary]');
      const error = q('[data-smart-error]');
      const reviewButton = q('[data-smart-preview]');
      let direction = '';
      let pending = false;
      const show = step => root.querySelectorAll('[data-smart-step]').forEach(n => {
        n.hidden = n.dataset.smartStep !== step;
      });
      q('[data-smart-failover]').value = '10';
      q('[data-smart-failback]').value = '60';
      q('[data-smart-drain]').value = '20';
      root.querySelectorAll('[data-direction]').forEach(button => button.addEventListener('click', async () => {
        if (pending) return;
        direction = button.dataset.direction;
        q('[data-direction-notice]').textContent = '';
        if (direction === 'direct') {
          q('[data-direction-notice]').textContent = 'Direct requires separate lifecycle and service-ownership validation. No settings have been changed.';
          return;
        }
        pending = true;
        try {
          const tunnels = await api.tunnels();
          if (!root.isConnected) return;
          primary.replaceChildren(new Option('Select a saved Reverse WSS server', ''));
          for (const t of tunnels) {
            if (t.direction === 'direct' || t.role !== 'server' || String(t.transport).toLowerCase() !== 'wss') continue;
            primary.add(new Option(t.name, t.name));
          }
          error.textContent = primary.options.length > 1 ? '' : 'No saved Reverse WSS server is available.';
          show('details');
        } catch (e) {
          if (root.isConnected) q('[data-direction-notice]').textContent = 'Could not load saved tunnels: ' + e.message;
        } finally { pending = false; }
      }));
      q('[data-smart-back]').addEventListener('click', () => { if (!pending) show('direction'); });
      q('[data-smart-back-details]').addEventListener('click', () => show('details'));
      const integer = key => Number(q('[data-smart-' + key + ']').value);
      reviewButton.addEventListener('click', async () => {
        if (pending) return;
        error.textContent = '';
        if (!primary.value || !q('[data-smart-port]').value) {
          error.textContent = 'Select the primary and enter a backup control port.';
          return;
        }
        const payload = {
          name: primary.value, direction, backupTransport: q('[data-smart-transport]').value,
          backupPort: integer('port'), failoverSeconds: integer('failover'),
          failbackSeconds: integer('failback'), drainSeconds: integer('drain')
        };
        if (Object.values(payload).some(v => typeof v === 'number' && !Number.isSafeInteger(v))) {
          error.textContent = 'Ports and delays must be whole numbers.';
          return;
        }
        pending = true;
        reviewButton.disabled = true;
        try {
          const plan = await api.smartStandbyPreview(payload);
          if (!root.isConnected) return;
          if (plan.state !== 'preview_only' || plan.activationReady !== false) throw new Error('Unexpected preview state');
          const summary = q('[data-smart-summary]');
          summary.replaceChildren();
          const fields = [
            ['Direction', plan.direction], ['Primary', plan.primaryName + ' · ' + plan.primaryTransport],
            ['Primary control', plan.primaryBind], ['Backup control', plan.backupBind + ' · ' + plan.backupTransport],
            ['Identical service mappings', plan.servicePorts.join(', ')],
            ['Failover', plan.failoverSeconds + ' s'], ['Failback', plan.failbackSeconds + ' s'],
            ['Drain', plan.drainSeconds + ' s']
          ];
          for (const [label, value] of fields) {
            const dt=document.createElement('dt'), dd=document.createElement('dd');
            dt.textContent=label; dd.textContent=value; summary.append(dt,dd);
          }
          q('[data-smart-review-notice]').textContent = plan.notice;
          show('review');
        } catch (e) { if (root.isConnected) error.textContent = e.message; }
        finally { pending=false; reviewButton.disabled=false; }
      });
    }
  });
}
