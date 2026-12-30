import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const read = p => readFileSync(new URL(p, import.meta.url), 'utf8');
const wallet = /(?:0x[0-9a-f]{40}\b|\bT[1-9A-HJ-NP-Za-km-z]{33}\b|\b(?:UQ|EQ)[A-Za-z0-9_-]{46}\b)/i;

test('Localized support documentation does not promote legacy wallets', () => {
  const files = ['../engines/soberlinkpack/README_FA.md',
    ...['', '.fa', '.zh', '.ru'].map(lang => '../engines/camouflage/README' + lang + '.md')];
  for (const path of files) assert.doesNotMatch(read(path), wallet, path);
  assert.match(read('../engines/soberlinkpack/README_FA.md'), /Based on BackPack by Amin Mohammadi \(AminMGMT\)/);
});
