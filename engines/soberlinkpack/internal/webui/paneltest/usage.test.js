import test from 'node:test';
import assert from 'node:assert/strict';
import { periodRows, chartTotals } from '../panel/js/lib/usage.js';

const day = {sent:2,received:3,total:5};
const report = {today:'2026-12-21',rows:[
  {engine:'BackPack',name:'one',days:{'2026-12-20':day,'2026-12-21':day,'2026-11-30':day}},
  {engine:'Camouflage',name:'one',days:{'2026-12-21':{sent:1,received:0,total:9}}},
  {engine:'Camouflage',name:'idle',days:null},
]};
test('calendar periods use Monday and UTC month boundaries',()=>{
  const volume=period=>periodRows(report,period).reduce((sum,r)=>sum+r.total,0);
  assert.deepEqual(['today','week','month','30'].map(volume),[14,14,19,24]);
  assert.equal(chartTotals(report).get(report.today),14);
});
test('legacy totals, missing data and identical tunnel names remain distinct',()=>{
  const rows=periodRows(report,'today');
  assert.equal(rows[0].split,false);
  assert.equal(rows[1].sent,2);
  assert.equal(rows[1].received,3);
  assert.equal(rows[2].samples,0);
});
test('Persian weeks start Saturday and Farvardin starts on Nowruz',()=>{
  const data={today:'2024-03-20',rows:[{days:{'2024-03-15':day,'2024-03-16':day,'2024-03-19':day,'2024-03-20':day}}]};
  assert.equal(periodRows(data,'month','persian')[0].total,5);
  assert.equal(periodRows(data,'week','persian')[0].total,15);
});