// The report is local metadata, not proof that the path is usable.
export function directPrerequisiteSummary(report) {
  const state = value => value === 'present' || value === 'missing' ? value :
    value === 'not_character_device' ? 'not a character device' : 'unknown';
  const r = report?.os === 'linux' ? report : {};
  return 'Panel process: CAP_NET_ADMIN ' + state(r.netAdmin) +
    '; CAP_NET_RAW ' + state(r.netRaw) + '; TUN device ' + state(r.tun) +
    '. Service permissions, provider authorization and end-to-end path remain unverified. ' +
    'Experimental setup requires a locally assigned IPv4 and an authorized peer.';
}
