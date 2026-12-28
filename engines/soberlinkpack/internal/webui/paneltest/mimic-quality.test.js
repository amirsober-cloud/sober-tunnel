import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { readQuality, qualityHTML, overviewQuality } from '../panel/js/lib/mimic-quality.js';
import { esc } from '../panel/js/lib/dom.js';

const at=100000;
const pool=(active,min=1)=>({active,min,draining:0,fresh_weak:0,admission_ok:1,admission_failed:0,empty_episodes:0,recoveries:0});
const snapshot=()=>({timestamp:at,hub:{nodes:1,offline:0,quality:{taken:at,nodes:[{alias:'<img onerror=alert(1)>',tcp:pool(0),udp:pool(1)}],tcp_unavailable:1,udp_unavailable:0,fresh_weak:0}}});

test('one live UDP pipe cannot hide empty TCP pool',()=>{
  const q=readQuality(snapshot(),at);
  assert.ok(q);
  const html=qualityHTML(q,esc);
  assert.match(html,/TCP unavailable nodes: 1/);
  assert.match(html,/TCP<\/strong> <span[^>]+>Unavailable/);
  assert.match(html,/UDP<\/strong> <span[^>]+>Active/);
  assert.match(html,/UDP unavailable nodes: 0/);
  assert.doesNotMatch(html,/<img|0\.0 ms|NaN|Infinity/);
  assert.match(html,/&lt;img/);
});

test('unknown, stale, inconsistent and older metrics never show healthy',()=>{
  const s=snapshot();
  assert.equal(readQuality({timestamp:at,hub:{nodes:1,offline:0}},at),null);
  assert.equal(readQuality(s,at+5001),null);
  s.hub.quality.taken=at-21000;
  assert.equal(readQuality(s,at),null);
  s.hub.quality.taken=at;
  s.hub.quality.tcp_unavailable=0;
  assert.equal(readQuality(s,at),null);
  assert.match(qualityHTML(null,esc),/Quality unavailable/);
  assert.equal(overviewQuality(null),'Pool quality unavailable');
});

test('the real panel and overview consume quality separately from traffic',()=>{
  const tools=readFileSync(new URL('../panel/js/views/mimic-tools.js',import.meta.url),'utf8');
  const overview=readFileSync(new URL('../panel/js/views/overview.js',import.meta.url),'utf8');
  assert.match(tools,/id="mimic-quality-content"/);
  assert.match(tools,/qualityHTML\(readQuality\(data\),\s*esc\)/);
  assert.match(overview,/id="ovCamQuality"/);
  assert.match(overview,/overviewQuality\(state.error\s*\?\s*null\s*:\s*cam.quality\)/);
});
