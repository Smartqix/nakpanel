const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {
  removalReady,
  normalizeSubdomainLabel,
  resolveDomainView,
  domainEntryKey,
  syncDomainCards
} = require('./static/domains.js');

test('long menus use the larger available viewport side and scroll within it', () => {
  const {menuLayout}=require('./static/domains.js');
  assert.deepEqual(menuLayout({top:300,bottom:344},600,620),{up:true,maxHeight:282});
  assert.deepEqual(menuLayout({top:100,bottom:144},600,620),{up:false,maxHeight:458});
  assert.deepEqual(menuLayout({top:300,bottom:344},120,620),{up:false,maxHeight:258});
});

test('HTML validation patterns compile under modern Unicode sets semantics', () => {
  for (const name of fs.readdirSync(__dirname).filter(name=>name.endsWith('.templ'))) {
    const source=fs.readFileSync(path.join(__dirname,name),'utf8');
    for(const match of source.matchAll(/\bpattern="([^"]+)"/g)) {
      assert.doesNotThrow(()=>new RegExp(match[1],'v'),name+': invalid HTML pattern '+match[1]);
    }
  }
});

function form(name, children, loss, busy = false) {
  const controls = {
    confirm_domain: {value:name},
    include_children: {checked:children},
    acknowledge_permanent: {checked:loss}
  };
  return {
    dataset:{npConfirmDomain:'example.test'},
    getAttribute:key=>key==='aria-busy'&&busy?'true':null,
    querySelector:selector=>controls[(selector.match(/name=["']?([^"'\]]+)/)||[])[1]]||null
  };
}
test('removal needs all three independent confirmations', () => {
  for (let mask=0; mask<8; mask++) {
    const typed=!!(mask&1), children=!!(mask&2), loss=!!(mask&4);
    assert.equal(removalReady(form(typed?'example.test':'wrong.test',children,loss)),mask===7);
  }
});
test('confirmation uses the same exact, trimmed domain as the server', () => {
  assert.equal(removalReady(form(' example.test ',true,true)),true);
  assert.equal(removalReady(form('EXAMPLE.TEST',true,true)),false);
});
test('busy, uncertain and stale removals cannot become enabled by typing', () => {
  assert.equal(removalReady(form('example.test',true,true,true)),false);
  for(const key of ['npRemovalUncertain','npRemovalStale']) {
    const f=form('example.test',true,true); f.dataset[key]='true';
    assert.equal(removalReady(f),false);
  }
});
test('optional database deletion is not selected by gate evaluation', () => {
  const f=form('example.test',true,true);
  const before=JSON.stringify(f.dataset);
  assert.equal(removalReady(f),true);
  assert.equal(JSON.stringify(f.dataset),before);
});
test('matching full subdomain input is shortened without accepting nested labels', () => {
  assert.equal(normalizeSubdomainLabel(' BLOG.Example.test. ','example.test'),'blog');
  assert.equal(normalizeSubdomainLabel('blog','example.test'),'blog');
  assert.equal(normalizeSubdomainLabel('api.blog.example.test','example.test'),'api.blog.example.test');
  assert.equal(normalizeSubdomainLabel('blog.other.test','example.test'),'blog.other.test');
  assert.equal(normalizeSubdomainLabel('blog_dev','example.test'),'blog_dev');
});

test('resolveDomainView defaults to cards for <= 50 rows and table for > 50 rows unless stored', () => {
  assert.equal(resolveDomainView(null, 0), 'cards');
  assert.equal(resolveDomainView(null, 50), 'cards');
  assert.equal(resolveDomainView(null, 51), 'table');
  assert.equal(resolveDomainView('table', 5), 'table');
  assert.equal(resolveDomainView('cards', 120), 'cards');
});

test('syncDomainCards mirrors row visibility and sorted order without double-counting', () => {
  const rowA = { dataset: { siteId: '1' }, hidden: true };
  const rowB = { dataset: { siteId: '2' }, hidden: false };
  const rowC = { dataset: { siteId: '3' }, hidden: false };
  const cardA = { dataset: { siteId: '1' }, hidden: false };
  const cardB = { dataset: { siteId: '2' }, hidden: true };
  const cardC = { dataset: { siteId: '3' }, hidden: false };
  const cardExtra = { dataset: { siteId: '99' }, hidden: false };
  const cardsPanel = {
    children: [cardA, cardB, cardC, cardExtra],
    querySelectorAll(sel) { return sel === '[data-np-domain-card]' ? this.children : []; },
    appendChild(node) {
      const idx = this.children.indexOf(node);
      if (idx >= 0) this.children.splice(idx, 1);
      this.children.push(node);
    }
  };
  const inventory = {
    querySelector(sel) { return sel === '[data-np-domain-cards-panel]' ? cardsPanel : null; },
    querySelectorAll(sel) { return sel === '[data-np-list-row]' ? [rowC, rowA, rowB] : []; }
  };

  assert.equal(domainEntryKey(rowB), 'id:2');
  syncDomainCards(inventory);
  assert.deepEqual(cardsPanel.children.map((c) => c.dataset.siteId), ['3', '1', '2', '99']);
  assert.equal(cardC.hidden, false);
  assert.equal(cardA.hidden, true);
  assert.equal(cardB.hidden, false);
  assert.equal(cardExtra.hidden, true);
});

test('domains controller switches views, lazy-loads card tools with retry, and runs quick-switcher', async () => {
  const vm = require('node:vm');
  const docListeners = {};
  const storage = new Map();
  const navigated = [];
  const fetchCalls = [];
  let shouldFail = true;

  function makeBtn(view) {
    const attrs = new Map([['data-np-domain-view', view]]);
    return {
      attributes: attrs,
      matches: (s) => s === '[data-np-domain-view]',
      getAttribute: (k) => attrs.get(k) ?? null,
      setAttribute: (k, v) => attrs.set(k, String(v)),
      closest: (s) => (s.includes('data-np-domain-view-root') ? inventory : null)
    };
  }
  const btnCards = makeBtn('cards');
  const btnTable = makeBtn('table');
  const cardsPanel = { hidden: false, querySelectorAll: () => [card] };
  const tablePanel = { hidden: true };
  const cardBody = {
    children: [],
    replaceChildren(...nodes) { this.children = nodes; }
  };
  const card = {
    open: true,
    isConnected: true,
    dataset: { siteId: '7', siteUrl: '/sites/7' },
    matches: (s) => s === 'details[data-np-domain-card]',
    querySelector: (s) => (s === '[data-np-domain-card-body]' ? cardBody : null)
  };
  const inventory = {
    dataset: {},
    matches: (s) => s.includes('np-domain-inventory'),
    closest: (s) => (s.includes('np-domain-inventory') ? inventory : null),
    querySelector(s) {
      if (s === '[data-np-domain-cards-panel]') return cardsPanel;
      if (s === '.np-table-scroll') return tablePanel;
      return null;
    },
    querySelectorAll(s) {
      if (s.includes('data-np-domain-view-root')) return [inventory];
      if (s === '[data-np-domain-view]') return [btnCards, btnTable];
      if (s === '[data-np-list-row]') return [{ dataset: { siteId: '7' }, hidden: false }];
      return [];
    }
  };
  const switcherSelect = {
    value: '/sites/9',
    matches: (s) => s === 'select[data-np-domain-switcher]',
    closest: () => null
  };
  const document = {
    documentElement: {},
    createElement: (tag) => ({ tagName: tag, className: '', textContent: '', attributes: new Map(), setAttribute(k, v) { this.attributes.set(k, v); }, append(...n) { this.children = n; } }),
    importNode: (node) => node,
    querySelector: () => null,
    querySelectorAll: (s) => (s.includes('np-domain-inventory') ? [inventory] : []),
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const toolsFragment = { id: 'tools' };
  const window = {
    document,
    addEventListener() {},
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v))
    },
    NakpanelUI: {
      navigate: (url) => navigated.push(url),
      fetch: async (url, init) => {
        fetchCalls.push({ url, init });
        if (shouldFail) throw new Error('Network error');
        return { text: async () => '<div data-np-fragment="domain-card-tools">Tools</div>' };
      }
    }
  };
  class DOMParser {
    parseFromString() {
      return { querySelector: (s) => (s === '[data-np-fragment="domain-card-tools"]' ? toolsFragment : null) };
    }
  }

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/domains.js'), 'utf8'), {
    window,
    document,
    DOMParser
  });

  // Default for 1 row is 'cards'
  assert.equal(inventory.dataset.npActiveView, 'cards');
  assert.equal(cardsPanel.hidden, false);
  assert.equal(tablePanel.hidden, true);

  // Switch to table
  docListeners.click.forEach((fn) => fn({ target: { closest: (s) => (s === '[data-np-domain-view]' ? btnTable : null) } }));
  assert.equal(inventory.dataset.npActiveView, 'table');
  assert.equal(cardsPanel.hidden, true);
  assert.equal(tablePanel.hidden, false);
  assert.equal(storage.get('nakpanel:sites-view'), 'table');

  // Open card -> fails -> renders retry -> retry succeeds
  docListeners.toggle.forEach((fn) => fn({ target: card }));
  await new Promise((r) => setImmediate(r));
  assert.equal(fetchCalls[0].url, '/sites/7');
  assert.equal(fetchCalls[0].init.headers['X-Nakpanel-Target'], 'domain-card-tools');
  assert.equal(fetchCalls[0].init.headers['X-Nakpanel-Keep-Shell'], 'true');
  assert.equal(cardBody.children[0].className, 'np-domain-card-error');

  shouldFail = false;
  const retryBtn = { closest: (s) => (s === '[data-np-domain-card-retry]' ? retryBtn : (s === 'details[data-np-domain-card]' ? card : null)) };
  docListeners.click.forEach((fn) => fn({ target: retryBtn }));
  await new Promise((r) => setImmediate(r));
  assert.equal(card.dataset.npCardLoaded, 'true');
  assert.equal(cardBody.children[0], toolsFragment);

  // Quick-switcher select change
  docListeners.change.forEach((fn) => fn({ target: switcherSelect }));
  assert.deepEqual(navigated, ['/sites/9']);
});

