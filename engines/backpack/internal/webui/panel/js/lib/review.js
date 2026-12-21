// Only these public settings are shown. Never stringify a whole configuration.
export function planReview(plan, tunnels = []) {
  const values = [
    ['Name', plan.name || 'Automatic'], ['Transport', plan.kind || plan.carrier || plan.transport],
    ['Side', plan.side || plan.role], ['Preset', plan.preset],
    ['Tunnel port', plan.tunnelPort || plan.port], ['Forwarding', plan.ports]
  ].filter(([,v]) => ['string','number'].includes(typeof v) && v !== '');
  const warnings = [];
  if (plan.name && tunnels.some(t=>t.name===plan.name)) warnings.push('This name is already in use.');
  const port = Number(plan.tunnelPort || plan.port || 0);
  if (port && (!Number.isInteger(port) || port < 1 || port > 65535)) warnings.push('Port must be between 1 and 65535.');
  if (port && plan.role === 'server' && tunnels.some(t=>t.role==='server' && Number(t.tunnelPort)===port))
    warnings.push('Another server tunnel uses this port. Check its address and transport.');
  return {values,warnings};
}

export function fastest(rows, key, low=false) {
  return rows.filter(r=>r.status==='ok' && Number.isFinite(r[key]) && r[key]>0)
    .sort((a,b)=>low ? a[key]-b[key] : b[key]-a[key])[0];
}

export function changes(before, after) {
  return [...new Set([...Object.keys(before),...Object.keys(after)])]
    .filter(k=>JSON.stringify(before[k])!==JSON.stringify(after[k]));
}
