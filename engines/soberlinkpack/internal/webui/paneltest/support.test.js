import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const read = p => readFileSync(new URL(p, import.meta.url), 'utf8');
const wallet = /(?:0x[0-9a-f]{40}\b|\bT[1-9A-HJ-NP-Za-km-z]{33}\b|\b(?:UQ|EQ)[A-Za-z0-9_-]{46}\b)/i;

test('Support contains project links, never payment controls or wallet addresses', () => {
  const view = read('../panel/views/support.html');
  assert.doesNotMatch(view, wallet);
  assert.doesNotMatch(view, /data-addr=|class="(?:donS|wal0)"|small tip|click an address to copy/i);
  assert.match(view, /Support SoberLinkPack/);
  assert.match(view, /GitHub/);
  assert.match(view, /Telegram/);
  assert.match(view, /AGPL-3\.0/);
});

test('Localized support documentation does not promote legacy wallets', () => {
  const files = ['../../../README_FA.md',
    ...['', '.fa', '.zh', '.ru'].map(lang => '../../../../camouflage/README' + lang + '.md')];
  for (const path of files) assert.doesNotMatch(read(path), wallet, path);
  assert.match(read('../../../README_FA.md'), /Based on BackPack by Amin Mohammadi \(AminMGMT\)/);
});
