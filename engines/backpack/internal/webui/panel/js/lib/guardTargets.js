export function managementTargets(mappings, protectedPorts) {
  const targets = new Set();
  for (const spec of String(mappings || '').split(/[,\s]+/)) {
    const target = spec.split('=').at(-1).split(':').at(-1);
    const match = /^(\d+)(?:-(\d+))?$/.exec(target);
    if (!match) continue;
    for (const port of protectedPorts) {
      if (port >= +match[1] && port <= +(match[2] || match[1])) targets.add(port);
    }
  }
  return [...targets];
}