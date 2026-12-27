import { managementTargets } from '../lib/guardTargets.js';
import { reservedPorts } from '../api.js';
import { confirmBox } from './confirm.js';

export async function reviewTargets(ports) {
  if (!ports || !String(ports).trim()) return true;
  let protectedPorts = [22];
  let unknown = false;
  try {
    protectedPorts = [22, ...Object.keys((await reservedPorts()).protected || {}).map(Number)];
  } catch { unknown = true; }
  const matches = managementTargets(ports, protectedPorts);
  if (!matches.length && !unknown) return true;
  return confirmBox({
    title: 'Review forwarding targets',
    body: (unknown ? 'The local protection list could not be read. ' : '') +
      (matches.length ? 'Destination ports ' + matches.join(', ') + ' match local management ports. ' : '') +
      'Verify the destination on the other server. Forwarding SSH or the panel can expose administrative access.',
    go: 'Forward intentionally', danger: true, defaultNo: true,
  });
}