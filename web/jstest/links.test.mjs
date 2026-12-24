import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { bareURLs } from '../js/links.js';

test('the addresses in a text, as text.go has them', () => {
  const cases = JSON.parse(readFileSync(new URL('links.json', import.meta.url), 'utf8'));
  for (const [text, want] of Object.entries(cases)) {
    let got = '', from = 0;
    for (const [a, b] of bareURLs(text)) { got += text.slice(from, a) + '<' + text.slice(a, b) + '>'; from = b; }
    assert.equal(got + text.slice(from), want);
  }
});

test('a long address', () => {
  for (const end of [')', '.', '.'.repeat(9) + ')']) assert.deepEqual(bareURLs('http://a' + end.repeat(200000 / end.length)), [[0, 8]]);
});
