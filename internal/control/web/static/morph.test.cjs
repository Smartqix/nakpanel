const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const { morph } = require('./morph.js');

class MockElement {
  constructor(tagName, attrs = {}, children = []) {
    this.nodeType = 1;
    this.tagName = tagName.toUpperCase();
    this._attrs = new Map(Object.entries(attrs));
    this.childNodes = [];
    this.parentElement = null;
    this.append(...children);
  }
  get attributes() {
    // Array-like NamedNodeMap simulation (not an Array instance)
    const list = Array.from(this._attrs.entries()).map(([name, value]) => ({ name, value }));
    return {
      length: list.length,
      [Symbol.iterator]: () => list[Symbol.iterator](),
      ...list
    };
  }
  getAttribute(name) { return this._attrs.has(name) ? this._attrs.get(name) : null; }
  hasAttribute(name) { return this._attrs.has(name); }
  setAttribute(name, value) {
    this._attrs.set(name, String(value));
    if (name === 'open') this.open = true;
  }
  removeAttribute(name) {
    this._attrs.delete(name);
    if (name === 'open') this.open = false;
  }
  append(...children) {
    for (const c of children) this.insertBefore(c, null);
  }
  insertBefore(node, ref) {
    if (node.parentElement) node.parentElement.removeChild(node);
    node.parentElement = this;
    if (!ref) {
      this.childNodes.push(node);
      return node;
    }
    const idx = this.childNodes.indexOf(ref);
    if (idx === -1) this.childNodes.push(node);
    else this.childNodes.splice(idx, 0, node);
    return node;
  }
  removeChild(node) {
    const idx = this.childNodes.indexOf(node);
    if (idx !== -1) this.childNodes.splice(idx, 1);
    node.parentElement = null;
    return node;
  }
  remove() {
    if (this.parentElement) this.parentElement.removeChild(this);
  }
  replaceWith(next) {
    if (!this.parentElement) return;
    const parent = this.parentElement;
    const idx = parent.childNodes.indexOf(this);
    if (idx !== -1) {
      parent.childNodes.splice(idx, 1, next);
      next.parentElement = parent;
      this.parentElement = null;
    }
  }
}

class MockText {
  constructor(value) {
    this.nodeType = 3;
    this.nodeValue = value;
    this.parentElement = null;
  }
  remove() {
    if (this.parentElement) this.parentElement.removeChild(this);
  }
}

function el(tag, attrs = {}, children = []) {
  return new MockElement(tag, attrs, children.map(c => typeof c === 'string' ? new MockText(c) : c));
}

test('morph keeps a newly inserted server-selected option after moving it to the live select', () => {
  const live = el('select', {}, [el('option', {value: 'a'})]);
  live.value = 'a';
  const incoming = el('select', {}, [el('option', {value: 'a'}), el('option', {value: 'b', selected: ''})]);
  Object.defineProperty(incoming, 'value', {
    get() { return (this.childNodes.find(option => option.hasAttribute('selected')) || this.childNodes[0]).getAttribute('value'); }
  });
  morph(live, incoming, {syncRootAttributes: true});
  assert.equal(live.value, 'b');
});

test('morph reorders keyed children across all supported key attributes while preserving identity', () => {
  const r1 = el('div', { id: 'row-1' }, ['One']);
  const r2 = el('div', { 'data-np-key': 'k2' }, ['Two']);
  const r3 = el('div', { 'data-np-op-row-id': 'op-3' }, ['Three']);
  const r4 = el('div', { 'data-np-notification-id': 'n-4' }, ['Four']);
  const r5 = el('div', { 'data-site-id': 's-5' }, ['Five']);
  const root = el('section', {}, [r1, r2, r3, r4, r5]);

  const next = el('section', {}, [
    el('div', { 'data-site-id': 's-5' }, ['Five updated']),
    el('div', { 'data-np-notification-id': 'n-4' }, ['Four']),
    el('div', { 'data-np-op-row-id': 'op-3' }, ['Three']),
    el('div', { 'data-np-key': 'k2' }, ['Two']),
    el('div', { id: 'row-1' }, ['One updated'])
  ]);

  const removed = [];
  const added = [];
  morph(root, next, {
    beforeRemove: node => removed.push(node),
    afterAdd: node => added.push(node)
  });

  assert.deepEqual(root.childNodes, [r5, r4, r3, r2, r1]);
  assert.equal(r5.childNodes[0].nodeValue, 'Five updated');
  assert.equal(r1.childNodes[0].nodeValue, 'One updated');
  assert.equal(removed.length, 0);
  assert.equal(added.length, 0);
});

