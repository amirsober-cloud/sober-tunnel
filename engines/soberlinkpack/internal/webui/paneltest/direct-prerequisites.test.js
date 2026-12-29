import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { directPrerequisiteSummary } from '../panel/js/lib/direct-prerequisites.js';

test('local prerequisites are not a path or authorization verdict', () => {
  const s = directPrerequisiteSummary({os:'linux', netAdmin:'present', netRaw:'present', tun:'present'});
  assert.match(s, /CAP_NET_ADMIN present; CAP_NET_RAW present; TUN device present/);
  assert.match(s, /remain unverified/);
  assert.match(s, /locally assigned IPv4 and an authorized peer/);
});

test('missing and non-Linux reports never imply readiness', () => {
  for (const r of [undefined, {}, {os:'windows', netRaw:'present'}]) {
    assert.match(directPrerequisiteSummary(r), /CAP_NET_ADMIN unknown; CAP_NET_RAW unknown; TUN device unknown/);
  }
  assert.match(directPrerequisiteSummary({os:'linux',netRaw:'missing',tun:'not_character_device'}), /CAP_NET_RAW missing; TUN device not a character device/);
});

test('wizard renders the report as text, separately from carrier buttons', () => {
  const s = readFileSync(new URL('../panel/js/views/add.js', import.meta.url), 'utf8');
  assert.match(s, /directPrerequisiteSummary\(directOpts\?\.directPrerequisites\)/);
  assert.match(s, /\.textContent\s*=\s*directPrerequisiteSummary/);
  assert.match(s, /IP Spoofing prerequisites/);
});

test('trial is opt-in and does not expose the unrestricted create drawer', () => {
  const s = readFileSync(new URL('../panel/js/views/add.js', import.meta.url), 'utf8');
  assert.match(s, /id="direct-assigned-source" hidden/);
  assert.match(s, /name="assignedSourceTrial" type="checkbox"/);
  assert.match(s, /sp\.hidden\s*=\s*true/);
  assert.match(s, /trial\.hidden\s*=\s*!wanted/);
});
