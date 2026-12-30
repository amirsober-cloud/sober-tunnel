// Run beside check-native-panel.py inside its disposable container.
import { readFile, writeFile, readdir, stat } from 'node:fs/promises';
import { spawn } from 'node:child_process';
import assert from 'node:assert/strict';

const cfg=JSON.parse(await readFile('/etc/sober-tunnel/webui.json','utf8'));
// A stopped BackPack tunnel must still render and leave Add tunnel usable.
await writeFile('/etc/sober-tunnel/browser-wss.toml',
  '[client]\nremote_addr = "127.0.0.1:2055"\ntransport = "wssmux"\ntoken = "browser-fixture-0123456789abcdef"\nskip_optz = true\n',
  {mode:0o600});
const standbyFixture='[server]\nbind_addr = "127.0.0.1:29990"\ntransport = "wss"\ntoken = "standby-preview-test-secret-0123456789-abcdefghijk"\nports = ["29992=127.0.0.1:29993"]\ntls_cert = "/tmp/test-cert.pem"\ntls_key = "/tmp/test-key.pem"\nskip_optz = true\n';
await writeFile('/etc/sober-tunnel/browser-standby-primary.toml',standbyFixture,{mode:0o600});
const standbyPeer='[client]\nremote_addr = "127.0.0.1:29990"\ntransport = "wss"\ntoken = "standby-preview-test-secret-0123456789-abcdefghijk"\nskip_optz = true\n';
await writeFile('/etc/sober-tunnel/browser-standby-peer.toml',standbyPeer,{mode:0o600});
const origin=`http://127.0.0.1:${cfg.port}`, base=origin+'/'+cfg.base_path.replace(/^\/+|\/+$/g,'');
const chrome=spawn('chromium',['--headless=new','--no-sandbox','--disable-gpu','--disable-dev-shm-usage','--no-proxy-server','--remote-debugging-port=19222','--user-data-dir=/tmp/sober-native-browser','about:blank'],{stdio:'ignore'});
const sleep=ms=>new Promise(resolve=>setTimeout(resolve,ms));
let socket, seq=0;const waiting=new Map(), errors=[];
async function send(method,params={}) {
  const id=++seq;
  return new Promise((resolve,reject)=>{
    const timer=setTimeout(()=>{waiting.delete(id);reject(new Error('CDP timeout: '+method));},30000);
    waiting.set(id,{resolve:value=>{clearTimeout(timer);resolve(value);},reject});
    socket.send(JSON.stringify({id,method,params}));
  });
}
async function evaluate(expression) {
  const r=await send('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});
  if(r.exceptionDetails)throw new Error(r.exceptionDetails.exception?.description||r.exceptionDetails.text);
  return r.result?.value;
}
async function until(expression) {
  const deadline=Date.now()+30000;
  while(Date.now()<deadline){if(await evaluate(`Boolean(${expression})`))return;await sleep(200);}
  const state=await evaluate("JSON.stringify({route:location.hash,heading:document.querySelector('h1')?.textContent,notice:document.querySelector('#mimic-result')?.textContent})");
  throw new Error('UI condition timed out: '+expression+'; '+state+'; exceptions: '+errors.join(','));
}
try {
  let target;
  for(let n=0;n<100;n++){
    try {target=(await(await fetch('http://127.0.0.1:19222/json/list')).json()).find(t=>t.type==='page');if(target)break;}catch{}
    await sleep(200);
  }
  assert(target,'Chromium did not start');
  socket=new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve,reject)=>{socket.addEventListener('open',resolve,{once:true});socket.addEventListener('error',reject,{once:true});});
  socket.addEventListener('message',event=>{
    const message=JSON.parse(event.data);
    if(message.method==='Runtime.exceptionThrown')errors.push(message.params.exceptionDetails.exception?.description || message.params.exceptionDetails.text);
    const entry=waiting.get(message.id);if(!entry)return;waiting.delete(message.id);
    if(message.error)entry.reject(new Error(message.error.message));else entry.resolve(message.result);
  });
  await send('Page.enable');await send('Runtime.enable');
  await send('Emulation.setDeviceMetricsOverride',{width:1440,height:1100,deviceScaleFactor:1,mobile:false});
  const navigation=await send('Page.navigate',{url:base+'/login'});assert(!navigation.errorText,navigation.errorText);
  await until("document.querySelector('#pw')");
  await evaluate(`document.querySelector('#pw').value=${JSON.stringify(cfg.password)};document.querySelector('form').requestSubmit();true`);
  await until("document.querySelector('#panel') && !document.querySelector('#panel').hidden");
  await until("document.querySelector('#ovCamRate')?.textContent.includes('Camouflage cores running')");
  await until("document.querySelector('#ovUsageNote')?.textContent.includes('UTC') && document.querySelector('#ovRoutes')?.textContent.includes('browser-wss')");
  await evaluate("document.querySelector('#ovPersian').click();true");
  await until("document.querySelector('#ovUsageNote').textContent.includes('Saturday')");
  await evaluate("location.hash='/assistant';true");
  await until("document.querySelector('#asJson')?.textContent.includes('sober-tunnel')");
  assert(await evaluate("!document.querySelector('#asOpen').checked && !document.querySelector('#asJson').textContent.includes('--mcp-unmasked')"),'Assistant must start masked');
  await evaluate("location.hash='/analysis';true");
  await until("document.querySelector('#paHost') && document.querySelector('#paPort')");
  await evaluate("location.hash='/conntest';true");
  await until("document.querySelector('#ctMode [data-mode=gaming]')");
  await evaluate("document.querySelector('#ctMode [data-mode=gaming]').click();true");
  await until("!document.querySelector('#ctModeNote').hidden");
  await evaluate("location.hash='/tunnels';true");
  await until("document.querySelector('#mimic-fleet .sb')");
  await until("document.querySelector('[data-name=browser-wss] [data-act=edit]') && document.querySelector('[data-name=browser-wss] [data-do=restart]')");
  await evaluate("document.querySelector('[data-name=browser-wss] [data-act=more]').click();true");
  await until("document.querySelector('[data-name=browser-wss] .card-more.on [data-do=restart]')");
  await evaluate("document.querySelector('[data-name=browser-wss] [data-act=edit]').click();true");
  await until("location.hash.endsWith('/browser-wss/edit') && document.querySelector('.dlg .ttl input[name=name]')?.value==='browser-wss' && !document.querySelector('.dlg').classList.contains('priming')");
  // Real edit form, real API and persisted TOML; only one reverse fixture is
  // allowed to start via the disposable container's service stub.
  await until("!document.querySelector('[data-fallback-tab]').hidden && [...document.querySelector('#edit-fallback-choice').options].some(o=>o.value==='wss')");
  await evaluate("document.querySelector('[data-fallback-tab]').click();true");
  assert(await evaluate("[...document.querySelector('#edit-fallback-choice').options].every(o=>['','wss','quic','stealth'].includes(o.value))"),'Incompatible or duplicate standby offered');
  await evaluate(`(()=>{const choice=document.querySelector('#edit-fallback-choice');choice.value='wss';choice.dispatchEvent(new Event('change',{bubbles:true}));document.querySelector('[data-fallback-add]').click();const dwell=document.querySelector('[name=fallbackDwell]');dwell.value='10';dwell.dispatchEvent(new Event('input',{bubbles:true}));return true;})()`);
  assert(await evaluate("document.querySelector('[name=fallbackTransports]').value==='wss' && !document.querySelector('.dlg .primary').disabled"),'Standby selection did not reach the form');
  await evaluate("document.querySelector('.dlg .primary').click();true");
  await until("location.hash==='#/tunnels' && document.querySelector('[data-name=browser-wss] [data-act=edit]')");
  const persisted=await readFile('/etc/sober-tunnel/browser-wss.toml','utf8');
  assert(/fallback_transports\s*=\s*\[\s*"wss"\s*,?\s*\]/.test(persisted)&&/fallback_dwell\s*=\s*10/.test(persisted),'Standby not saved to the real tunnel file');
  await evaluate("document.querySelector('[data-name=browser-wss] [data-act=edit]').click();true");
  await until("document.querySelector('[name=fallbackTransports]')?.value==='wss' && document.querySelector('[name=fallbackDwell]')?.value==='10' && document.querySelector('[data-fallback-order] li')");
  await evaluate("document.querySelector('[data-fallback-tab]').click();true");
  assert(await evaluate("!document.querySelector('[data-fallback-order]').hidden && document.querySelector('[data-fallback-order] li').textContent.includes('wss') && !document.querySelector('#edit-fallback-choice option[value=wss]')"),'Reopening did not preserve the standby or exclude duplicates');
  console.log('FALLBACK_BROWSER_OK: compatible choice, real save, persisted TOML and reopen');
  await evaluate("location.hash='/tunnels';true");
  await until("location.hash==='#/tunnels' && document.querySelector('[data-name=browser-wss] [data-act=edit]')");
  await evaluate("document.querySelector('[data-act=add]').click();true");
  await until("document.querySelector('.mimic-engine-choice button')");
  await until("!document.querySelector('.mimic-engine-choice').closest('.dlg').classList.contains('priming')");
  // New independent Smart Fallback wizard: direction first; only qualified
  // Reverse WSS preview is accepted. No writes or restarts.
  await evaluate("document.querySelector('[data-smart-standby-open]').click();true");
  await until("document.querySelector('[data-smart-step=direction]') && !document.querySelector('[data-smart-step=direction]').hidden");
  await evaluate("document.querySelector('[data-direction=direct]').click();true");
  await until("document.querySelector('[data-direction-notice]').textContent.includes('separate lifecycle')");
  assert(await evaluate("document.querySelector('[data-smart-step=details]').hidden"),'Direct was incorrectly enabled');
  await evaluate("document.querySelector('[data-direction=reverse]').click();true");
  await until("!document.querySelector('[data-smart-step=side]').hidden");
  await evaluate("document.querySelector('[data-smart-side=server]').click();true");
  await until("!document.querySelector('[data-smart-step=details]').hidden && document.querySelector('[data-smart-primary] option[value=browser-standby-primary]')");
  await evaluate("document.querySelector('[data-smart-primary]').value='browser-standby-primary';document.querySelector('[data-smart-port]').value='29992';document.querySelector('[data-smart-preview]').click();true");
  await until("document.querySelector('[data-smart-error]').textContent.includes('conflicts with a forwarded service')");
  await evaluate("document.querySelector('[data-smart-port]').value='29991';document.querySelector('[data-smart-preview]').click();true");
  await until("!document.querySelector('[data-smart-step=review]').hidden && document.querySelector('[data-smart-summary]').textContent.includes('29992=127.0.0.1:29993')");
  assert(await evaluate("document.querySelector('[data-smart-review-notice]').textContent.includes('No configuration is saved') && !document.querySelector('.smart-standby').textContent.includes('standby-preview-test-secret')"),'Unsafe preview');
  assert.equal(await readFile('/etc/sober-tunnel/browser-standby-primary.toml','utf8'),standbyFixture,'Preview mutated primary config');
  // A second visit must start a fresh direction step, not keep a previous
  // review or attach an additional handler to the persistent page host.
  await evaluate("location.hash='/tunnels';true");
  await until("location.hash==='#/tunnels' && !document.querySelector('.smart-standby')");
  await evaluate("location.hash='/smart-standby';true");
  await until("document.querySelector('.smart-standby') && !document.querySelector('[data-smart-step=direction]').hidden");
  assert(await evaluate("document.querySelector('[data-smart-step=details]').hidden && document.querySelector('[data-smart-step=review]').hidden && !document.querySelector('[data-smart-summary]').textContent.trim() && document.querySelector('[data-smart-failover]').value==='10'"),'Previous wizard state leaked into reopened route');
  // Persist the independent server draft, transfer its encrypted link to
  // the existing peer, and prove neither primary configuration is rewritten.
  await evaluate("document.querySelector('[data-direction=reverse]').click();document.querySelector('[data-smart-side=server]').click();true");
  await until("!document.querySelector('[data-smart-step=details]').hidden && document.querySelector('[data-smart-primary] option[value=browser-standby-primary]')");
  await evaluate("document.querySelector('[data-smart-primary]').value='browser-standby-primary';document.querySelector('[data-smart-port]').value='29991';document.querySelector('[data-smart-preview]').click();true");
  await until("!document.querySelector('[data-smart-step=review]').hidden");
  await evaluate("document.querySelector('[data-smart-save]').click();true");
  await until("!document.querySelector('[data-smart-step=saved]').hidden && document.querySelector('[data-smart-export-link]').value.startsWith('sober-standby://draft/v1/')");
  await evaluate("window.__smartDraftLink=document.querySelector('[data-smart-export-link]').value;window.__smartPairInfo=document.querySelector('[data-smart-saved-info]').textContent;location.hash='/tunnels';true");
  await until("location.hash==='#/tunnels' && !document.querySelector('.smart-standby')");
  await evaluate("location.hash='/smart-standby';true");
  await until("document.querySelector('.smart-standby') && !document.querySelector('[data-smart-step=direction]').hidden");
  await evaluate("document.querySelector('[data-direction=reverse]').click();document.querySelector('[data-smart-side=client]').click();true");
  await until("!document.querySelector('[data-smart-step=import]').hidden && document.querySelector('[data-smart-peer] option[value=browser-standby-peer]')");
  await evaluate("document.querySelector('[data-smart-peer]').value='browser-standby-peer';document.querySelector('[data-smart-link]').value=window.__smartDraftLink;document.querySelector('[data-smart-import]').click();true");
  await until("!document.querySelector('[data-smart-step=saved]').hidden && document.querySelector('[data-smart-saved-info]').textContent.includes('127.0.0.1:29991')");
  assert(await evaluate("document.querySelector('[data-smart-saved-info]').textContent.split(' · ')[0]===window.__smartPairInfo.split(' · ')[0] && document.querySelector('[data-smart-export]').hidden"),'Draft pair IDs or peer projection mismatch');
  await evaluate("delete window.__smartDraftLink;delete window.__smartPairInfo;true");
  assert.equal(await readFile('/etc/sober-tunnel/browser-standby-primary.toml','utf8'),standbyFixture,'Draft changed server configuration');
  assert.equal(await readFile('/etc/sober-tunnel/browser-standby-peer.toml','utf8'),standbyPeer,'Import changed client configuration');
  const draftDir='/etc/sober-tunnel/smart-standby-drafts', draftFiles=await readdir(draftDir);
  assert.equal(draftFiles.length,2,'Expected two independent draft files');
  for(const name of draftFiles) assert.equal((await stat(draftDir+'/'+name)).mode & 0o777,0o600,'Draft file is not private');
  console.log('SMART_STANDBY_BROWSER_OK: direction first, collision rejected, service mapping preserved, fresh reopen, encrypted inactive pair saved; primary configs unchanged');
  await evaluate("location.hash='/tunnels';true");
  await until("location.hash==='#/tunnels' && document.querySelector('[data-act=add]')");
  await evaluate("document.querySelector('[data-act=add]').click();true");
  await until("document.querySelector('.mimic-engine-choice button')");
  await until("!document.querySelector('.mimic-engine-choice').closest('.dlg').classList.contains('priming')");
  await evaluate("document.querySelector('.mimic-engine-choice button').click();true");
  await until("document.querySelector('#mimic-fields [data-flag=public-ip]') && !document.querySelector('#mimic-operation').disabled");
  await evaluate(`(()=>{const f=document.querySelector('#mimic-form');const set=(n,v)=>f.querySelector('[data-flag="'+n+'"]').value=v;document.querySelector('#mimic-name').value='browser-preview-exit';set('mimics','tls');set('tls-port','18443');set('http-decoy-port','0');set('public-ip','203.0.113.10');f.requestSubmit();return true;})()`);
  await until("document.querySelector('#mimic-result').textContent.includes('Preview validated')");
  await evaluate(`(()=>{const op=document.querySelector('#mimic-operation');op.value='pairing';op.dispatchEvent(new Event('change'));document.querySelector('#mimic-fields [data-flag="public-ip"]').value='203.0.113.10';document.querySelector('#mimic-form').requestSubmit();return true;})()`);
  await until("document.querySelector('#mimic-result').textContent.includes('Pairing token exported')");
  await evaluate(`(()=>{window.__pairToken=document.querySelector('#mimic-output').textContent.trim();const op=document.querySelector('#mimic-operation');op.value='setup-iran';op.dispatchEvent(new Event('change'));document.querySelector('#mimic-name').value='browser-preview-hub';const f=document.querySelector('#mimic-form');const set=(n,v)=>f.querySelector('[data-flag="'+n+'"]').value=v;set('alias','exit');set('socks-port','11081');set('token',window.__pairToken);f.requestSubmit();return true;})()`);
  await until("document.querySelector('#mimic-result').textContent.includes('Preview validated') && JSON.parse(document.querySelector('#mimic-config').value).role==='iran'");
  assert(await evaluate(`(()=>{const n=JSON.parse(document.querySelector('#mimic-config').value).foreign_nodes[0];return n.socks_bind==='127.0.0.1'&&n.local_socks_port===11081&&n.endpoints[0].target==='203.0.113.10:18443';})()`),'Pairing preview mismatch');
  await evaluate("location.hash='/tunnels/camouflage?name=test-hub';true");
  await until("document.querySelector('#mimic-name').value==='test-hub' && !document.querySelector('#mimic-xui').disabled");
  await until("document.querySelector('#mimic-quality-content')?.textContent.includes('TCP unavailable nodes') && document.querySelector('#mimic-quality-content')?.textContent.includes('UDP unavailable nodes')");
  assert(await evaluate("document.querySelector('#mimic-quality-content').textContent.includes('Carrier RTT / variation')"),'Passive quality view missing');

  await evaluate("document.querySelector('#mimic-xui').click();true");
  await until("document.querySelector('#mimic-xui-output').textContent.includes('outbounds')");
  assert(await evaluate("JSON.parse(document.querySelector('#mimic-xui-output').textContent).outbounds[0].settings.servers[0].port===11081"),'x-ui browser export port mismatch');
  if(process.env.SOBER_TEST_XRAY){
    const button="[...document.querySelectorAll('.mimic-page button')].find(b=>b.textContent.includes('existing Xray'))";
    await until(`!(${button}).disabled`);
    await evaluate(`(${button}).click();true`);
    await until("document.querySelector('#mimic-result').textContent.includes('Existing Xray configuration check finished')");
    assert(await evaluate("document.querySelector('#mimic-output').textContent.includes('✓ legacy_outbound') && document.querySelector('#mimic-output').textContent.includes('✓ modern_outbound')"),'Existing x-ui Xray check failed in UI');
  }
  await until("!document.querySelector('#mimic-run').disabled");
  await evaluate("document.querySelector('#mimic-run').click();true");
  await until("document.querySelector('#mimic-job').textContent.startsWith('Finished')");
  assert(await evaluate("document.querySelector('#mimic-test-output').textContent.includes('OK')"),'Probe output missing from UI');
  await evaluate("document.querySelector('#mimic-new').click();delete window.__pairToken;true");
  assert.equal(errors.length,0,'Browser runtime errors: '+errors.join('\n'));
  if(process.env.SOBER_SCREENSHOT){const shot=await send('Page.captureScreenshot',{format:'png',captureBeyondViewport:false});await writeFile(process.env.SOBER_SCREENSHOT,Buffer.from(shot.data,'base64'));}
  console.log('NATIVE_BROWSER_OK: Tunnels engine choice, native forms, pairing round-trip, x-ui JSON, async diagnostic UI, zero runtime exceptions');
} finally {
  if(socket?.readyState===WebSocket.OPEN){try{await send('Browser.close');}catch{}socket.close();}
  chrome.kill();
}
