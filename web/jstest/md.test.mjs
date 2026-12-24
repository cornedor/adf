import test from 'node:test';
import assert from 'node:assert/strict';

// As much of a DOM as render needs: elements that keep their attributes, children and listeners.
class Node_ {
  constructor(tag) { Object.assign(this, { nodeType: tag ? 1 : 11, tag, kids: [], attrs: {}, dataset: {}, style: { setProperty(k, v) { this[k] = v; } }, on: {} }); }
  get classList() { const el = this; return { contains: c => (el.attrs.class || '').split(' ').includes(c), add: c => { el.attrs.class = ((el.attrs.class || '') + ' ' + c).trim(); } }; }
  get textContent() { return this.kids.map(k => (typeof k === 'string' ? k : k.textContent)).join(''); }
  get childNodes() { return this.kids; }
  append(...ks) { for (const k of ks) this.kids.push(...(k.nodeType === 11 ? k.kids : [k])); }
  prepend(...ks) { this.kids.unshift(...ks); }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  addEventListener(k, fn) { this.on[k] = fn; }
  cloneNode() { return this; }
}
globalThis.document = { createElement: t => new Node_(t), createElementNS: (_, t) => new Node_(t), createDocumentFragment: () => new Node_(),
  createTextNode: s => ({ nodeType: 3, textContent: s }) };
const all = (el, tag, out = []) => { for (const k of el.kids || []) { if (k.tag === tag) out.push(k); all(k, tag, out); } return out; };
const { render, emojiTable } = await import('../js/md.js');

test('a task with tasks under it is numbered before them, as ToggleTask counts', () => {
  const asked = [], out = render('- [ ] parent\n  - [ ] child\n- [ ] last', { onTask: (n, total) => asked.push([n, total]) });
  const boxes = all(out, 'li').map(li => [li.textContent, all(li, 'input')[0]]);
  assert.deepEqual(boxes.map(([text]) => text), ['parentchild', 'child', 'last']);
  for (const [, box] of boxes) box.on.change();
  assert.deepEqual(asked, [[1, 3], [2, 3], [3, 3]]);
});

test('a picture is asked for by an id, never a path', () => {
  const asked = [], opts = { attachment: id => { asked.push(id); return '/media/' + id; } };
  assert.equal(all(render('![a.png](attachment:12ab-3 "320px")', opts), 'img').length, 1);
  for (const id of ['../../logout', '..', 'a/b', '12?x=1', '%2e%2e']) assert.equal(all(render('![x](attachment:' + id + ')', opts), 'img').length, 0, id);
  assert.deepEqual(asked, ['12ab-3']);
});

test('a link that is not to a page or an address is its text', () => {
  const out = render('[x](javascript:alert(1)) [y](https://example.com)');
  assert.deepEqual(all(out, 'a').map(a => a.attrs.href || a.href), ['https://example.com']);
});

test('bullets after tasks are a list of their own', () => {
  assert.deepEqual(all(render('- [ ] a\n\n- b\n- c'), 'ul').map(l => [l.attrs.class || '', l.kids.length]), [['tasks', 1], ['', 2]]);
});

test('an emoji is one of the table', () => {
  document.querySelectorAll ||= () => [];
  emojiTable({ rocket: '🚀' });
  assert.equal(render(':rocket: :constructor:').textContent, '🚀 :constructor:');
  emojiTable(null);
});