test('morph ignores empty id attributes and invokes beforeRemove and afterAdd hooks', () => {
  const first = el('li', { id: '' }, ['A']);
  const second = el('li', { id: 'keep' }, ['B']);
  const dropped = el('li', { id: 'drop' }, ['C']);
  const root = el('ul', {}, [first, second, dropped]);

  const addedEl = el('li', { id: 'added' }, ['D']);
  const next = el('ul', {}, [
    el('li', { id: '' }, ['A2']),
    addedEl,
    el('li', { id: 'keep' }, ['B2'])
  ]);

  const events = [];
  morph(root, next, {
    beforeRemove: node => events.push(['remove', node.getAttribute('id')]),
    afterAdd: node => events.push(['add', node.getAttribute('id')])
  });

  assert.equal(root.childNodes[0], first);
  assert.equal(first.childNodes[0].nodeValue, 'A2');
  assert.equal(root.childNodes[1], addedEl);
  assert.equal(root.childNodes[2], second);
  assert.equal(second.childNodes[0].nodeValue, 'B2');
  assert.deepEqual(events, [['remove', 'drop'], ['add', 'added']]);
});

test('morph diffs attributes on children and optionally on root', () => {
  const child = el('span', { class: 'badge old', 'data-stale': '1' }, ['0']);
  const root = el('div', { class: 'box', 'data-old': 'yes' }, [child]);
  const next = el('div', { class: 'box is-active', 'data-fresh': 'true' }, [
    el('span', { class: 'badge', 'aria-live': 'polite' }, ['5'])
  ]);

  morph(root, next);
  // By default morphChildrenOnly is true, so root attributes are untouched.
  assert.equal(root.getAttribute('class'), 'box');
  assert.equal(root.hasAttribute('data-old'), true);
  assert.equal(child.getAttribute('class'), 'badge');
  assert.equal(child.hasAttribute('data-stale'), false);
  assert.equal(child.getAttribute('aria-live'), 'polite');
  assert.equal(child.childNodes[0].nodeValue, '5');

  morph(root, next, { syncRootAttributes: true });
  assert.equal(root.getAttribute('class'), 'box is-active');
  assert.equal(root.hasAttribute('data-old'), false);
  assert.equal(root.getAttribute('data-fresh'), 'true');
});

test('morph preserves details open state unless data-np-morph-reset is present', () => {
  const userOpened = el('details', { id: 'd1', open: '' }, [el('summary', {}, ['More'])]);
  userOpened.open = true;
  const userClosed = el('details', { id: 'd2' }, [el('summary', {}, ['Extra'])]);
  userClosed.open = false;
  const resettable = el('details', { id: 'd3', open: '' }, [el('summary', {}, ['Reset'])]);
  resettable.open = true;
  const root = el('div', {}, [userOpened, userClosed, resettable]);

  const next = el('div', {}, [
    el('details', { id: 'd1' }, [el('summary', {}, ['More updated'])]),
    el('details', { id: 'd2', open: '' }, [el('summary', {}, ['Extra'])]),
    el('details', { id: 'd3', 'data-np-morph-reset': '' }, [el('summary', {}, ['Reset'])])
  ]);

  morph(root, next);
  assert.equal(userOpened.hasAttribute('open'), true);
  assert.equal(userOpened.open, true);
  assert.equal(userClosed.hasAttribute('open'), false);
  assert.equal(userClosed.open, false);
  assert.equal(resettable.hasAttribute('open'), false);
  assert.equal(resettable.open, false);
});

