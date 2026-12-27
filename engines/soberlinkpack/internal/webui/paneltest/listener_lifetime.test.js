import { test } from 'node:test';
import assert from 'node:assert/strict';
import { delegate } from '../panel/js/lib/dom.js';

test('teardown removes a page listener before #view is reused', () => {
  const view = new EventTarget();
  const button = {};
  view.closest = () => button;
  view.contains = hit => hit === button;
  let calls = 0;
  for (let visit = 0; visit < 5; visit++) {
    const dispose = delegate(view, 'click', 'button', () => { calls++; });
    view.dispatchEvent(new Event('click'));
    assert.equal(calls, visit + 1);
    dispose();
    view.dispatchEvent(new Event('click'));
    assert.equal(calls, visit + 1, 'a departed page still acts');
  }
});