test('app.js supports sticky dirty bar reset, inline AJAX toggles, shell toggles, and cockpit pulse', async () => {
  const vm = require('node:vm');
  const { createLifecycle } = require('./static/navigation.js');
  const docListeners = {};
  const formListeners = {};
  const storage = new Map();
  const fetchCalls = [];
  const toastMessages = [];
  let inlineShouldFail = false;

  function makeClassList(initial = []) {
    const set = new Set(initial);
    return {
      add: (c) => set.add(c),
      remove: (c) => set.delete(c),
      toggle: (c, on) => (on === undefined ? (set.has(c) ? set.delete(c) : set.add(c)) : (on ? set.add(c) : set.delete(c))),
      contains: (c) => set.has(c)
    };
  }

  const dirtyBar = { hidden: true, classList: makeClassList() };
  const dirtySubmit = { disabled: true };
  const dirtyInput = {
    name: 'title',
    type: 'text',
    value: 'initial',
    defaultValue: 'initial',
    dispatchEvent() {}
  };
  const dirtyForm = {
    dataset: {},
    elements: [dirtyInput, dirtySubmit],
    hasAttribute: () => false,
    reset() { dirtyInput.value = dirtyInput.defaultValue; },
    querySelector: (s) => (s === '[data-np-dirty-bar]' ? dirtyBar : (s === '[data-np-dirty-submit]' ? dirtySubmit : null)),
    addEventListener(type, fn) { (formListeners[type] ||= []).push(fn); }
  };
  const resetBtn = {
    matches: () => false,
    closest: (s) => (s === '[data-np-dirty-reset]' ? resetBtn : (s === '[data-np-dirty-guard]' ? dirtyForm : null))
  };

  const inlineStatus = { textContent: '', hidden: true, classList: makeClassList() };
  const inlineCheckbox = {
    type: 'checkbox',
    name: 'tls_auto_renew',
    value: 'true',
    checked: true,
    disabled: false,
    classList: makeClassList(),
    matches: (s) => s === 'input[type="checkbox"]',
    closest: (s) => (s === 'form[data-np-inline-toggle]' ? inlineForm : null)
  };
  const inlineForm = {
    action: 'https://panel.test/sites/7/tls-auto-renew',
    dataset: {},
    classList: makeClassList(),
    querySelector: (s) => (s === '[data-np-inline-status]' ? inlineStatus : null)
  };

  const themeLabel = { textContent: '' };
  const themeBtn = {
    dataset: {},
    attrs: new Map(),
    matches: () => false,
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    querySelector: (s) => (s === '[data-np-theme-label]' ? themeLabel : null),
    closest: (s) => (s === '[data-np-theme-toggle]' ? themeBtn : null)
  };
  const sidebarBtn = {
    dataset: {},
    attrs: new Map(),
    matches: () => false,
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    closest: (s) => (s === '[data-np-sidebar-toggle]' ? sidebarBtn : null)
  };

  const pulseHost = { textContent: '' };
  const pulseCPU = { textContent: '' };
  const pulseCPUMeter = { style: {}, setAttribute() {} };
  const pulseRAM = { textContent: '' };
  const pulseRAMDetail = { textContent: '' };
  const pulseRAMMeter = { style: {}, setAttribute() {} };
  const pulseDisk = { textContent: '' };
  const pulseDiskDetail = { textContent: '' };
  const pulseDiskMeter = { style: {}, setAttribute() {} };
  const pulseUptime = { textContent: '' };
  const pulseServices = {
    children: [],
    querySelectorAll: () => [],
    replaceChildren(...n) { this.children = n; },
    appendChild(n) { this.children.push(n); }
  };
  const pulse = {
    isConnected: true,
    dataset: {},
    querySelector(s) {
      return {
        '[data-np-pulse-host]': pulseHost,
        '[data-np-pulse-cpu]': pulseCPU,
        '[data-np-pulse-cpu-meter]': pulseCPUMeter,
        '[data-np-pulse-ram]': pulseRAM,
        '[data-np-pulse-ram-detail]': pulseRAMDetail,
        '[data-np-pulse-ram-meter]': pulseRAMMeter,
        '[data-np-pulse-disk]': pulseDisk,
        '[data-np-pulse-disk-detail]': pulseDiskDetail,
        '[data-np-pulse-disk-meter]': pulseDiskMeter,
        '[data-np-pulse-uptime]': pulseUptime,
        '[data-np-pulse-services]': pulseServices
      }[s] || null;
    }
  };

  const metaScheme = { content: 'light dark' };
  const winListeners = {};
  let mediaChangeFn = null;
  const document = {
    hidden: false,
    documentElement: { dataset: { npTheme: 'light', npSidebarCollapsed: 'false' }, classList: makeClassList() },
    body: { classList: makeClassList() },
    createElement: (tag) => ({ tagName: tag, className: '', textContent: '', setAttribute() {} }),
    getElementById: () => null,
    querySelector: (s) => (s === 'meta[name="color-scheme"]' ? metaScheme : null),
    querySelectorAll(s) {
      if (s === '[data-np-dirty-guard]') return [dirtyForm];
      if (s === '[data-np-sidebar-toggle]') return [sidebarBtn];
      if (s === '[data-np-theme-toggle]') return [themeBtn];
      if (s === '[data-np-cockpit-pulse]') return [pulse];
      return [];
    },
    contains: () => true,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };

  class MockFormData {
    constructor(form) {
      this.entries = form === inlineForm && inlineCheckbox.checked ? [['tls_auto_renew', 'true']] : [];
    }
    [Symbol.iterator]() { return this.entries[Symbol.iterator](); }
  }

  const fetchImpl = async (url, init) => {
    fetchCalls.push({ url, init });
    if (String(url).includes('/tools-settings/inventory')) {
      return {
        ok: true,
        json: async () => ({
          ok: true,
          cached: true,
          inventory: {
            hostname: 'node-1.example',
            operating_system: 'Ubuntu 26.04',
            cpu_count: 4,
            load_average: [1.0, 0.8, 0.5],
            uptime_seconds: 90060,
            memory: { total_bytes: 8 * 1024 * 1024 * 1024, available_bytes: 4 * 1024 * 1024 * 1024 },
            filesystems: [{ mountpoint: '/', total_bytes: 100 * 1024 * 1024 * 1024, available_bytes: 60 * 1024 * 1024 * 1024 }],
            services: [
              { id: 'web', display_name: 'Nginx', available: true, active_state: 'active' },
              { id: 'dns', display_name: 'PowerDNS', available: true, active_state: 'inactive' },
              { id: 'mail', display_name: 'Postfix', available: true, active_state: 'failed' }
            ],
            php_handlers: [
              { id: 'php84', version: '8.4', service_id: 'php-8.4', state: 'ready' }
            ]
          }
        })
      };
    }
    if (inlineShouldFail) throw new Error('TLS policy locked');
    return { ok: true, json: async () => ({ ok: true, notice: 'Certificate auto-renewal updated.' }) };
  };

  const window = {
    document,
    fetch: fetchImpl,
    location: { href: 'https://panel.test/dashboard', pathname: '/dashboard', search: '' },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v))
    },
    matchMedia: (q) => ({
      matches: false,
      addEventListener(type, fn) { if (type === 'change' && (!q || q.includes('prefers-color-scheme'))) mediaChangeFn = fn; }
    }),
    addEventListener(type, fn) { (winListeners[type] ||= []).push(fn); },
    NakpanelToasts: { show: (msg, tone) => toastMessages.push({ msg, tone }) },
    NakpanelUI: {
      lifecycle: createLifecycle(),
      createDialogController: () => ({ prepare() {}, unmount() {}, open() {}, close() {}, prefill() {}, top: () => null }),
      fetch: fetchImpl,
      setBusy() {}
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
    window,
    document,
    URL,
    URLSearchParams,
    FormData: MockFormData,
    AbortController,
    WeakMap,
    Set,
    Event: class { constructor(type) { this.type = type; } }
  });

  // 1. Sticky dirty bar tracks baseline & revert & reset
  assert.equal(dirtyForm.dataset.npDirty, 'false');
  assert.equal(dirtyBar.hidden, true);
  dirtyInput.value = 'changed';
  formListeners.input.forEach((fn) => fn());
  assert.equal(dirtyForm.dataset.npDirty, 'true');
  assert.equal(dirtyBar.hidden, false);
  dirtyInput.value = 'initial';
  formListeners.input.forEach((fn) => fn());
  assert.equal(dirtyForm.dataset.npDirty, 'false');
  assert.equal(dirtyBar.hidden, true);

  dirtyInput.value = 'changed-again';
  formListeners.input.forEach((fn) => fn());
  assert.equal(dirtyForm.dataset.npDirty, 'true');
  docListeners.click.forEach((fn) => fn({ target: resetBtn, preventDefault() {} }));
  assert.equal(dirtyInput.value, 'initial');
  assert.equal(dirtyForm.dataset.npDirty, 'false');
  assert.equal(dirtyBar.hidden, true);

  // 2. Inline AJAX toggle saves and reverts on error
  docListeners.change.forEach((fn) => fn({ target: inlineCheckbox }));
  await new Promise((r) => setImmediate(r));
  assert.equal(inlineStatus.textContent, 'Saved');
  assert.equal(inlineCheckbox.disabled, false);
  assert.equal(toastMessages.at(-1).msg, 'Certificate auto-renewal updated.');

  inlineShouldFail = true;
  inlineCheckbox.checked = false;
  docListeners.change.forEach((fn) => fn({ target: inlineCheckbox }));
  await new Promise((r) => setImmediate(r));
  assert.equal(inlineCheckbox.checked, true, 'checkbox reverts on failure');
  assert.equal(inlineStatus.textContent, 'TLS policy locked');
  assert.equal(inlineStatus.classList.contains('is-error'), true);

  // 3. Sidebar & theme toggles
  docListeners.click.forEach((fn) => fn({ target: sidebarBtn, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'true');
  assert.equal(storage.get('np-sidebar-collapsed'), 'true');
  assert.equal(sidebarBtn.getAttribute('aria-expanded'), 'false');
  assert.equal(sidebarBtn.getAttribute('aria-pressed'), 'true');
  assert.equal(sidebarBtn.getAttribute('aria-label'), 'Expand sidebar');
  assert.equal(sidebarBtn.getAttribute('title'), 'Expand sidebar');
  assert.equal(sidebarBtn.getAttribute('data-np-tooltip'), 'Expand sidebar ([)');

  docListeners.click.forEach((fn) => fn({ target: themeBtn, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npTheme, 'dark');
  assert.equal(storage.get('np-theme'), 'dark');
  assert.equal(themeBtn.getAttribute('aria-pressed'), 'true');
  assert.equal(themeBtn.getAttribute('aria-label'), 'Switch to light theme');
  assert.equal(themeBtn.getAttribute('title'), 'Switch to light theme');
  assert.equal(metaScheme.content, 'dark');
  assert.equal(themeLabel.textContent, 'Light mode');

  // OS matchMedia listener syncs when theme is system/unset
  storage.set('np-theme', 'system');
  if (mediaChangeFn) mediaChangeFn({ matches: false });
  assert.equal(document.documentElement.dataset.npTheme, 'light');
  assert.equal(metaScheme.content, 'light dark');

  // Cross-tab storage sync for theme and collapsed sidebar
  (winListeners.storage || []).forEach((fn) => fn({ key: 'np-theme', newValue: 'dark' }));
  assert.equal(document.documentElement.dataset.npTheme, 'dark');
  (winListeners.storage || []).forEach((fn) => fn({ key: 'np-sidebar-collapsed', newValue: 'false' }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'false');
  assert.equal(sidebarBtn.getAttribute('aria-label'), 'Collapse sidebar');
  assert.equal(sidebarBtn.getAttribute('data-np-tooltip'), 'Collapse sidebar ([)');

  // Keyboard '[' toggles sidebar collapse, but ignores input elements
  docListeners.keydown.forEach((fn) => fn({ key: '[', target: { tagName: 'INPUT' }, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'false');
  docListeners.keydown.forEach((fn) => fn({ key: '[', target: { tagName: 'BODY' }, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'true');
  assert.equal(sidebarBtn.getAttribute('data-np-tooltip'), 'Expand sidebar ([)');
  docListeners.keydown.forEach((fn) => fn({ key: '[', target: { tagName: 'BODY' }, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'false');

  // 4. Cockpit live pulse
  await new Promise((r) => setImmediate(r));
  assert.equal(pulseHost.textContent, 'node-1.example · Ubuntu 26.04 · cached');
  assert.equal(pulseCPU.textContent, '1.00 (4 CPU)');
  assert.equal(pulseCPUMeter.style.width, '25%');
  assert.equal(pulseRAM.textContent, '50%');
  assert.equal(pulseRAMDetail.textContent, '4.0 GB / 8.0 GB');
  assert.equal(pulseRAMMeter.style.width, '50%');
  assert.equal(pulseDisk.textContent, '40%');
  assert.equal(pulseDiskDetail.textContent, '40 GB / 100 GB');
  assert.equal(pulseDiskMeter.style.width, '40%');
  assert.equal(pulseUptime.textContent, '1d 1h');
  assert.equal(pulseServices.children.length, 4);
  assert.equal(pulseServices.children[0].textContent, 'Nginx: Running');
  assert.equal(pulseServices.children[0].className, 'np-pill np-pill-ok');
  assert.equal(pulseServices.children[1].textContent, 'PowerDNS: Stopped');
  assert.equal(pulseServices.children[1].className, 'np-pill np-pill-pend');
  assert.equal(pulseServices.children[2].textContent, 'Postfix: Failed');
  assert.equal(pulseServices.children[2].className, 'np-pill np-pill-fail');
  assert.equal(pulseServices.children[3].textContent, 'PHP 8.4: Running');
  assert.equal(pulseServices.children[3].className, 'np-pill np-pill-ok');
});

test('mobile drawer manages scrim, inert main area, Escape close, and focus restoration', () => {
  const vm = require('node:vm');
  const docListeners = {};
  const bodyClasses = new Set();
  let focusedEl = null;

  const menuBtn = {
    attrs: new Map([['aria-expanded', 'false']]),
    matches: () => false,
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    closest: (s) => (s === '[data-np-menu]' ? menuBtn : null),
    focus() { focusedEl = menuBtn; }
  };
  const closeBtn = {
    matches: (s) => s === '[data-np-menu-close]',
    closest: (s) => (s === '[data-np-menu-close]' ? closeBtn : null),
    focus() { focusedEl = closeBtn; }
  };
  const sideToggle = { dataset: {}, setAttribute() {} };
  const scrim = { hidden: true };
  const routedMain = { inert: false };
  let openDialog = null;
  let mobileViewport = true;
  let desktopCrossFn = null;
  const body = {
    classList: {
      add: (c) => bodyClasses.add(c),
      remove: (c) => bodyClasses.delete(c),
      contains: (c) => bodyClasses.has(c),
      toggle: (c, force) => (force === undefined ? (bodyClasses.has(c) ? bodyClasses.delete(c) : bodyClasses.add(c)) : (force ? bodyClasses.add(c) : bodyClasses.delete(c)))
    }
  };
  const document = {
    documentElement: { dataset: { npTheme: 'light', npSidebarCollapsed: 'false' }, classList: { add() {} } },
    body,
    querySelector(s) {
      return {
        '[data-np-menu]': menuBtn,
        '.np-mobile-scrim': scrim,
        '.np-mobile-close': closeBtn,
        '.np-routed-main': routedMain,
        'dialog[open]': openDialog
      }[s] || null;
    },
    querySelectorAll: (s) => (s === '[data-np-sidebar-toggle]' ? [sideToggle] : []),
    contains: () => true,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    location: { href: 'https://panel.test/dashboard', search: '' },
    matchMedia: (q) => ({
      matches: q.includes('max-width: 760px') ? mobileViewport : !mobileViewport,
      addEventListener(_t, fn) { if (q.includes('min-width: 761px')) desktopCrossFn = fn; }
    }),
    addEventListener() {},
    NakpanelUI: {
      lifecycle: { onMount() {}, signal: () => new AbortController().signal },
      createDialogController: () => ({ prepare() {}, unmount() {}, open() {}, close() {}, prefill() {}, top: () => null }),
      fetch: async () => ({ ok: true, json: async () => ({}) }),
      setBusy() {}
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
    window,
    document,
    URL,
    URLSearchParams,
    FormData: class {},
    AbortController,
    WeakMap,
    Set,
    Event: class { constructor(type) { this.type = type; } }
  });

  assert.equal(typeof window.NakpanelUI.toggleSidebar, 'function');
  assert.equal(typeof window.NakpanelUI.toggleTheme, 'function');

  // Mobile viewport ignores '[' sidebar collapse shortcut
  docListeners.keydown.forEach((fn) => fn({ key: '[', target: { tagName: 'BODY' }, preventDefault() {} }));
  assert.equal(document.documentElement.dataset.npSidebarCollapsed, 'false');

  docListeners.click.forEach((fn) => fn({ target: menuBtn, preventDefault() {} }));
  assert.equal(bodyClasses.has('np-sidebar-open'), true);
  assert.equal(menuBtn.getAttribute('aria-expanded'), 'true');
  assert.equal(scrim.hidden, false);
  assert.equal(routedMain.inert, true);
  assert.equal(focusedEl, closeBtn);

  // Open dialog owns Escape while active
  openDialog = { open: true };
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  assert.equal(bodyClasses.has('np-sidebar-open'), true);
  openDialog = null;

  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  assert.equal(bodyClasses.has('np-sidebar-open'), false);
  assert.equal(menuBtn.getAttribute('aria-expanded'), 'false');
  assert.equal(scrim.hidden, true);
  assert.equal(routedMain.inert, false);
  assert.equal(focusedEl, menuBtn);

  // Crossing desktop breakpoint clears open mobile drawer and main inert lock
  docListeners.click.forEach((fn) => fn({ target: menuBtn, preventDefault() {} }));
  assert.equal(routedMain.inert, true);
  mobileViewport = false;
  if (desktopCrossFn) desktopCrossFn({ matches: true });
  assert.equal(bodyClasses.has('np-sidebar-open'), false);
  assert.equal(routedMain.inert, false);
});

test('domains.js stops propagation on .np-domain-card-head a[href] clicks including Cmd/Ctrl+click', () => {
  const vm = require('node:vm');
  const docListeners = {};
  const linkListeners = {};
  const navigated = [];
  let propagated = 0;

  const link = {
    href: 'https://panel.test/sites/7/files',
    dataset: {},
    addEventListener(type, fn) { (linkListeners[type] ||= []).push(fn); },
    closest: (s) => (s === '.np-domain-card-head a[href]' ? link : null)
  };
  const document = {
    documentElement: {},
    querySelector: () => null,
    querySelectorAll: (s) => (s === '.np-domain-card-head a[href]' ? [link] : []),
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    addEventListener() {},
    NakpanelUI: { navigate: (url) => navigated.push(url) }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/domains.js'), 'utf8'), {
    window,
    document,
    DOMParser: class {}
  });

  // Plain click stops propagation and triggers SPA navigate
  let stopped = false, prevented = false;
  linkListeners.click.forEach((fn) => fn({
    target: link,
    button: 0,
    stopPropagation() { stopped = true; },
    preventDefault() { prevented = true; }
  }));
  assert.equal(stopped, true);
  assert.equal(prevented, true);
  assert.deepEqual(navigated, ['https://panel.test/sites/7/files']);

  // Cmd/Ctrl+click stops propagation (no <details> toggle) without preventing default browser tab open
  let modStopped = false, modPrevented = false;
  linkListeners.click.forEach((fn) => fn({
    target: link,
    metaKey: true,
    stopPropagation() { modStopped = true; },
    preventDefault() { modPrevented = true; }
  }));
  assert.equal(modStopped, true);
  assert.equal(modPrevented, false);
  assert.equal(navigated.length, 1);

  // Document-level click fallback also calls stopPropagation
  let docStopped = false;
  docListeners.click.forEach((fn) => fn({
    target: link,
    ctrlKey: true,
    stopPropagation() { docStopped = true; },
    preventDefault() { propagated++; }
  }));
  assert.equal(docStopped, true);
  assert.equal(propagated, 0);
});

test('app.js file editor drawer, dirty confirmation, multi-button dirty bar, and inline toggle submit work cleanly', async () => {
  const vm = require('node:vm');
  const { createLifecycle } = require('./static/navigation.js');
  const docListeners = {};
  const formListeners = {};
  const lifecycle = createLifecycle();
  let unmountedNodes = [];
  lifecycle.onUnmount((node) => unmountedNodes.push(node));

  function makeClassList(initial = []) {
    const set = new Set(initial);
    return {
      add: (c) => set.add(c),
      remove: (c) => set.delete(c),
      toggle: (c, on) => (on === undefined ? (set.has(c) ? set.delete(c) : set.add(c)) : (on ? set.add(c) : set.delete(c))),
      contains: (c) => set.has(c)
    };
  }

  function makeNode(tag) {
    return {
      tagName: tag.toUpperCase(),
      className: '',
      textContent: '',
      children: [],
      dataset: {},
      attrs: new Map(),
      classList: makeClassList(),
      disabled: false,
      hidden: false,
      setAttribute(k, v) { this.attrs.set(k, String(v)); },
      getAttribute(k) { return this.attrs.get(k) ?? null; },
      hasAttribute(k) { return this.attrs.has(k); },
      append(...nodes) { this.children.push(...nodes); },
      appendChild(node) { this.children.push(node); },
      replaceChildren(...nodes) { this.children = nodes; },
      contains(node) { return node === this || this.children.some((c) => c === node || (c && c.contains && c.contains(node))); },
      querySelector: () => null,
      querySelectorAll: () => []
    };
  }

  const drawerBody = makeNode('div');
  const drawerTitle = makeNode('h2');
  const drawerPath = makeNode('p');
  let closeBtnFocused = false;
  const drawerCloseBtn = { focus() { closeBtnFocused = true; } };
  const drawer = {
    id: 'np-file-editor-drawer',
    open: false,
    textContent: 'Very long file contents that must not be used as confirmation label',
    showModal() { this.open = true; },
    close() { this.open = false; },
    closest: () => null,
    contains: (n) => n === drawerBody,
    querySelector(s) {
      if (s === '[data-np-editor-drawer-body]') return drawerBody;
      if (s === '[data-np-editor-title]') return drawerTitle;
      if (s === '[data-np-editor-path]') return drawerPath;
      if (s === '[data-np-dialog-close]') return drawerCloseBtn;
      if (s === '[data-np-editor-form][data-np-dirty="true"]') return drawer.dirtyForm || null;
      if (s === '[data-np-editor-form]') return drawer.dirtyForm || null;
      return null;
    },
    querySelectorAll: () => []
  };

  const confirmAccept = { textContent: '', className: '' };
  const confirmCopy = { textContent: '' };
  const confirmTitle = { textContent: '' };
  const confirmDialog = {
    id: 'np-confirmation-dialog',
    open: false,
    showModal() { this.open = true; },
    close() { this.open = false; },
    querySelector(s) {
      if (s === '[data-np-confirmation-copy]') return confirmCopy;
      if (s === '#np-confirmation-title') return confirmTitle;
      if (s === '[data-np-confirmation-accept]') return confirmAccept;
      return null;
    },
    querySelectorAll: () => []
  };

  // Multi-button dirty bar + guarded plan editor
  const submit1 = { disabled: true };
  const submit2 = { disabled: true };
  const dirtyBar = { hidden: true, classList: makeClassList() };
  const planInput = {
    name: 'name',
    type: 'text',
    value: 'Pro',
    defaultValue: 'Pro',
    matches: () => false,
    closest: (s) => (s === '[data-np-plan-editor]' ? planForm : null)
  };
  const planForm = {
    dataset: {},
    elements: [planInput, submit1, submit2],
    hasAttribute: (k) => k === 'data-np-dirty-guard',
    closest: (s) => (s === '[data-np-plan-editor]' ? planForm : null),
    querySelector: (s) => (s === '[data-np-dirty-bar]' ? dirtyBar : null),
    querySelectorAll: (s) => (s === '[data-np-dirty-submit]' ? [submit1, submit2] : []),
    addEventListener(t, fn) { (formListeners[t] ||= []).push(fn); }
  };

  // Inline toggle with submit guard & tls_auto_renew fact row
  const tlsFact = { textContent: 'No' };
  const inlineStatus = { textContent: '', hidden: true, classList: makeClassList() };
  const inlineCheckbox = {
    type: 'checkbox',
    name: 'tls_auto_renew',
    value: 'true',
    checked: true,
    disabled: false,
    classList: makeClassList(),
    matches: (s) => s === 'input[type="checkbox"]',
    closest: (s) => (s === 'form[data-np-inline-toggle]' ? inlineForm : null)
  };
  const inlineForm = {
    action: 'https://panel.test/sites/7/tls-auto-renew',
    dataset: {},
    classList: makeClassList(),
    matches: () => false,
    closest(s) {
      if (s === 'form[data-np-inline-toggle]') return inlineForm;
      if (s === '[data-np-tls-workspace]') return { querySelector: (sel) => (sel === '[data-np-tls-auto-renew-value]' ? tlsFact : null) };
      return null;
    },
    querySelector(s) {
      if (s === '[data-np-inline-status]') return inlineStatus;
      if (s === 'input[type="checkbox"]') return inlineCheckbox;
      return null;
    }
  };

  const editLink = {
    href: 'https://panel.test/sites/7/files/edit?path=index.php',
    dataset: {},
    matches: () => false,
    closest(s) {
      if (s.includes('.np-file-menu')) return editLink;
      return null;
    }
  };
  const editLink2 = {
    href: 'https://panel.test/sites/7/files/edit?path=config.php',
    dataset: {},
    matches: () => false,
    closest(s) {
      if (s.includes('.np-file-menu')) return editLink2;
      return null;
    }
  };

  const pendingFetches = [];
  const fetchImpl = (url, opts) => {
    if (String(url).includes('/files/edit')) {
      return new Promise((resolve, reject) => {
        pendingFetches.push({ url, signal: opts.signal, resolve, reject });
      });
    }
    if (String(url).includes('/tls-auto-renew')) {
      return Promise.resolve({ ok: true, json: async () => ({ ok: true, tls_auto_renew: true, notice: 'Updated' }) });
    }
    return Promise.resolve({ ok: true, json: async () => ({ ok: true }) });
  };

  const document = {
    hidden: false,
    documentElement: { dataset: {}, classList: makeClassList() },
    body: { classList: makeClassList() },
    createElement: makeNode,
    getElementById: (id) => (id === 'np-file-editor-drawer' ? drawer : (id === 'np-confirmation-dialog' ? confirmDialog : null)),
    querySelector: (s) => (s === '[data-np-tls-auto-renew-value]' ? tlsFact : null),
    querySelectorAll(s) {
      if (s === '[data-np-dirty-guard]') return [planForm];
      return [];
    },
    contains: () => true,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };

  class MockFormData {
    constructor(f) { this.entries = f === inlineForm ? [['tls_auto_renew', 'true']] : []; }
    [Symbol.iterator]() { return this.entries[Symbol.iterator](); }
  }

  const window = {
    document,
    fetch: fetchImpl,
    location: { href: 'https://panel.test/sites/7/files', pathname: '/sites/7/files', search: '' },
    addEventListener() {},
    NakpanelUI: {
      lifecycle,
      createDialogController: (opts) => ({
        prepare() {},
        unmount() {},
        open(d) { d.showModal(); },
        close(d) { d.close(); if (opts && opts.onClose) opts.onClose(d); },
        prefill() {},
        top: () => (confirmDialog.open ? confirmDialog : (drawer.open ? drawer : null))
      }),
      fetch: fetchImpl,
      setBusy() {}
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
    window,
    document,
    URL,
    URLSearchParams,
    FormData: MockFormData,
    AbortController,
    WeakMap,
    Set,
    Event: class { constructor(type) { this.type = type; } }
  });

  // 1. Rapid file editor opens abort prior fetch, unmount body, ignore stale response, populate new selectors
  docListeners.click.forEach((fn) => fn({ target: editLink, preventDefault() {} }));
  assert.equal(drawer.open, true);
  assert.equal(pendingFetches.length, 1);
  assert.ok(unmountedNodes.includes(drawerBody));

  docListeners.click.forEach((fn) => fn({ target: editLink2, preventDefault() {} }));
  assert.equal(pendingFetches[0].signal.aborted, true);
  assert.equal(pendingFetches.length, 2);

  // Resolve stale first fetch -> must be ignored
  pendingFetches[0].resolve({ json: async () => ({ ok: true, path: 'index.php', content: 'stale' }) });
  await new Promise((r) => setImmediate(r));
  assert.equal(drawerTitle.textContent, 'Edit file');

  // Resolve second fetch -> populates title, path, form
  pendingFetches[1].resolve({ json: async () => ({ ok: true, path: 'config.php', content: '<?php' }) });
  await new Promise((r) => setImmediate(r));
  assert.equal(drawerTitle.textContent, 'config.php');
  assert.equal(drawerPath.textContent, 'public_html/config.php');

  // 2. Dirty drawer Escape confirmation uses "Discard" label (not dialog text) and focuses close button on cancel
  drawer.dirtyForm = { dataset: { npDirty: 'true' } };
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  assert.equal(confirmDialog.open, true);
  assert.equal(confirmAccept.textContent, 'Discard');
  assert.equal(confirmTitle.textContent, 'Discard?');
  // Cancel via Escape on confirmation dialog -> focuses drawer close button
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  await new Promise((r) => setImmediate(r));
  assert.equal(drawer.open, true);
  assert.equal(closeBtnFocused, true);

  // 3. Multi-button dirty bar enables/disables both buttons, and guarded plan editor reverts cleanly back to clean
  planInput.value = 'Enterprise';
  docListeners.input.forEach((fn) => fn({ target: planInput }));
  formListeners.input.forEach((fn) => fn());
  assert.equal(planForm.dataset.npDirty, 'true');
  assert.equal(submit1.disabled, false);
  assert.equal(submit2.disabled, false);

  planInput.value = 'Pro';
  docListeners.input.forEach((fn) => fn({ target: planInput }));
  formListeners.input.forEach((fn) => fn());
  assert.equal(planForm.dataset.npDirty, 'false');
  assert.equal(submit1.disabled, true);
  assert.equal(submit2.disabled, true);

  // 4. Inline toggle submit interception prevents default and updates [data-np-tls-auto-renew-value]
  let submitPrevented = false;
  docListeners.submit.forEach((fn) => fn({ target: inlineForm, preventDefault() { submitPrevented = true; } }));
  assert.equal(submitPrevented, true);
  await new Promise((r) => setImmediate(r));
  assert.equal(tlsFact.textContent, 'Yes');
});

test('app.js subscription onboarding handles domain normalization, name sync, password toggle, customer filter, plan summary, and submit', async () => {
  const vm = require('node:vm');
  const { createLifecycle } = require('./static/navigation.js');
  const docListeners = {};
  const navigated = [];
  const toastMessages = [];
  const fetchCalls = [];
  let submitShouldFail = false;
  let busyHistory = [];

  function makeClassList(initial = []) {
    const set = new Set(initial);
    return {
      add: (c) => set.add(c),
      remove: (c) => set.delete(c),
      toggle: (c, on) => (on === undefined ? (set.has(c) ? set.delete(c) : set.add(c)) : (on ? set.add(c) : set.delete(c))),
      contains: (c) => set.has(c)
    };
  }

  function makeControl(props = {}) {
    const attrs = new Map();
    return Object.assign({
      value: '',
      checked: false,
      disabled: false,
      required: false,
      hidden: false,
      type: 'text',
      textContent: '',
      dataset: {},
      attrs,
      matches(sel) {
        return sel.split(',').some((part) => {
          part = part.trim();
          if (part === '[data-np-onboarding-domain]') return this.isDomain;
          if (part === '[data-np-onboarding-name]') return this.isName;
          if (part === '[data-np-create-first-site]') return this.isCreateSite;
          if (part === '[data-np-onboarding-plan]') return this.isPlan;
          if (part === '[data-np-onboarding-login-toggle]') return this.isLoginToggle;
          if (part === '[data-np-onboarding-ssl]') return this.isSSL;
          if (part === '[data-np-onboarding-php]') return this.isPHP;
          if (part === '[data-np-customer-select]') return this.isCustomerSelect;
          if (part === '[data-np-customer-filter]') return this.isCustomerFilter;
          if (part === 'input[name="customer_mode"]') return this.name === 'customer_mode';
          if (part === '[data-np-toggle-password]') return this.isTogglePassword;
          return false;
        });
      },
      closest(sel) {
        if (sel === 'form[data-np-onboarding]' || sel === 'form') return form;
        if (sel === '.np-password-field') return passwordField;
        if (sel === '[data-np-toggle-password]') return this.isTogglePassword ? this : null;
        return null;
      },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.get(k) ?? null; },
      hasAttribute(k) { return attrs.has(k); },
      focus() {},
      dispatchEvent() {}
    }, props);
  }

  const errorEl = makeControl({ hidden: true });
  const createSiteCheck = makeControl({ name: 'create_site', type: 'checkbox', checked: true, isCreateSite: true });
  const domainInput = makeControl({ name: 'domain', isDomain: true });
  const sslInput = makeControl({ name: 'secure_with_ssl', type: 'checkbox', checked: true, isSSL: true });
  const sslNote = makeControl({ hidden: true });
  const firstSiteBox = { hidden: false, querySelectorAll: () => [domainInput, sslInput] };
  const nameInput = makeControl({ name: 'subscription_name', isName: true });

  const planOptionStarter = {
    value: '10',
    textContent: 'Starter',
    dataset: {
      planName: 'Starter', price: '$19.00 / mo', disk: '10 GB', sites: '3', databases: '5',
      mailboxes: '10', backups: '7', bandwidth: '100 GB', allowTls: 'true', allowDns: 'true',
      allowSsh: 'false', allowBackups: 'true', defaultPhp: '8.4', phpVersions: '8.4,8.3'
    }
  };
  const planOptionBasic = {
    value: '11',
    textContent: 'Basic',
    dataset: {
      planName: 'Basic', price: '$5.00 / mo', disk: '2 GB', sites: '1', databases: '1',
      mailboxes: '0', backups: '1', bandwidth: '20 GB', allowTls: 'false', allowDns: 'false',
      allowSsh: 'false', allowBackups: 'false', defaultPhp: '8.3', phpVersions: '8.3'
    }
  };
  const planSelect = makeControl({
    name: 'plan_id',
    isPlan: true,
    value: '10',
    selectedIndex: 0,
    options: [planOptionStarter, planOptionBasic],
    replaceChildren(...nodes) { this.options = nodes; }
  });
  const phpSelect = makeControl({
    name: 'php_version',
    isPHP: true,
    children: [],
    replaceChildren(...nodes) { this.children = nodes; this.options = nodes; },
    appendChild(node) { this.children.push(node); }
  });
  const planGate = makeControl({ hidden: true });
  const phpGate = makeControl({ hidden: true });

  const existingRadio = makeControl({ name: 'customer_mode', type: 'radio', value: 'existing', checked: true });
  const newRadio = makeControl({ name: 'customer_mode', type: 'radio', value: 'new', checked: false });
  const custOptEmpty = { value: '', textContent: 'Select customer', selected: false, hidden: false, dataset: {} };
  const custOptAlice = { value: '88', textContent: 'Alice Owner · alice@acme.test', selected: true, hidden: false, dataset: { search: 'alice owner acme corp alice@acme.test' } };
  const custOptBob = { value: '89', textContent: 'Bob Builder · bob@other.test', selected: false, hidden: false, dataset: { search: 'bob builder other llc bob@other.test' } };
  const customerSelect = makeControl({
    name: 'customer_id',
    isCustomerSelect: true,
    value: '88',
    selectedIndex: 1,
    options: [custOptEmpty, custOptAlice, custOptBob],
    replaceChildren(...nodes) { this.options = nodes; }
  });
  const customerFilter = makeControl({ isCustomerFilter: true });
  const customerEmail = makeControl({ name: 'customer_email', type: 'email' });
  const loginToggle = makeControl({ name: 'enable_login', type: 'checkbox', checked: false, isLoginToggle: true });
  const passwordInput = makeControl({ name: 'password', type: 'password', disabled: true, required: false });
  const passwordToggleBtn = makeControl({ isTogglePassword: true });
  const passwordField = {
    querySelector: (s) => (s === '[data-np-generated-password]' ? passwordInput : (s === '[data-np-toggle-password]' ? passwordToggleBtn : null))
  };
  const passwordWrap = { hidden: true, querySelector: (s) => (s === 'input[name="password"]' ? passwordInput : null) };
  const existingSection = {
    hidden: false,
    getAttribute: (k) => (k === 'data-np-customer-mode' ? 'existing' : null),
    querySelectorAll: () => [customerFilter, customerSelect]
  };
  const newSection = {
    hidden: true,
    getAttribute: (k) => (k === 'data-np-customer-mode' ? 'new' : null),
    querySelectorAll: () => [customerEmail, loginToggle]
  };
  const submitBtn = makeControl({ type: 'submit' });

  const summaryFields = {
    '[data-np-summary-domain]': { textContent: '' },
    '[data-np-summary-ssl]': { textContent: '' },
    '[data-np-summary-name]': { textContent: '' },
    '[data-np-summary-owner]': { textContent: '' },
    '[data-np-summary-plan]': { textContent: '' },
    '[data-np-summary-price]': { textContent: '' },
    '[data-np-summary-disk]': { textContent: '' },
    '[data-np-summary-sites]': { textContent: '' },
    '[data-np-summary-databases]': { textContent: '' },
    '[data-np-summary-mailboxes]': { textContent: '' },
    '[data-np-summary-backups]': { textContent: '' },
    '[data-np-summary-bandwidth]': { textContent: '' },
    '[data-np-summary-php]': { textContent: '' },
    '[data-np-summary-caps]': { children: [], replaceChildren(...n) { this.children = n; } }
  };
  const summary = { querySelector: (s) => summaryFields[s] || null };
  const dialog = {
    id: 'subscription-onboarding-dialog',
    open: true,
    showModal() { this.open = true; },
    close() { this.open = false; },
    closest: () => null,
    querySelector: () => null,
    querySelectorAll: () => []
  };
  const layout = { querySelector: (s) => (s === '[data-np-onboarding-summary]' ? summary : null) };
  const form = {
    action: 'https://panel.test/subscriptions/onboard',
    dataset: {},
    attrs: new Map(),
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    matches: (s) => s.includes('form[data-np-onboarding]'),
    closest(s) {
      if (s === 'form[data-np-onboarding]') return form;
      if (s === '.np-onboarding-layout') return layout;
      if (s === 'dialog') return dialog;
      return null;
    },
    querySelector(s) {
      return {
        'input[name="customer_mode"]:checked': existingRadio.checked ? existingRadio : newRadio,
        '[data-np-onboarding-login-toggle]': loginToggle,
        '[data-np-onboarding-password-wrap]': passwordWrap,
        '[data-np-create-first-site]': createSiteCheck,
        '[data-np-first-site]': firstSiteBox,
        '[data-np-onboarding-domain]': domainInput,
        '[data-np-onboarding-name]': nameInput,
        '[data-np-onboarding-ssl]': sslInput,
        '[data-np-onboarding-ssl-note]': sslNote,
        '[data-np-onboarding-plan]': planSelect,
        '[data-np-onboarding-plan-gate]': planGate,
        '[data-np-onboarding-php]': phpSelect,
        '[data-np-onboarding-php-gate]': phpGate,
        '[data-np-customer-select]': customerSelect,
        '[data-np-onboarding-error]': errorEl,
        'button[type="submit"]': submitBtn
      }[s] || null;
    },
    querySelectorAll(s) {
      if (s === '[data-np-customer-mode]') return [existingSection, newSection];
      if (s.includes('input[type="password"]')) return [passwordInput];
      if (s === '[data-np-toggle-password]') return [passwordToggleBtn];
      return [];
    }
  };

  const document = {
    hidden: false,
    documentElement: { dataset: {}, classList: makeClassList() },
    body: { classList: makeClassList() },
    createElement: (tag) => ({ tagName: tag, className: '', textContent: '', value: '' }),
    getElementById: () => null,
    querySelector: (s) => (s === 'form[data-np-onboarding]' ? form : null),
    querySelectorAll: (s) => (s === 'form[data-np-onboarding]' ? [form] : []),
    contains: () => true,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };

  class MockFormData {
    constructor() {
      this.entries = [
        ['domain', domainInput.value],
        ['subscription_name', nameInput.value],
        ['plan_id', planSelect.value]
      ];
    }
    [Symbol.iterator]() { return this.entries[Symbol.iterator](); }
  }

  const fetchImpl = async (url, init) => {
    fetchCalls.push({ url, init });
    if (submitShouldFail) {
      return { ok: false, json: async () => ({ ok: false, error: 'Domain already exists' }) };
    }
    return { ok: true, json: async () => ({ ok: true, notice: 'Subscription created.', redirect: '/subscriptions/77' }) };
  };

  const window = {
    document,
    fetch: fetchImpl,
    location: { href: 'https://panel.test/subscriptions/new', pathname: '/subscriptions/new', search: '' },
    addEventListener() {},
    NakpanelToasts: { show: (msg, tone) => toastMessages.push({ msg, tone }) },
    NakpanelUI: {
      lifecycle: createLifecycle(),
      createDialogController: () => ({ prepare() {}, unmount() {}, open() {}, close(d) { d.close(); }, prefill() {}, top: () => null }),
      fetch: fetchImpl,
      navigate: (url) => navigated.push(url),
      setBusy: (f, busy) => { busyHistory.push(busy); f.setAttribute('aria-busy', busy ? 'true' : 'false'); }
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
    window,
    document,
    URL,
    URLSearchParams,
    FormData: MockFormData,
    AbortController,
    WeakMap,
    Set,
    Event: class { constructor(type) { this.type = type; } }
  });

  // 1. Initial mount populates summary & PHP default (8.4)
  assert.equal(summaryFields['[data-np-summary-plan]'].textContent, 'Starter');
  assert.equal(summaryFields['[data-np-summary-price]'].textContent, '$19.00 / mo');
  assert.equal(summaryFields['[data-np-summary-owner]'].textContent, 'Alice Owner · alice@acme.test');
  assert.equal(phpSelect.value, '8.4');
  phpSelect.value = '';
  docListeners.input.forEach((fn) => fn({ target: domainInput }));
  assert.equal(phpSelect.value, '', 'refreshing the draft must preserve an explicit Plan default choice');
  assert.equal(summaryFields['[data-np-summary-caps]'].children.length, 4);

  // 2. Domain normalization + subscription_name auto-sync + manual override
  domainInput.value = '  HTTPS://Example.COM/blog/post. ';
  docListeners.focusout.forEach((fn) => fn({ target: domainInput }));
  assert.equal(domainInput.value, 'example.com');
  assert.equal(nameInput.value, 'example.com');
  assert.equal(summaryFields['[data-np-summary-domain]'].textContent, 'example.com');

  nameInput.value = 'Custom Sub';
  docListeners.input.forEach((fn) => fn({ target: nameInput }));
  assert.equal(nameInput.dataset.npManualName, 'true');
  domainInput.value = 'another.example';
  docListeners.input.forEach((fn) => fn({ target: domainInput }));
  assert.equal(nameInput.value, 'Custom Sub', 'manual subscription_name must not be overwritten');

  // 3. Customer filter uses Safari-safe replaceChildren, keeping placeholder & selected option while restoring all on clear
  customerFilter.value = 'acme';
  docListeners.input.forEach((fn) => fn({ target: customerFilter }));
  assert.deepEqual(customerSelect.options, [custOptEmpty, custOptAlice]);
  assert.equal(custOptBob.hidden, false, 'must not rely on <option hidden>');
  customerFilter.value = '';
  docListeners.input.forEach((fn) => fn({ target: customerFilter }));
  assert.deepEqual(customerSelect.options, [custOptEmpty, custOptAlice, custOptBob]);

  // 4. Conditional login password toggle + reveal button + clearing & re-masking on toggle off / mode switch
  existingRadio.checked = false;
  newRadio.checked = true;
  docListeners.change.forEach((fn) => fn({ target: newRadio }));
  assert.equal(passwordWrap.hidden, true);
  assert.equal(passwordInput.disabled, true);
  loginToggle.checked = true;
  docListeners.change.forEach((fn) => fn({ target: loginToggle }));
  assert.equal(passwordWrap.hidden, false);
  assert.equal(passwordInput.disabled, false);
  assert.equal(passwordInput.required, true);

  passwordInput.value = 'VisibleSecret1!';
  docListeners.click.forEach((fn) => fn({ target: passwordToggleBtn }));
  assert.equal(passwordInput.type, 'text');
  assert.equal(passwordToggleBtn.getAttribute('aria-pressed'), 'true');
  // Unchecking enable_login clears and re-masks revealed password
  loginToggle.checked = false;
  docListeners.change.forEach((fn) => fn({ target: loginToggle }));
  assert.equal(passwordInput.value, '');
  assert.equal(passwordInput.type, 'password');
  assert.equal(passwordToggleBtn.getAttribute('aria-pressed'), 'false');

  // Re-enable login, reveal password, then switch customer_mode back to existing -> cleared & re-masked
  loginToggle.checked = true;
  docListeners.change.forEach((fn) => fn({ target: loginToggle }));
  passwordInput.value = 'VisibleSecret2!';
  docListeners.click.forEach((fn) => fn({ target: passwordToggleBtn }));
  assert.equal(passwordInput.type, 'text');
  newRadio.checked = false;
  existingRadio.checked = true;
  docListeners.change.forEach((fn) => fn({ target: existingRadio }));
  assert.equal(passwordInput.value, '');
  assert.equal(passwordInput.type, 'password');
  assert.equal(passwordToggleBtn.getAttribute('aria-pressed'), 'false');

  // Re-enable new mode + login + revealed password for submit tests
  existingRadio.checked = false;
  newRadio.checked = true;
  loginToggle.checked = true;
  docListeners.change.forEach((fn) => fn({ target: loginToggle }));
  docListeners.click.forEach((fn) => fn({ target: passwordToggleBtn }));
  assert.equal(passwordInput.type, 'text');

  // 5. Switching to Basic No-TLS plan updates SSL checkbox + summary + PHP
  planSelect.value = '11';
  planSelect.selectedIndex = 1;
  docListeners.change.forEach((fn) => fn({ target: planSelect }));
  assert.equal(sslInput.checked, false);
  assert.equal(sslInput.disabled, true);
  assert.equal(sslNote.hidden, false);
  assert.equal(phpSelect.value, '8.3');
  assert.equal(summaryFields['[data-np-summary-ssl]'].textContent, 'Not included in plan');

  // 6. Unchecking create_site hides website fields & clears domain required
  createSiteCheck.checked = false;
  docListeners.change.forEach((fn) => fn({ target: createSiteCheck }));
  assert.equal(firstSiteBox.hidden, true);
  assert.equal(domainInput.required, false);
  assert.equal(summaryFields['[data-np-summary-domain]'].textContent, 'No website yet');

  // 7. Submit error outside open modal preserves non-secret fields, shows [data-np-onboarding-error], and toasts
  submitShouldFail = true;
  passwordInput.value = 'SecretPass123!';
  docListeners.submit.forEach((fn) => fn({ target: form, preventDefault() {} }));
  await new Promise((r) => setImmediate(r));
  assert.equal(errorEl.hidden, false);
  assert.equal(errorEl.textContent, 'Domain already exists');
  assert.equal(nameInput.value, 'Custom Sub', 'non-secret fields preserved on error');
  assert.equal(toastMessages.at(-1).tone, 'error');
  assert.equal(dialog.open, true);

  // 8. Submit success clears revealed password, re-masks toggle, closes dialog, toasts, navigates, and keeps submit locked while navigating
  submitShouldFail = false;
  docListeners.submit.forEach((fn) => fn({ target: form, preventDefault() {} }));
  await new Promise((r) => setImmediate(r));
  assert.equal(passwordInput.value, '');
  assert.equal(passwordInput.type, 'password');
  assert.equal(passwordToggleBtn.getAttribute('aria-pressed'), 'false');
  assert.equal(dialog.open, false);
  assert.equal(toastMessages.at(-1).msg, 'Subscription created.');
  assert.deepEqual(navigated, ['/subscriptions/77']);
  assert.deepEqual(busyHistory, [true, false, true]);

  // Double-submit while navigating must be blocked
  const callsBeforeSecondSubmit = fetchCalls.length;
  docListeners.submit.forEach((fn) => fn({ target: form, preventDefault() {} }));
  await new Promise((r) => setImmediate(r));
  assert.equal(fetchCalls.length, callsBeforeSecondSubmit);
});

test('app.js subscription onboarding handles zero active plans, zero customers, provider-scoped plans, dialog reopen reset, and drawer error scroll without toast', async () => {
  const vm = require('node:vm');
  const { createLifecycle } = require('./static/navigation.js');
  const docListeners = {};
  const toastMessages = [];

  function makeClassList(initial = []) {
    const set = new Set(initial);
    return {
      add: (c) => set.add(c),
      remove: (c) => set.delete(c),
      toggle: (c, on) => (on === undefined ? (set.has(c) ? set.delete(c) : set.add(c)) : (on ? set.add(c) : set.delete(c))),
      contains: (c) => set.has(c)
    };
  }

  function makeEl(props = {}) {
    const attrs = new Map();
    return Object.assign({
      value: '',
      checked: false,
      disabled: false,
      required: false,
      hidden: false,
      type: 'text',
      textContent: '',
      dataset: {},
      attrs,
      matches() { return false; },
      closest() { return null; },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.get(k) ?? null; },
      hasAttribute(k) { return attrs.has(k); },
      focus() {}
    }, props);
  }

  // Subtest A: Zero active plans gate
  {
    const submitBtn = makeEl({ type: 'submit' });
    const phpGate = makeEl({ hidden: true });
    const planGate = makeEl({ hidden: true });
    const sslInput = makeEl({ type: 'checkbox', checked: true });
    const sslNote = makeEl({ hidden: true });
    const createSiteCheck = makeEl({ type: 'checkbox', checked: true });
    const domainInput = makeEl({ name: 'domain' });
    const nameInput = makeEl({ name: 'subscription_name' });
    const planSelect = makeEl({ name: 'plan_id', value: '', selectedIndex: -1, options: [], replaceChildren(...n) { this.options = n; } });
    const phpSelect = makeEl({ name: 'php_version', options: [], replaceChildren(...n) { this.options = n; } });
    const summarySSL = { textContent: '' };
    const summaryPHP = { textContent: '' };
    const summaryPlan = { textContent: '' };
    const summary = {
      querySelector: (s) => ({
        '[data-np-summary-ssl]': summarySSL,
        '[data-np-summary-php]': summaryPHP,
        '[data-np-summary-plan]': summaryPlan
      }[s] || null)
    };
    const newRadio = makeEl({ name: 'customer_mode', type: 'radio', value: 'new', checked: true });
    const form = {
      dataset: {},
      attrs: new Map(),
      setAttribute(k, v) { this.attrs.set(k, String(v)); },
      getAttribute(k) { return this.attrs.get(k) ?? null; },
      matches: (s) => s.includes('form[data-np-onboarding]'),
      closest: (s) => (s === '.np-onboarding-layout' ? { querySelector: (sel) => (sel === '[data-np-onboarding-summary]' ? summary : null) } : null),
      querySelector(s) {
        return {
          'input[name="customer_mode"]:checked': newRadio,
          '[data-np-create-first-site]': createSiteCheck,
          '[data-np-onboarding-domain]': domainInput,
          '[data-np-onboarding-name]': nameInput,
          '[data-np-onboarding-ssl]': sslInput,
          '[data-np-onboarding-ssl-note]': sslNote,
          '[data-np-onboarding-plan]': planSelect,
          '[data-np-onboarding-plan-gate]': planGate,
          '[data-np-onboarding-php]': phpSelect,
          '[data-np-onboarding-php-gate]': phpGate,
          'button[type="submit"]': submitBtn
        }[s] || null;
      },
      querySelectorAll: () => []
    };
    const document = {
      hidden: false,
      documentElement: { dataset: {}, classList: makeClassList() },
      body: { dataset: { npRole: 'admin' }, classList: makeClassList() },
      createElement: (tag) => ({ tagName: tag, value: '', textContent: '' }),
      getElementById: () => null,
      querySelector: () => null,
      querySelectorAll: (s) => (s === 'form[data-np-onboarding]' ? [form] : []),
      contains: () => true,
      addEventListener() {}
    };
    const window = {
      document,
      fetch: async () => ({ ok: true, json: async () => ({ ok: true }) }),
      location: { href: 'https://panel.test/subscriptions/new', pathname: '/subscriptions/new', search: '' },
      addEventListener() {},
      NakpanelUI: { lifecycle: createLifecycle(), createDialogController: () => ({ prepare() {}, unmount() {}, open() {}, close() {}, prefill() {}, top: () => null }), setBusy() {} }
    };
    vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
      window, document, URL, URLSearchParams, FormData: class { *[Symbol.iterator]() {} }, AbortController, WeakMap, Set, Event: class { constructor(t) { this.type = t; } }
    });
    assert.equal(submitBtn.disabled, true);
    assert.equal(phpGate.hidden, true, 'php gate must stay hidden when zero active plans exist');
    assert.equal(planGate.hidden, true, 'provider mismatch gate stays hidden when zero active plans exist');
    assert.equal(sslInput.disabled, true);
    assert.equal(sslNote.hidden, true);
    assert.equal(summarySSL.textContent, '—');
    assert.equal(summaryPHP.textContent, 'Select a plan');
    assert.equal(summaryPlan.textContent, 'Select a plan');
  }

  // Subtest B: Provider-scoped plan filtering, zero-customer reseller/admin mode, reopen reset, and drawer error scroll without toast
  const planAdmin = { value: '10', textContent: 'Admin Plan', dataset: { resellerId: '0', planName: 'Admin Plan', allowTls: 'true', defaultPhp: '8.4', phpVersions: '8.4' } };
  const planReseller91 = { value: '20', textContent: 'Acme Plan (Acme)', dataset: { resellerId: '91', planName: 'Acme Plan', allowTls: 'true', defaultPhp: '8.4', phpVersions: '8.4' } };
  const planSelect = makeEl({
    name: 'plan_id',
    value: '10',
    selectedIndex: 0,
    options: [planAdmin, planReseller91],
    replaceChildren(...nodes) { this.options = nodes; },
    matches: (s) => s.includes('[data-np-onboarding-plan]')
  });
  const custPlaceholder = { value: '', textContent: 'Select customer', selected: true, dataset: {} };
  const custAdmin = { value: '1', textContent: 'Admin Cust', selected: false, dataset: { resellerId: '0', search: 'admin cust' } };
  const custReseller91 = { value: '2', textContent: 'Reseller 91 Cust', selected: false, dataset: { resellerId: '91', search: 'reseller 91' } };
  const custReseller92 = { value: '3', textContent: 'Reseller 92 Cust', selected: false, dataset: { resellerId: '92', search: 'reseller 92' } };
  const customerSelect = makeEl({
    name: 'customer_id',
    value: '',
    selectedIndex: 0,
    options: [custPlaceholder, custAdmin, custReseller91, custReseller92],
    replaceChildren(...nodes) { this.options = nodes; },
    matches: (s) => s.includes('[data-np-customer-select]')
  });
  const customerFilter = makeEl({ value: 'stale filter', matches: (s) => s.includes('[data-np-customer-filter]') });
  const existingRadio = makeEl({ name: 'customer_mode', type: 'radio', value: 'existing', checked: true, matches: (s) => s.includes('input[name="customer_mode"]') });
  const newRadio = makeEl({ name: 'customer_mode', type: 'radio', value: 'new', checked: false, matches: (s) => s.includes('input[name="customer_mode"]') });
  const loginToggle = makeEl({ name: 'enable_login', type: 'checkbox', checked: true, matches: (s) => s.includes('[data-np-onboarding-login-toggle]') });
  const passwordInput = makeEl({ name: 'password', type: 'text', value: 'LeakedSecret!', disabled: false });
  const toggleBtn = makeEl({ matches: (s) => s.includes('[data-np-toggle-password]') });
  toggleBtn.setAttribute('aria-pressed', 'true');
  const passwordWrap = { hidden: false, querySelector: (s) => (s === 'input[name="password"]' ? passwordInput : null), querySelectorAll: (s) => (s === '[data-np-toggle-password]' ? [toggleBtn] : []) };
  const detailsEl = { open: true };
  const nameInput = makeEl({ name: 'subscription_name', value: 'Dirty Name', dataset: { npManualName: 'true' } });
  const sslInput = makeEl({ name: 'secure_with_ssl', type: 'checkbox', checked: false, dataset: { npSslManual: 'true' } });
  const domainInput = makeEl({ name: 'domain', value: 'dirty.test' });
  const createSiteCheck = makeEl({ name: 'create_site', type: 'checkbox', checked: true });
  const phpSelect = makeEl({ name: 'php_version', options: [], replaceChildren(...n) { this.options = n; }, appendChild(n) { this.options.push(n); } });
  const planGate = makeEl({ hidden: true });
  const phpGate = makeEl({ hidden: true });
  const errorEl = makeEl({ hidden: false, textContent: 'Old error' });
  const submitBtn = makeEl({ type: 'submit' });
  const drawerBody = { scrollTop: 240 };

  const dialog = {
    id: 'subscription-onboarding-dialog',
    open: true,
    showModal() { this.open = true; },
    close() { this.open = false; },
    closest: () => null,
    querySelector(s) {
      if (s === 'form[data-np-onboarding]') return form;
      if (s === '[data-np-onboarding-error]') return errorEl;
      if (s === '.np-drawer-body') return drawerBody;
      return null;
    },
    querySelectorAll: () => []
  };
  const form = {
    action: 'https://panel.test/subscriptions/onboard',
    dataset: {},
    attrs: new Map(),
    resetCalled: false,
    reset() {
      this.resetCalled = true;
      existingRadio.checked = true;
      newRadio.checked = false;
      loginToggle.checked = false;
      customerSelect.value = '';
      customerSelect.selectedIndex = 0;
      domainInput.value = '';
      nameInput.value = '';
      sslInput.checked = true;
    },
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    matches: (s) => s.includes('form[data-np-onboarding]'),
    closest(s) {
      if (s === 'form[data-np-onboarding]') return form;
      if (s === 'dialog' || s === 'dialog[open]') return dialog.open ? dialog : null;
      return null;
    },
    querySelector(s) {
      return {
        'input[name="customer_mode"]:checked': existingRadio.checked ? existingRadio : newRadio,
        '[data-np-onboarding-login-toggle]': loginToggle,
        '[data-np-onboarding-password-wrap]': passwordWrap,
        '[data-np-create-first-site]': createSiteCheck,
        '[data-np-onboarding-domain]': domainInput,
        '[data-np-onboarding-name]': nameInput,
        '[data-np-onboarding-ssl]': sslInput,
        '[data-np-onboarding-plan]': planSelect,
        '[data-np-onboarding-plan-gate]': planGate,
        '[data-np-onboarding-php]': phpSelect,
        '[data-np-onboarding-php-gate]': phpGate,
        '[data-np-customer-select]': customerSelect,
        '[data-np-customer-filter]': customerFilter,
        '[data-np-onboarding-error]': errorEl,
        'button[type="submit"]': submitBtn
      }[s] || null;
    },
    querySelectorAll(s) {
      if (s === 'details') return [detailsEl];
      if (s.includes('input[type="password"]')) return [passwordInput];
      if (s === '[data-np-toggle-password]') return [toggleBtn];
      return [];
    }
  };
  const document = {
    hidden: false,
    documentElement: { dataset: {}, classList: makeClassList() },
    body: { dataset: { npRole: 'admin' }, classList: makeClassList() },
    createElement: (tag) => ({ tagName: tag, value: '', textContent: '' }),
    getElementById: (id) => (id === 'subscription-onboarding-dialog' ? dialog : null),
    querySelector: (s) => (s === 'form[data-np-onboarding]' ? form : null),
    querySelectorAll: (s) => (s === 'form[data-np-onboarding]' ? [form] : []),
    contains: () => true,
    addEventListener(t, fn) { (docListeners[t] ||= []).push(fn); }
  };
  const trigger = {
    dataset: {},
    attrs: new Map([['data-np-dialog-open', 'subscription-onboarding-dialog']]),
    matches: () => false,
    getAttribute(k) { return this.attrs.get(k) ?? null; },
    hasAttribute(k) { return this.attrs.has(k); },
    closest(s) { return s === '[data-np-dialog-open]' ? this : null; }
  };
  const fetchImpl = async () => ({ ok: false, json: async () => ({ ok: false, error: 'Server validation failed' }) });
  const window = {
    document,
    fetch: fetchImpl,
    location: { href: 'https://panel.test/subscriptions', pathname: '/subscriptions', search: '' },
    addEventListener() {},
    NakpanelToasts: { show: (msg, tone) => toastMessages.push({ msg, tone }) },
    NakpanelUI: {
      lifecycle: createLifecycle(),
      createDialogController: () => ({ prepare() {}, unmount() {}, open() { dialog.showModal(); }, close() { dialog.close(); }, prefill() {}, top: () => null }),
      fetch: fetchImpl,
      setBusy: (f, busy) => f.setAttribute('aria-busy', busy ? 'true' : 'false')
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./static/app.js'), 'utf8'), {
    window, document, URL, URLSearchParams, FormData: class { *[Symbol.iterator]() {} }, AbortController, WeakMap, Set, Event: class { constructor(t) { this.type = t; } }
  });

  // Placeholder customer keeps all plans visible
  assert.deepEqual(planSelect.options.map((o) => o.value), ['10', '20']);

  // Selecting customer with resellerId=91 filters plans to 91
  customerSelect.value = '2';
  customerSelect.selectedIndex = 2;
  docListeners.change.forEach((fn) => fn({ target: customerSelect }));
  assert.deepEqual(planSelect.options.map((o) => o.value), ['20']);
  assert.equal(planGate.hidden, true);
  assert.equal(submitBtn.disabled, false);

  // Selecting customer with resellerId=92 (0 matching plans) shows plan gate and disables submit
  customerSelect.value = '3';
  customerSelect.selectedIndex = 3;
  docListeners.change.forEach((fn) => fn({ target: customerSelect }));
  assert.deepEqual(planSelect.options, []);
  assert.equal(planGate.hidden, false);
  assert.equal(phpGate.hidden, true);
  assert.equal(submitBtn.disabled, true);

  // Switching to new mode as Admin filters to resellerId="0"
  existingRadio.checked = false;
  newRadio.checked = true;
  docListeners.change.forEach((fn) => fn({ target: newRadio }));
  assert.deepEqual(planSelect.options.map((o) => o.value), ['10']);
  assert.equal(planGate.hidden, true);

  // Switching to new mode as Reseller leaves reseller plans visible
  document.body.dataset.npRole = 'reseller';
  docListeners.change.forEach((fn) => fn({ target: newRadio }));
  assert.deepEqual(planSelect.options.map((o) => o.value), ['10', '20']);
  document.body.dataset.npRole = 'admin';

  // Reopening dialog resets dirty state, closes <details>, clears filter/errors/password, and restores options
  dialog.open = false;
  docListeners.click.forEach((fn) => fn({ target: trigger, preventDefault() {} }));
  assert.equal(form.resetCalled, true);
  assert.equal(customerFilter.value, '');
  assert.equal(detailsEl.open, false);
  assert.equal(errorEl.hidden, true);
  assert.equal(passwordInput.value, '');
  assert.equal(passwordInput.type, 'password');
  assert.equal(toggleBtn.getAttribute('aria-pressed'), 'false');
  assert.equal(nameInput.dataset.npManualName, undefined);
  assert.equal(sslInput.dataset.npSslManual, undefined);
  assert.deepEqual(planSelect.options.map((o) => o.value), ['10', '20']);

  // Submitting inside open drawer on error scrolls .np-drawer-body to 0 and skips queued error toast
  drawerBody.scrollTop = 320;
  docListeners.submit.forEach((fn) => fn({ target: form, preventDefault() {} }));
  await new Promise((r) => setImmediate(r));
  assert.equal(drawerBody.scrollTop, 0);
  assert.equal(errorEl.hidden, false);
  assert.equal(errorEl.textContent, 'Server validation failed');
  assert.equal(toastMessages.length, 0, 'drawer errors must not queue an error toast');
});

test('navigation.js intent skips prefetching [data-np-dialog-open] triggers', async () => {
  const vm = require('node:vm');
  const docListeners = {};
  let prefetchCount = 0;
  const dialogTrigger = {
    href: 'https://panel.test/subscriptions/new',
    getAttribute(k) { return k === 'href' ? '/subscriptions/new' : (k === 'data-np-dialog-open' ? 'subscription-onboarding-dialog' : null); },
    hasAttribute(k) { return k === 'data-np-dialog-open'; },
    closest(s) { return s === 'a[href]' ? dialogTrigger : null; }
  };
  const makeNode = (tag) => ({
    tagName: tag,
    textContent: '',
    setAttribute() {},
    append() {},
    appendChild() {},
    querySelector: () => null,
    querySelectorAll: () => []
  });
  const body = Object.assign(makeNode('body'), { className: '', dataset: { npNav: 'on' } });
  const main = makeNode('main');
  const document = {
    title: 'Panel',
    body,
    createElement: makeNode,
    querySelector: (s) => (s === '#main-content' ? main : null),
    querySelectorAll: () => [],
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    location: { href: 'https://panel.test/subscriptions', pathname: '/subscriptions', origin: 'https://panel.test', search: '', hash: '' },
    history: { state: null, replaceState() {}, pushState() {} },
    navigator: {},
    setTimeout,
    clearTimeout,
    addEventListener() {},
    NakpanelUI: {
      fetch: async () => {
        prefetchCount++;
        return {
          ok: true,
          status: 200,
          url: 'https://panel.test/service-plans',
          clone() { return this; },
          headers: { get: (n) => (n === 'Content-Type' ? 'text/html' : null) },
          text: async () => '<template data-np-shell="meta" data-title="Plans"></template><template data-np-shell="sidebar"></template><template data-np-shell="topbar"></template><template data-np-shell="support"></template><div data-np-fragment="main"><h1>Plans</h1></div>'
        };
      },
      createDialogController: () => ({ capture: () => null, restore: () => false })
    }
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('./static/navigation.js'), 'utf8'), {
    window, document, URL, Map, Set, Array, AbortController, navigator: window.navigator
  });
  const normalLink = {
    href: 'https://panel.test/service-plans',
    getAttribute(k) { return k === 'href' ? '/service-plans' : null; },
    hasAttribute() { return false; },
    closest(s) { return s === 'a[href]' ? normalLink : null; }
  };
  docListeners.pointerenter.forEach((fn) => fn({ target: dialogTrigger }));
  docListeners.focusin.forEach((fn) => fn({ target: dialogTrigger }));
  await new Promise((r) => setTimeout(r, 90));
  assert.equal(prefetchCount, 0);
  docListeners.pointerenter.forEach((fn) => fn({ target: normalLink }));
  await new Promise((r) => setTimeout(r, 90));
  assert.equal(prefetchCount, 1);
});

test('collapsed domain filters reflect selections and clear a stale Add domain subscription', () => {
  const add = { href: 'https://panel.test/sites/new?type=php' };
  const subscription = { value: '7' }, health = { value: 'attention' };
  const clear = {}, count = {}, search = { value: '' };
  const elements = {
    '[data-np-domain-cards-panel]': { querySelectorAll: () => [] },
    '[data-np-domain-clear]': clear,
    '[data-np-domain-filter-count]': count,
    '[data-np-list-search]': search,
    '[data-np-list-filter="subscription"]': subscription
  };
  const inventory = {
    ownerDocument: { querySelector: () => add },
    querySelector: selector => elements[selector],
    querySelectorAll: selector => selector === '[data-np-list-filter]' ? [subscription, health] : []
  };
  syncDomainCards(inventory);
  assert.equal(count.textContent, '(2)');
  assert.equal(clear.hidden, false);
  assert.equal(new URL(add.href).searchParams.get('subscription_id'), '7');
  subscription.value = health.value = '';
  search.value = 'example';
  syncDomainCards(inventory);
  assert.equal(count.textContent, '');
  assert.equal(clear.hidden, false);
  assert.equal(add.href, 'https://panel.test/sites/new?type=php');
  search.value = '';
  syncDomainCards(inventory);
  assert.equal(clear.hidden, true);
});