test('morph preserves focused form control value and checked state unless reset is requested', () => {
  const input = el('input', { id: 'name', value: 'server' });
  input.value = 'user typing';
  const check = el('input', { id: 'flag', type: 'checkbox' });
  check.checked = true;
  const textarea = el('textarea', { id: 'notes' }, ['initial']);
  textarea.value = 'edited notes';
  const select = el('select', { id: 'mode' }, [
    el('option', { value: 'a', selected: '' }, ['A']),
    el('option', { value: 'b' }, ['B'])
  ]);
  select.value = 'b';
  const unfocused = el('input', { id: 'other', value: 'old' });
  unfocused.value = 'old';

  const root = el('form', {}, [input, check, textarea, select, unfocused]);

  const prevDoc = global.document;
  try {
    // Focus input first
    global.document = { activeElement: input };
    morph(root, el('form', {}, [
      el('input', { id: 'name', value: 'server-new' }),
      el('input', { id: 'flag', type: 'checkbox' }),
      el('textarea', { id: 'notes' }, ['server-notes']),
      el('select', { id: 'mode' }, [
        el('option', { value: 'a', selected: '' }, ['A']),
        el('option', { value: 'b' }, ['B'])
      ]),
      el('input', { id: 'other', value: 'updated' })
    ]));
    assert.equal(input.value, 'user typing');
    assert.equal(unfocused.value, 'updated');
    // Unfocused controls synced to incoming server state
    assert.equal(check.checked, false);
    assert.equal(textarea.value, 'server-notes');

    // Focus checkbox
    check.checked = true;
    global.document = { activeElement: check };
    morph(root, el('form', {}, [
      el('input', { id: 'name', value: 'server-new' }),
      el('input', { id: 'flag', type: 'checkbox' }),
      el('textarea', { id: 'notes' }, ['server-notes']),
      el('select', { id: 'mode' }, [
        el('option', { value: 'a', selected: '' }, ['A']),
        el('option', { value: 'b' }, ['B'])
      ]),
      el('input', { id: 'other', value: 'updated' })
    ]));
    assert.equal(check.checked, true);

    // Focus select
    select.value = 'b';
    global.document = { activeElement: select };
    const nextSelect = el('select', { id: 'mode' }, [
      el('option', { value: 'a', selected: '' }, ['A']),
      el('option', { value: 'b' }, ['B'])
    ]);
    nextSelect.value = 'a';
    morph(root, el('form', {}, [
      el('input', { id: 'name', value: 'server-new' }),
      el('input', { id: 'flag', type: 'checkbox' }),
      el('textarea', { id: 'notes' }, ['server-notes']),
      nextSelect,
      el('input', { id: 'other', value: 'updated' })
    ]));
    assert.equal(select.value, 'b');

    // data-np-morph-reset overrides focused preservation
    global.document = { activeElement: input };
    const resetInput = el('input', { id: 'name', value: 'reset-val', 'data-np-morph-reset': '' });
    resetInput.value = 'reset-val';
    morph(root, el('form', {}, [resetInput]));
    assert.equal(input.value, 'reset-val');
  } finally {
    global.document = prevDoc;
  }
});

test('morph works safely with minimal mock DOMs lacking nodeType, insertBefore, and NamedNodeMap', () => {
  class MinimalNode {
    constructor(tag, attrs = [], children = []) {
      this.tagName = tag;
      this.attributes = attrs;
      this.childNodes = children;
    }
    replaceChildren(...children) { this.childNodes = children; }
  }
  const a = new MinimalNode('div', [{ name: 'id', value: 'a' }], [{ text: 'first' }]);
  const b = new MinimalNode('div', [{ name: 'id', value: 'b' }], [{ text: 'second' }]);
  const parent = new MinimalNode('section', [], [a, b]);

  const nextA = new MinimalNode('div', [{ name: 'id', value: 'a' }, { name: 'class', value: 'hi' }], [{ text: 'first-updated' }]);
  const nextB = new MinimalNode('div', [{ name: 'id', value: 'b' }], [{ text: 'second' }]);
  const nextParent = new MinimalNode('section', [], [nextB, nextA]);

  morph(parent, nextParent);
  assert.deepEqual(parent.childNodes, [b, a]);
  assert.equal(a.childNodes[0].text, 'first-updated');
  assert.deepEqual(a.attributes, [{ name: 'id', value: 'a' }, { name: 'class', value: 'hi' }]);
});

test('morph registers on window.NakpanelUI in browser environment', () => {
  const source = fs.readFileSync(require.resolve('./morph.js'), 'utf8');
  const window = { NakpanelUI: {} };
  vm.runInNewContext(source, { window });
  assert.equal(typeof window.NakpanelUI.morph, 'function');
});
