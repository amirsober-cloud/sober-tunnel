import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const source=await readFile(new URL('../panel/js/lib/mimic-form.js',import.meta.url),'utf8');
const {savedFlags}=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const config={role:'iran',foreign_nodes:[{alias:'one',min_connections:2},{alias:'two',local_socks_port:1081,socks_bind:'127.0.0.1',min_connections:4,max_connections:12,bandwidth_jitter_mbps:0,tun_enabled:true,dns_enabled:false,gateway_enabled:true,gateway_lan:['10.0.0.0/8'],endpoints:[{mimic:'tls',target:'[2001:db8::1]:443',server_name:'exit.example'}]}]};
const flags=savedFlags(config,'two');
assert.equal(flags.alias,'two');assert.equal(flags.min,'4');assert.equal(flags.max,'12');assert.equal(flags.jitter,'0');assert.equal(flags.dns,'false');assert.equal(flags.tun,'true');assert.equal(flags['tls-port'],'443');assert.equal(flags['gateway-lan'],'10.0.0.0/8');assert.equal(flags['tls-servername'],'exit.example');
const foreign=savedFlags({role:'foreign',persona:'devops',egress_ip_mode:'ipv6',mimics:[{type:'ssh',port:2222},{type:'tls',port:8443}]});
assert.equal(foreign['listen-port'],'2222');assert.equal(foreign['tls-port'],'8443');assert.equal(foreign.mimics,'ssh,tls');assert.equal(foreign['egress-mode'],'ipv6');
console.log('Saved Camouflage form settings passed');
assert.equal(flags['target-ip'],'2001:db8::1');
assert.equal(savedFlags({role:'iran',foreign_nodes:[{alias:'one',endpoints:[{mimic:'ssh',target:'192.0.2.4:22'}]}]},'one')['target-ip'],'192.0.2.4');
const {pairingFlags}=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const pairing=Buffer.from(JSON.stringify({v:2,ip:'192.0.2.4',auth:'0123456789abcdef0123456789abcdef',eps:{ssh:22,tls:243,'https-alt':2443,docker:5000,grafana:3000,prometheus:9090,smtps:465,mysql:3306,postgres:5432,imap:143}})).toString('base64url');
const imported=pairingFlags(pairing);
assert.equal(imported['target-ip'],'192.0.2.4');assert.equal(imported['tls-port'],'243');assert.equal(imported.mimics.split(',').length,10);assert.equal(imported['postgres-port'],'5432');
assert.equal(pairingFlags('0123456789abcdef0123456789abcdef'),null);

const apiSource = await readFile(new URL('../panel/js/api.js', import.meta.url), 'utf8');
globalThis.document = { documentElement: { dataset: { base: '/panel-prefix' } } };
const requests = [];
const snapshot = { sent: 123, received: 456 };
globalThis.fetch = async path => {
  requests.push(path);
  return { ok: true, json: async () => snapshot };
};
const { mimicTraffic } = await import('data:text/javascript;base64,' + Buffer.from(apiSource).toString('base64'));
assert.deepEqual(await mimicTraffic('local-instance'), snapshot);
assert.deepEqual(await mimicTraffic('remote-instance', 'remote & peer'), snapshot);
assert.deepEqual(requests, [
  '/panel-prefix/api/mimic?node=&traffic=1&name=local-instance',
  '/panel-prefix/api/mimic?node=remote%20%26%20peer&traffic=1&name=remote-instance',
]);
console.log('Camouflage traffic uses the panel prefix for local and remote instances');

const viaRelay=savedFlags({role:'iran',foreign_nodes:[{alias:'relay',ssh_relay:{
  address:'192.0.2.10:2022',user:'forwarder',host_key:'SHA256:fixture',identity_file:'/etc/sober-tunnel/relay.key'
}}]},'relay');
assert.equal(viaRelay['ssh-relay-address'],'192.0.2.10:2022');
assert.equal(viaRelay['ssh-relay-user'],'forwarder');
assert.equal(viaRelay['ssh-relay-host-key'],'SHA256:fixture');
assert.equal(viaRelay['ssh-relay-identity'],'/etc/sober-tunnel/relay.key');
