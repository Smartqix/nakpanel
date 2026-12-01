const { test } = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const { createToastManager, createTaskDock } = require('./toast.js');

class MockClassList {
  constructor() { this.set = new Set(); }
  add(...names) { names.forEach(n => this.set.add(n)); }
  remove(...names) { names.forEach(n => this.set.delete(n)); }
  toggle(name, force) {
    if (force === undefined) force = !this.set.has(name);
    if (force) this.set.add(name);
    else this.set.delete(name);
    return force;
  }
  contains(name) { return this.set.has(name); }
}

class MockElement {
  constructor(tag, doc) {
    this.tagName = tag.toUpperCase();
    this.ownerDocument = doc;
    this.children = [];
    this.parentNode = null;
    this.dataset = {};
    this.attrs = {};
    this.style = {};
    this.classList = new MockClassList();
    this._className = '';
    this.hidden = false;
    this.textContent = '';
    this.listeners = new Map();
    this.popoverCalls = [];
  }
  set className(val) {
    this._className = String(val || '');
    this.classList.set = new Set(this._className.split(/\s+/).filter(Boolean));
  }
  get className() { return this._className; }
  get isConnected() {
    let cur = this;
    while (cur) {
      if (cur === this.ownerDocument.body || cur === this.ownerDocument.documentElement) return true;
      cur = cur.parentNode;
    }
    return false;
  }
  append(...nodes) {
    for (const node of nodes) {
      if (!node) continue;
      if (typeof node.remove === 'function') node.remove();
      this.children.push(node);
      node.parentNode = this;
    }
  }
  remove() {
    if (this.parentNode) {
      const idx = this.parentNode.children.indexOf(this);
      if (idx >= 0) this.parentNode.children.splice(idx, 1);
      this.parentNode = null;
    }
  }
  replaceChildren(...nodes) {
    this.children.slice().forEach(n => n.remove());
    this.append(...nodes);
  }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === 'class') this.className = v;
  }
  removeAttribute(k) {
    delete this.attrs[k];
  }
  getAttribute(k) {
    return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null;
  }
  hasAttribute(k) {
    return Object.prototype.hasOwnProperty.call(this.attrs, k);
  }
  addEventListener(type, fn, capture = false) {
    const key = type + ':' + Boolean(capture);
    if (!this.listeners.has(key)) this.listeners.set(key, []);
    this.listeners.get(key).push(fn);
  }
  removeEventListener(type, fn, capture = false) {
    const key = type + ':' + Boolean(capture);
    const list = this.listeners.get(key);
    if (!list) return;
    const idx = list.indexOf(fn);
    if (idx >= 0) list.splice(idx, 1);
  }
  dispatchEvent(event) {
    event.target = event.target || this;
    const keyBubble = event.type + ':false';
    const keyCapture = event.type + ':true';
    (this.listeners.get(keyCapture) || []).slice().forEach(fn => fn(event));
    (this.listeners.get(keyBubble) || []).slice().forEach(fn => fn(event));
  }
  contains(node) {
    return node === this || this.children.some(c => c.contains(node));
  }
  matches(selector) {
    const parts = selector.trim().split(/\s+/);
    if (parts.length > 1) {
      if (!this.matches(parts[parts.length - 1])) return false;
      let cur = this.parentNode;
      for (let i = parts.length - 2; i >= 0; i--) {
        while (cur && !cur.matches(parts[i])) cur = cur.parentNode;
        if (!cur) return false;
        cur = cur.parentNode;
      }
      return true;
    }
    const tokens = selector.match(/(\[[^\]]+\]|\.[^.\[\s]+|[a-zA-Z0-9_-]+)/g) || [selector];
    return tokens.every(tok => {
      if (tok.startsWith('.')) return this.classList.contains(tok.slice(1));
      if (tok.startsWith('[')) {
        const inner = tok.slice(1, -1);
        const eq = inner.indexOf('=');
        if (eq < 0) {
          if (inner.startsWith('data-')) {
            const key = inner.slice(5).replace(/-([a-z])/g, (_m, c) => c.toUpperCase());
            return this.dataset[key] !== undefined;
          }
          return this.hasAttribute(inner);
        }
        const attr = inner.slice(0, eq);
        const val = inner.slice(eq + 1).replace(/^"|"$/g, '');
        if (attr.startsWith('data-')) {
          const key = attr.slice(5).replace(/-([a-z])/g, (_m, c) => c.toUpperCase());
          return this.dataset[key] === val;
        }
        return this.getAttribute(attr) === val;
      }
      return this.tagName === tok.toUpperCase();
    });
  }
  querySelectorAll(selector) {
    const out = [];
    for (const child of this.children) {
      if (child.matches(selector)) out.push(child);
      out.push(...child.querySelectorAll(selector));
    }
    return out;
  }
  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }
  focus() {
    this.ownerDocument.activeElement = this;
  }
  showPopover() { this.popoverCalls.push('show'); }
  hidePopover() { this.popoverCalls.push('hide'); }
}

