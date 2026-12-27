export function periodRows(report, period, calendar = 'gregory') {
  const date = new Date(report.today + 'T00:00:00Z');
  const persian = calendar === 'persian';
  if (period === 'week') {
    const first = persian ? 6 : 1;
    date.setUTCDate(date.getUTCDate() - (date.getUTCDay()+7-first)%7);
  }
  if (period === 'month') {
    const day = persian ? Number(new Intl.DateTimeFormat('en-US-u-ca-persian-nu-latn', {
      day:'numeric', timeZone:'UTC',
    }).format(date)) : date.getUTCDate();
    date.setUTCDate(date.getUTCDate()+1-day);
  }
  if (period === '30') date.setUTCDate(date.getUTCDate()-29);
  const start = date.toISOString().slice(0,10);
  return report.rows.map(({engine,name,days}) => {
    let sent=0, received=0, total=0, samples=0, split=true;
    for (const [day,d] of Object.entries(days || {})) {
      if (day < start || day > report.today) continue;
      samples++;
      total += d.total;
      sent += d.sent;
      received += d.received;
      if (d.total !== d.sent+d.received) split=false;
    }
    return {engine,name,sent,received,total,samples,split};
  }).sort((a,b) => b.total-a.total || b.samples-a.samples);
}

export function chartTotals(report) {
  const sums = new Map();
  for (const row of report.rows) {
    for (const [day,d] of Object.entries(row.days || {})) {
      sums.set(day,(sums.get(day)||0)+d.total);
    }
  }
  return sums;
}
