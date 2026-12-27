import test from 'node:test';
import assert from 'node:assert/strict';
import { classifyLink, sampleCore } from '../panel/js/lib/linkHealth.js';
import { healthRow, paintHealth } from '../panel/js/ui/link-health.js';

const rates = [10, 40, 70].map(t => ({t, in:0, out:100}));
test('one-way traffic alone does not mean disconnected', () => {
  assert.equal(classifyLink({state:'online',rates},70)[1], 'wr');
  assert.equal(classifyLink({state:'offline',rates},70)[0], 'No reply');
  assert.equal(classifyLink({state:'offline',rates},300)[0], 'Disconnected');
  assert.equal(classifyLink({state:'stopped',rates},70)[0], 'Stopped');
  assert.equal(classifyLink({state:'online',rates:[{t:70,in:0,out:0}]},70)[0], 'Idle');
  assert.equal(classifyLink({state:'online',rates,lossPct:10},70)[0], 'Degraded');
  assert.equal(classifyLink({state:'online',rates:[...rates,{t:80,in:2,out:2}]},80)[0], 'Healthy');
});
test('core sampling handles restarts, resets, stale and duplicate snapshots', () => {
  const snapshot = {sent:1000,received:100,started:1,timestamp:1000};
  const first = sampleCore(null,snapshot);
  const next = {...snapshot,sent:2000,received:300,timestamp:11000};
  const second = sampleCore(first,next);
  assert.deepEqual(second.rates,[{t:11,in:20,out:100}]);
  assert.equal(sampleCore(second,next),second);
  for (const change of [{started:2},{sent:0},{received:1},{timestamp:51000}]) {
    assert.deepEqual(sampleCore(second,{...next,...change}).rates,[]);
  }
  assert.deepEqual(sampleCore(second,null),{});
  let history = first;
  for(let i=1;i<90;i++) history=sampleCore(history,{...snapshot,timestamp:1000+i*10000});
  assert.equal(history.rates.length,30);
});
test('health rendering escapes labels and shows both series', () => {
  const html = healthRow({name:'<img>',rates,state:'online'},70);
  assert.ok(!html.includes('<img>'));
  assert.equal(html.split('<polyline').length,3);
  assert.ok(!html.includes('NaN'));
});
import { managementTargets } from '../panel/js/lib/guardTargets.js';
test('management target warning follows the destination including IPv6 and ranges', () => {
  assert.deepEqual(managementTargets('22=8080,2022=[::1]:22,7000-7002=7776-7778',[22,2022,7777]),[22,7777]);
  assert.deepEqual(managementTargets('2022=127.0.0.1:8888',[22,2022]),[]);
});
test('a stale publisher is distinct from a quiet link and reconnects are visible', () => {
  assert.equal(classifyLink({staleCore:true},100)[0], 'Metrics stale');
  const section = {}, summary = {};
  const root = {open:true,querySelector:n => n === 'summary' ? summary : section};
  const item = {name:'exit',state:'offline'};
  paintHealth(root,[item],false);
  assert.match(section.innerHTML,/Disconnected/);
  paintHealth(root,[{...item,state:'online'}],false);
  assert.match(section.innerHTML,/Reconnected/);
  assert.doesNotMatch(section.innerHTML,/Disconnected/);
});
test('a running hub with zero exits is not presented as idle', () => {
  assert.deepEqual(classifyLink({hub:{nodes:2,offline:2}},100), ['All exits offline','er']);
  assert.deepEqual(classifyLink({hub:{nodes:2,offline:1}},100), ['Some exits offline','wr']);
  assert.deepEqual(classifyLink({failed:true,state:'stopped'},100), ['Service failed','er']);
});