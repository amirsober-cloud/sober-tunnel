import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { availableFallbacks, fallbackCapable } from '../panel/js/lib/fallback.js';
const settings = {fallbackOptions:{tcp:['wss','quic','kcp'],quic:['wss'],udp:[]}};
test('only API-approved choices; primary changes and duplicates update list',()=>{
 assert.deepEqual(availableFallbacks(settings,'tcp',['quic']),['wss','kcp']);
 assert.deepEqual(availableFallbacks(settings,'quic',[]),['wss']);
 assert.deepEqual(availableFallbacks(settings,'udp',[]),[]);
 assert.deepEqual(availableFallbacks({},'tcp',[]),[]);
});
test('legacy invalid chain stays visible but offers no new invalid values',()=>{
 assert.equal(fallbackCapable(settings,'udp'),false);
 assert.equal(fallbackCapable({...settings,fallbackTransports:['tcp']},'udp'),true);
 assert.deepEqual(availableFallbacks({...settings,fallbackTransports:['tcp']},'udp',['tcp']),[]);
});
test('real edit screen uses backend matrix, excludes direct and fails closed on failed settings read',()=>{
 const src=readFileSync(new URL('../panel/js/views/edit.js', import.meta.url),'utf8');
 assert.match(src,/availableFallbacks\(\s*settings\s*,\s*primary\.value\s*,\s*selected\s*\)/);
 assert.match(src,/!direct\s*&&\s*\(\s*fallbackCapable\(\s*settings\s*,\s*t\s*\)/);
 assert.match(src,/wireFallback\(\s*root\s*,\s*settings\s*\)/);
 assert.match(src,/settings\s*=\s*await\s+api\.tunnelSettings\(\s*name\s*\);[\s\S]{0,220}catch\s*\(\s*e\s*\)\s*\{\s*oops\(e\);\s*close\(\);\s*return;\s*\}/);
 assert.doesNotMatch(src,/const\s+fallbackTransports\s*=\s*\[/);
});