function createEnv(options = {}) {
  const timers = new Map();
  let timerSeq = 0;
  let clock = 1000;
  const observers = [];
  const doc = {
    activeElement: null,
    listeners: new Map(),
    createElement(tag) { return new MockElement(tag, doc); },
    addEventListener(type, fn, capture = false) {
      const key = type + ':' + Boolean(capture);
      if (!this.listeners.has(key)) this.listeners.set(key, []);
      this.listeners.get(key).push(fn);
    },
    removeEventListener(type, fn, capture = false) {
      const key = type + ':' + Boolean(capture);
      const list = this.listeners.get(key);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    dispatchEvent(event) {
      const keyCapture = event.type + ':true';
      const keyBubble = event.type + ':false';
      (this.listeners.get(keyCapture) || []).slice().forEach(fn => fn(event));
      (this.listeners.get(keyBubble) || []).slice().forEach(fn => fn(event));
    },
    querySelector(s) { return this.body.querySelector(s); },
    querySelectorAll(s) { return this.body.querySelectorAll(s); }
  };
  doc.documentElement = new MockElement('html', doc);
  doc.body = new MockElement('body', doc);
  doc.documentElement.append(doc.body);

  if (options.ariaNotify) {
    doc.ariaNotify = options.ariaNotify;
  }

  class MockMutationObserver {
    constructor(cb) { this.cb = cb; this.disconnected = false; observers.push(this); }
    observe() {}
    disconnect() { this.disconnected = true; }
    trigger() { if (!this.disconnected) this.cb([]); }
  }

  return {
    doc,
    timers,
    observers,
    advance(ms) {
      clock += ms;
      for (const [id, entry] of Array.from(timers.entries())) {
        if (entry.at <= clock) {
          timers.delete(id);
          entry.fn();
        }
      }
    },
    env: {
      document: doc,
      now: () => clock,
      setTimeout(fn, delay) {
        const id = ++timerSeq;
        timers.set(id, { fn, at: clock + (delay || 0) });
        return id;
      },
      clearTimeout(id) { timers.delete(id); },
      MutationObserver: MockMutationObserver
    }
  };
}

test('toast manager mounts popover stack outside main, deduplicates by id, and hides popover when empty', () => {
  const { doc, env, advance } = createEnv();
  const main = doc.createElement('main');
  main.id = 'main-content';
  doc.body.append(main);

  const mgr = createToastManager(env);
  const stack = doc.body.querySelector('.np-toast-stack');
  assert.ok(stack);
  assert.equal(main.contains(stack), false);
  assert.equal(stack.getAttribute('role'), 'region');
  assert.equal(stack.getAttribute('aria-label'), 'Status notifications');
  assert.equal(stack.getAttribute('popover'), 'manual');

  assert.equal(mgr.show({ id: 'job-1', title: 'Backup', message: 'Completed', tone: 'success', duration: 3000 }), true);
  assert.equal(mgr.show({ id: 'job-1', title: 'Backup', message: 'Duplicate', tone: 'success' }), false);
  assert.equal(stack.querySelectorAll('.np-toast').length, 1);
  assert.deepEqual(stack.popoverCalls, ['show']);

  advance(2999);
  assert.equal(stack.querySelectorAll('.np-toast').length, 1);
  advance(1);
  assert.equal(stack.querySelectorAll('.np-toast').length, 0);
  assert.deepEqual(stack.popoverCalls, ['show', 'hide']);
  mgr.destroy();
});

test('toast manager suppresses toasts while modal is open and flushes on close', async () => {
  const { doc, env, observers } = createEnv();
  const dialog = doc.createElement('dialog');
  dialog.open = true;
  dialog.setAttribute('open', '');
  doc.body.append(dialog);
  doc.body.classList.add('np-modal-open');

  const mgr = createToastManager(env);
  const stack = doc.body.querySelector('.np-toast-stack');

  assert.equal(mgr.show({ id: 't1', title: 'Queued notice', message: 'Saved', tone: 'success' }), false);
  assert.equal(mgr.show({ id: 't1', title: 'Duplicate while queued', message: 'Ignored' }), false);
  assert.equal(stack.querySelectorAll('.np-toast').length, 0);

  // Close dialog while np-modal-open is cleared synchronously afterwards (capture vs target simulation)
  dialog.open = false;
  dialog.removeAttribute('open');
  doc.dispatchEvent({ type: 'close', target: dialog });
  assert.equal(stack.querySelectorAll('.np-toast').length, 0);

  doc.body.classList.remove('np-modal-open');
  await Promise.resolve();
  assert.equal(stack.querySelectorAll('.np-toast').length, 1);

  // Also test MutationObserver flush path
  doc.body.classList.add('np-modal-open');
  assert.equal(mgr.show({ id: 't2', message: 'Second queued' }), false);
  assert.equal(stack.querySelectorAll('.np-toast').length, 1);
  doc.body.classList.remove('np-modal-open');
  observers[0].trigger();
  assert.equal(stack.querySelectorAll('.np-toast').length, 2);
  mgr.destroy();
});

test('toast accessibility uses ariaNotify when available and live-region fallback otherwise', () => {
  const calls = [];
  const withNotify = createEnv({ ariaNotify: (text, opts) => calls.push({ text, opts }) });
  const mgr1 = createToastManager(withNotify.env);
  mgr1.show({ title: 'Backup finished', message: 'Archive ready', tone: 'success', actionLabel: 'View task', onAction: () => {} });
  mgr1.show({ title: 'SSL failed', message: 'Certificate invalid', tone: 'error' });
  assert.deepEqual(calls, [
    { text: 'Backup finished. Archive ready. Actions available', opts: { priority: 'normal' } },
    { text: 'SSL failed. Certificate invalid', opts: { priority: 'high' } }
  ]);
  mgr1.destroy();

  const withoutNotify = createEnv();
  const mgr2 = createToastManager(withoutNotify.env);
  mgr2.show({ message: 'DNS updated', tone: 'info' });
  mgr2.show({ message: 'Deploy failed', tone: 'error' });
  const polite = withoutNotify.doc.body.querySelector('[aria-live="polite"]');
  const assertive = withoutNotify.doc.body.querySelector('[aria-live="assertive"]');
  assert.equal(polite.className, 'np-sr-only');
  assert.equal(polite.textContent, 'DNS updated');
  assert.equal(assertive.className, 'np-sr-only');
  assert.equal(assertive.textContent, 'Deploy failed');
  mgr2.destroy();
});

test('subscription feedback stays available if the browser rejects a native announcement', () => {
  const { doc, env } = createEnv({ ariaNotify() { throw new TypeError('Announcement rejected'); } });
  const manager = createToastManager(env);
  manager.show({ message: 'Subscription created.', tone: 'success' });
  assert.equal(doc.body.querySelector('[aria-live="polite"]').textContent, 'Subscription created.');
  manager.destroy();
});

test('error toasts persist and hover/focus pause auto-dismiss timers', () => {
  const { doc, env, advance } = createEnv();
  const mgr = createToastManager(env);
  const stack = doc.body.querySelector('.np-toast-stack');

  mgr.show({ id: 'err', message: 'Persistent failure', tone: 'error', duration: 1000 });
  mgr.show({ id: 'ok', message: 'Auto dismiss', tone: 'success', duration: 5000 });

  const okToast = stack.querySelector('[data-np-toast-id="ok"]');
  advance(2000); // 3000ms remaining
  assert.equal(stack.querySelectorAll('.np-toast').length, 2);

  // Hover pauses timer
  okToast.dispatchEvent({ type: 'mouseenter' });
  advance(10000);
  assert.equal(stack.querySelectorAll('.np-toast').length, 2);

  // Mouseleave resumes remaining 3000ms
  okToast.dispatchEvent({ type: 'mouseleave' });
  advance(2999);
  assert.equal(stack.querySelectorAll('.np-toast').length, 2);

  // Focus pauses timer
  const closeBtn = okToast.querySelector('.np-toast-close');
  okToast.dispatchEvent({ type: 'focusin', target: closeBtn });
  advance(5000);
  assert.equal(stack.querySelectorAll('.np-toast').length, 2);

  // Focusout outside toast resumes remaining 1ms
  okToast.dispatchEvent({ type: 'focusout', relatedTarget: doc.body });
  advance(1);
  assert.equal(stack.querySelector('[data-np-toast-id="ok"]'), null);

  // Error toast still persists
  assert.ok(stack.querySelector('[data-np-toast-id="err"]'));
  mgr.destroy();
});

test('manual dismiss moves focus to next toast close button or restores connected prior focus', () => {
  const { doc, env } = createEnv();
  const trigger = doc.createElement('button');
  doc.body.append(trigger);
  trigger.focus();

  const mgr = createToastManager(env);
  const stack = doc.body.querySelector('.np-toast-stack');

  mgr.show({ id: 'first', message: 'First' });
  mgr.show({ id: 'second', message: 'Second' });

  const firstClose = stack.querySelector('[data-np-toast-id="first"] .np-toast-close');
  const secondClose = stack.querySelector('[data-np-toast-id="second"] .np-toast-close');

  firstClose.focus();
  firstClose.dispatchEvent({ type: 'click' });
  assert.equal(doc.activeElement, secondClose);

  secondClose.dispatchEvent({ type: 'click' });
  assert.equal(doc.activeElement, trigger);
  assert.deepEqual(stack.popoverCalls, ['show', 'hide']);

  // Detached prior focus is not restored
  const ephemeral = doc.createElement('button');
  doc.body.append(ephemeral);
  ephemeral.focus();
  mgr.show({ id: 'third', message: 'Third' });
  const thirdClose = stack.querySelector('[data-np-toast-id="third"] .np-toast-close');
  thirdClose.focus();
  ephemeral.remove();
  thirdClose.dispatchEvent({ type: 'click' });
  assert.equal(doc.activeElement, thirdClose);
  mgr.destroy();
});

test('task dock filters active tasks, preserves collapse state, opens tasks, and resets on identity change', () => {
  const { doc, env } = createEnv();
  const dockMgr = createTaskDock(env);
  const dock = doc.body.querySelector('.np-task-dock');
  assert.ok(dock);
  assert.equal(dock.getAttribute('aria-label'), 'Background tasks');
  assert.equal(dock.hidden, true);

  const opened = [];
  dockMgr.render([
    { id: 1, title: 'Create backup', target: 'alpha.example', state: 'running', stage: 'Archiving files' },
    { id: 2, title: 'Renew TLS', target: 'beta.example', state: 'queued' },
    { id: 3, title: 'Retry sync', target: 'gamma.example', state: 'waiting_retry' },
    { id: 4, title: 'Finished job', target: 'done.example', state: 'succeeded' }
  ], { identity: 'admin|all', onOpenTask: id => opened.push(id) });

  assert.equal(dock.hidden, false);
  assert.equal(dock.querySelector('.np-task-dock-count').textContent, '3 active tasks');
  assert.equal(dock.querySelectorAll('.np-task-dock-row').length, 3);
  assert.ok(dock.querySelector('progress.np-task-dock-progress'));
  assert.equal(dock.querySelector('[data-np-task-dock-id="1"] .np-task-dock-stage').textContent, 'Archiving files');
  assert.equal(dock.querySelector('[data-np-task-dock-id="2"] .np-task-dock-stage').textContent, 'Queued');
  assert.equal(dock.querySelector('[data-np-task-dock-id="3"] .np-task-dock-stage').textContent, 'Waiting to retry');

  dock.querySelector('[data-np-task-dock-id="1"] .np-task-dock-open').dispatchEvent({ type: 'click' });
  assert.deepEqual(opened, [1]);

  // Collapse state persists in memory across re-renders & identity changes
  const toggle = dock.querySelector('.np-task-dock-toggle');
  assert.equal(toggle.getAttribute('aria-expanded'), 'true');
  toggle.dispatchEvent({ type: 'click' });
  assert.equal(toggle.getAttribute('aria-expanded'), 'false');
  assert.equal(dock.querySelector('.np-task-dock-list').hidden, true);

  // Identity change with empty tasks clears and hides
  dockMgr.render([], { identity: 'customer:10|sub=1' });
  assert.equal(dock.hidden, true);
  assert.equal(dock.querySelectorAll('.np-task-dock-row').length, 0);

  // Re-render in new identity keeps collapsed state
  dockMgr.render([{ id: 9, title: 'New task', target: 'cust.example', state: 'running' }], { identity: 'customer:10|sub=1' });
  assert.equal(dock.hidden, false);
  assert.equal(dock.querySelector('.np-task-dock-count').textContent, '1 active task');
  assert.equal(dock.querySelector('.np-task-dock-list').hidden, true);
  assert.equal(toggle.getAttribute('aria-expanded'), 'false');

  // Active count 0 hides dock
  dockMgr.render([{ id: 9, title: 'New task', state: 'succeeded' }], { identity: 'customer:10|sub=1' });
  assert.equal(dock.hidden, true);

  dockMgr.destroy();
  assert.equal(doc.body.querySelector('.np-task-dock'), null);
});

test('task dock coordinates --np-task-dock-offset across render, collapse, expand, hide, and destroy', () => {
  const { doc, env } = createEnv();
  const cssProps = new Map();
  doc.documentElement.style.setProperty = (k, v) => cssProps.set(k, v);

  const dockMgr = createTaskDock(env);
  const dock = doc.body.querySelector('.np-task-dock');
  assert.equal(cssProps.get('--np-task-dock-offset'), '0px');

  dock.offsetHeight = 160;
  dockMgr.render([{ id: 1, title: 'Create backup', state: 'running' }], { identity: 'admin|all' });
  assert.equal(cssProps.get('--np-task-dock-offset'), '172px');

  dock.offsetHeight = 44;
  dock.querySelector('.np-task-dock-toggle').dispatchEvent({ type: 'click' });
  assert.equal(cssProps.get('--np-task-dock-offset'), '56px');

  dock.offsetHeight = 0;
  dock.querySelector('.np-task-dock-toggle').dispatchEvent({ type: 'click' });
  assert.equal(cssProps.get('--np-task-dock-offset'), '140px');

  dockMgr.render([], { identity: 'admin|all' });
  assert.equal(cssProps.get('--np-task-dock-offset'), '0px');

  dock.offsetHeight = 100;
  dockMgr.render([{ id: 2, title: 'Issue cert', state: 'queued' }], { identity: 'admin|all' });
  assert.equal(cssProps.get('--np-task-dock-offset'), '112px');

  dockMgr.destroy();
  assert.equal(cssProps.get('--np-task-dock-offset'), '0px');
});

test('toast.js registers window.NakpanelToasts in browser context', () => {
  const source = fs.readFileSync(require.resolve('./toast.js'), 'utf8');
  const win = {};
  win.window = win;
  vm.runInNewContext(source, { window: win });
  assert.equal(typeof win.NakpanelToasts.createToastManager, 'function');
  assert.equal(typeof win.NakpanelToasts.createTaskDock, 'function');
});
