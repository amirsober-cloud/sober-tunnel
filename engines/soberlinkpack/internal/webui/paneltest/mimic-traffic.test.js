import { test } from 'node:test';
import assert from 'node:assert/strict';
import { formatMB, readTraffic, trafficChart } from '../panel/js/lib/mimic-traffic.js';

const M = 1024 * 1024;
const empty = () => ({ previous: null, samples: [] });
const snap = (timestamp, sent, received, started=1) => ({timestamp,sent,received,started});

test('rates use byte deltas over the actual sample interval and display MB/s', () => {
  const a=snap(10000,M,2*M), b=snap(12000,5*M,8*M);
  const state=readTraffic(readTraffic(empty(),a,10000),b,12000);
  assert.deepEqual(state.samples,[{t:12000,sent:2*M,received:3*M}]);
  assert.equal(formatMB(state.samples[0].sent), (2).toLocaleString(undefined,{minimumFractionDigits:2,maximumFractionDigits:2}));
  assert.equal(readTraffic(state,b,12001),state);
  assert.equal(b.sent,5*M);
});

test('stopped, restarted, reset or missing samples do not display stale rates', () => {
  const state=readTraffic(readTraffic(empty(),snap(10000,0,0),10000),snap(12000,M,M),12000);
  for (const [data,now] of [[snap(12000,M,M),18000],[null,13000],[snap(14000,2*M,2*M,2),14000],
    [snap(14000,0,0),14000],[snap(18000,2*M,2*M),18000]]) {
    assert.deepEqual(readTraffic(state,data,now).samples,[]);
  }
});

test('chart keeps two minutes of real readings, two theme-matched lines and no fake points', () => {
  let state=empty();
  for(let i=0;i<=70;i++)state=readTraffic(state,snap(10000+i*2000,i*M,i*2*M),10000+i*2000);
  assert.equal(state.samples.length,60);
  assert.ok(state.samples[0].t>=state.samples.at(-1).t-120000);
  const chart=trafficChart(state.samples);
  assert.match(chart,/MB\/s/);
  assert.match(chart,/var\(--sc1\)/);
  assert.match(chart,/var\(--sc2\)/);
  assert.equal((chart.match(/class="mimic-chart-line"/g)||[]).length,2);
  assert.doesNotMatch(chart,/NaN|Infinity/);
  assert.match(trafficChart([]),/Waiting/);
});
