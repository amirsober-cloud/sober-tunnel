export function filterPorts(rows, query, review) {
  const needle = query.trim().toLowerCase();
  return rows.filter(row => (!review || row.Review) &&
    Object.values(row).join(' ').toLowerCase().includes(needle));
}
