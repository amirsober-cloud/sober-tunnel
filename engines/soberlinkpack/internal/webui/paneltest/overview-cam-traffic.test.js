import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { readFleetTraffic, trafficChart, formatMB } from '../panel/js/lib/mimic-traffic.js';

const M=1024*1024;
const stats=(sent,received,running=1,total=1)=>({camouflage:{sent,received,running,total}});
const empty=()=>({previous:null,samples:[]});

test('overview samples only fresh stats responses, not other store repaints',()=>{
  let state=readFleetTraffic(empty(),stats(M,2*M),10000);
  const response=stats(5*M,14*M);
  state=readFleetTraffic(state,response,14000);
  assert.deepEqual(state.samples,[{t:14000,sent:M,received:3*M}]);
  assert.equal(readFleetTraffic(state,response,16000),state);
  assert.equal(formatMB(state.samples[0].received), (3).toLocaleString(undefined,{minimumFractionDigits:2,maximumFractionDigits:2}));
  assert.equal(response.camouflage.sent,5*M);
});

test('overview clears old rates after core stop, fleet changes, counters reset or lost poll',()=>{
  let state=readFleetTraffic(empty(),stats(0,0),10000);
  state=readFleetTraffic(state,stats(M,M),14000);
  for(const [response,now] of [[null,16000],[stats(M,M,0),16000],[stats(M,M,1,2),18000],
    [stats(0,0),18000],[stats(2*M,2*M),30000]]){
    assert.deepEqual(readFleetTraffic(state,response,now).samples,[]);
  }
});

test('overview chart fills chart width from the first two readings, with MB/s and shared palette',()=>{
  const markup=trafficChart([{t:10000,sent:M,received:2*M},{t:14000,sent:2*M,received:M}],'ov-cam');
  assert.match(markup,/aria-label="Received and sent traffic in MB\/s"/);
  assert.match(markup,/id="ov-cam-grad-received"/);
  assert.match(markup,/M0 /);
  assert.match(markup,/680 /);
  assert.match(markup,/4 sec ago/);
  assert.doesNotMatch(markup,/NaN|Infinity|Orange: sent/);
});

test('the real overview card, not just the instance page, uses the new chart',()=>{
  const src=readFileSync(new URL('../panel/js/views/overview.js',import.meta.url),'utf8');
  assert.match(src,/id="ovCamTraffic"/);
  assert.match(src,/id="ovCamChart"/);
  assert.match(src,/id="ovCamRxRate"/);
  assert.match(src,/id="ovCamTxRate"/);
  assert.match(src,/readFleetTraffic\(camTraffic,state.error\?null:state.stats\)/);
  assert.match(src,/trafficChart\(camTraffic.samples,'ov-cam'\)/);
  assert.match(src,/formatMB\(rate\[key\]\)\s*\+\s*' MB\/s'/);
  assert.doesNotMatch(src,/ovCamTx" fill=|Orange: sent|camSamples/);
});
