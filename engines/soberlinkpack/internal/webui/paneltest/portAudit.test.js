import test from 'node:test';
import assert from 'node:assert/strict';

import { filterPorts } from '../panel/js/lib/filterPorts.js';
test('filter by PID, service and review together', () => {
  const rows = [{Owner:'sshd PID 810',Review:''},{Owner:'Hub',Endpoint:'tcp 2022',Review:'No TCP listener'}];
  assert.deepEqual(filterPorts(rows, '810', false), [rows[0]]);
  assert.deepEqual(filterPorts(rows, ' HUB ', true), [rows[1]]);
  assert.deepEqual(filterPorts(rows, '810', true), []);
});