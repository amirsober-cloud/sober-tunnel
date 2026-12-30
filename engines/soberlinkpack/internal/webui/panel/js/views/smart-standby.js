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
      let lastRequest = null;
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
        show('side');
      }));
      q('[data-smart-side-back]').addEventListener('click', () => { if (!pending) show('direction'); });
      root.querySelectorAll('[data-smart-side]').forEach(button => button.addEventListener('click', async () => {
        if (pending) return;
        const side = button.dataset.smartSide;
        const sideError = q('[data-smart-side-error]');
        sideError.textContent = '';
        pending = true;
        try {
          const tunnels = await api.tunnels();
          if (!root.isConnected) return;
          const select = side === 'server' ? primary : q('[data-smart-peer]');
          select.replaceChildren(new Option('Select the existing Reverse WSS ' + side, ''));
          for (const t of tunnels) {
            if (t.direction === 'direct' || t.role !== side || String(t.transport).toLowerCase() !== 'wss') continue;
            select.add(new Option(t.name, t.name));
          }
          if (side === 'server') {
            error.textContent = select.options.length > 1 ? '' : 'No saved Reverse WSS server is available.';
            show('details');
          } else {
            q('[data-smart-import-error]').textContent = select.options.length > 1 ? '' : 'No saved Reverse WSS client is available.';
            show('import');
          }
        } catch (e) {
          if (root.isConnected) sideError.textContent = 'Could not load saved tunnels: ' + e.message;
        } finally { pending = false; }
      }));
      q('[data-smart-back]').addEventListener('click', () => { if (!pending) show('side'); });
      q('[data-smart-import-back]').addEventListener('click', () => { if (!pending) show('side'); });
      q('[data-smart-back-details]').addEventListener('click', () => { if (!pending) show('details'); });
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
          lastRequest = payload;
          q('[data-smart-review-notice]').textContent = plan.notice;
          show('review');
        } catch (e) { if (root.isConnected) error.textContent = e.message; }
        finally { pending=false; reviewButton.disabled=false; }
      });
      const displayDraft = (draft) => {
        if (draft.state !== 'draft_only' || draft.activationReady !== false || !draft.pairId) throw new Error('Unexpected draft state');
        q('[data-smart-saved-info]').textContent = 'Pair ID: ' + draft.pairId + ' · ' + draft.localRole +
          ' · ' + draft.backupTarget + ' · No tunnel or service has been activated.';
        q('[data-smart-export]').hidden = !draft.setupLink;
        q('[data-smart-export-link]').value = draft.setupLink || '';
        q('[data-smart-link]').value = '';
        show('saved');
      };
      const saveButton = q('[data-smart-save]');
      saveButton.addEventListener('click', async () => {
        if (pending || !lastRequest) return;
        pending = true; saveButton.disabled = true;
        q('[data-smart-save-error]').textContent = '';
        try {
          const draft = await api.smartStandbySaveDraft(lastRequest);
          if (root.isConnected) displayDraft(draft);
        } catch (e) { if (root.isConnected) q('[data-smart-save-error]').textContent = e.message; }
        finally { pending = false; saveButton.disabled = false; }
      });
      const importButton = q('[data-smart-import]');
      importButton.addEventListener('click', async () => {
        if (pending) return;
        const name = q('[data-smart-peer]').value, link = q('[data-smart-link]').value.trim();
        const notice = q('[data-smart-import-error]');
        if (!name || !link) { notice.textContent = 'Select the saved primary client and paste its encrypted link.'; return; }
        notice.textContent = ''; pending = true; importButton.disabled = true;
        try {
          const draft = await api.smartStandbyImportDraft({name,link});
          if (root.isConnected) displayDraft(draft);
        } catch (e) { if (root.isConnected) notice.textContent = e.message; }
        finally { pending=false; importButton.disabled=false; }
      });
    }
  });
}
