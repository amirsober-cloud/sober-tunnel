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
 assert.match(src,/availableFallbacks\(settings, primary.value, selected\)/);
 assert.match(src,/!direct && \(fallbackCapable\(settings, t\)/);
 assert.match(src,/wireFallback\(root, settings\)/);
 assert.match(src,/settings = await api.tunnelSettings\(name\);[\s\S]{0,220}catch \(e\) \{ oops\(e\); close\(\); return; \}/);
 assert.doesNotMatch(src,/const fallbackTransports = \[/);
});
