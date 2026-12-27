const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const {
  parseCommandQuery,
  buildDomainToolJumps,
  buildQuickActions,
  supportPrefixFromPath
} = require('./command-palette.js');

test('supportPrefixFromPath extracts support customer prefix cleanly', () => {
  assert.equal(supportPrefixFromPath('/support/customers/42/sites/7'), '/support/customers/42');
  assert.equal(supportPrefixFromPath('/support/customers/42'), '/support/customers/42');
  assert.equal(supportPrefixFromPath('/sites/7'), '');
  assert.equal(supportPrefixFromPath(''), '');
});

test('search results are listed under readable group names', async () => {
  const source = fs.readFileSync(require.resolve('./command-palette.js'), 'utf8');
  for (const kind of ['customer', 'site', 'subscription', 'reseller', 'plan', 'database', 'mailbox', 'mail_domain', 'setting']) {
    assert.match(source, new RegExp('\\n    ' + kind + ": '[A-Z]"), kind + ' needs a group name');
  }
});

test('parseCommandQuery splits query and matches deduplicated domain tool aliases', () => {
  assert.deepEqual(parseCommandQuery(''), { searchQuery: '', tools: [] });
  const parsed = parseCommandQuery('  example.test   php   tls  https  wp  cron  stats  ');
  assert.equal(parsed.searchQuery, 'example.test');
  assert.deepEqual(
    parsed.tools.map((t) => t.key),
    ['php', 'ssl', 'wordpress', 'scheduled-tasks', 'statistics']
  );

  assert.deepEqual(parseCommandQuery('Acme constructor Corp'), { searchQuery: 'Acme constructor Corp', tools: [] });
  assert.equal(parseCommandQuery('Example Hosting Group php').searchQuery, 'Example Hosting Group');

  const storageTools = parseCommandQuery('alpha files ftp db backups apps laravel composer staging valkey logs');
  assert.equal(storageTools.searchQuery, 'alpha');
  assert.deepEqual(
    storageTools.tools.map((t) => t.key),
    ['files', 'access', 'databases', 'backups', 'applications', 'staging', 'redis', 'logs']
  );

  const webTools = parseCommandQuery('alpha hosting web-server dns mail');
  assert.deepEqual(
    webTools.tools.map((t) => t.key),
    ['hosting', 'dns', 'mail']
  );
});

test('buildDomainToolJumps emits deep links for site results respecting support prefix', () => {
  const results = [
    { kind: 'site', id: 7, label: 'owned.test', url: '/sites/7' },
    { kind: 'customer', id: 12, label: 'Acme Corp', url: '/customers/12' }
  ];
  const jumps = buildDomainToolJumps(results, 'owned php files', '/support/customers/88');
  assert.deepEqual(jumps, [
    {
      label: 'owned.test -> PHP',
      url: '/support/customers/88/sites/7?tab=php',
      kind: 'tool',
      group: 'Website tools',
      detail: ''
    },
    {
      label: 'owned.test -> Files',
      url: '/support/customers/88/sites/7/files',
      kind: 'tool',
      group: 'Website tools',
      detail: ''
    }
  ]);

  const fallbackPrefix = buildDomainToolJumps(
    [{ kind: 'site', id: 9, label: 'client.test', url: '/support/customers/5/sites/9' }],
    'client ssl'
  );
  assert.equal(fallbackPrefix[0].url, '/support/customers/5/sites/9?tab=ssl');
});

test('buildQuickActions returns role-aware actions and current-domain shortcuts', () => {
  const adminActions = buildQuickActions('admin', '/dashboard', '');
  assert.ok(adminActions.some((a) => a.id === 'add-website'));
  assert.ok(adminActions.some((a) => a.id === 'add-customer'));
  assert.ok(adminActions.some((a) => a.id === 'tools-settings'));
  assert.ok(adminActions.some((a) => a.id === 'account-2fa'));
  assert.ok(!adminActions.some((a) => a.id === 'site-php'));

  const clientActions = buildQuickActions('client', '/sites/15?tab=dns', '');
  assert.ok(clientActions.some((a) => a.id === 'add-website'));
  assert.ok(clientActions.some((a) => a.id === 'account-2fa'));
  assert.ok(!clientActions.some((a) => a.id === 'add-customer'));
  assert.ok(!clientActions.some((a) => a.id === 'tools-settings'));
  const phpShortcut = clientActions.find((a) => a.id === 'site-php');
  assert.equal(phpShortcut.url, '/sites/15?tab=php');

  const resellerActions = buildQuickActions('reseller', '/support/customers/3/sites/11/files', '/support/customers/3');
  assert.ok(!resellerActions.some((a) => a.id === 'add-customer'));
  assert.ok(!resellerActions.some((a) => a.id === 'account-2fa'));
  assert.ok(!resellerActions.some((a) => a.url === '/tools-utilities'));
  assert.equal(resellerActions.find((a) => a.id === 'site-files').url, '/support/customers/3/sites/11/files');

  const adminSupportActions = buildQuickActions('admin', '/support/customers/42/sites/7', '/support/customers/42');
  assert.ok(!adminSupportActions.some((a) => a.id === 'add-customer'));
  assert.ok(!adminSupportActions.some((a) => a.id === 'tools-settings'));
  assert.ok(!adminSupportActions.some((a) => a.id === 'account-2fa'));
  assert.equal(adminSupportActions.find((a) => a.id === 'add-website').url, '/support/customers/42/site-new');
  assert.equal(adminSupportActions.find((a) => a.id === 'activity').url, '/support/customers/42/activity');
});

test('command palette browser controller handles Cmd+K, debounced search, keyboard wrapping, and recents', async () => {
  const docListeners = {};
  const storage = new Map();
  const openedDialogs = [];
  const navigated = [];
  const fetches = [];
  const timers = new Map();
  let nextTimer = 1;

  function makeButton(tag) {
    const attrs = new Map();
    const classes = new Set();
    return {
      tagName: tag.toUpperCase(),
      id: '',
      type: 'button',
      className: '',
      textContent: '',
      children: [],
      classList: {
        toggle(name, on) { on ? classes.add(name) : classes.delete(name); },
        contains(name) { return classes.has(name); }
      },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.get(k) ?? null; },
      append(...nodes) { this.children.push(...nodes); },
      scrollIntoView() {},
      closest(sel) {
        return sel === '#np-command-palette [data-np-palette-item]' && attrs.has('data-np-palette-item') ? this : null;
      }
    };
  }

  const resultsBox = {
    children: [],
    replaceChildren(...nodes) { this.children = [...nodes]; },
    appendChild(node) { this.children.push(node); },
    contains(node) { return this.children.includes(node); },
    querySelectorAll(sel) {
      return sel === '[data-np-palette-item]' ? this.children.filter((c) => c.getAttribute('data-np-palette-item') !== null) : [];
    }
  };
  const input = {
    value: '',
    attrs: new Map(),
    focused: false,
    focus() { this.focused = true; },
    select() {},
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    removeAttribute(k) { this.attrs.delete(k); },
    getAttribute(k) { return this.attrs.get(k) ?? null; }
  };
  const dialog = {
    id: 'np-command-palette',
    open: false,
    querySelector(sel) {
      if (sel.includes('data-np-palette-input')) return input;
      if (sel.includes('data-np-palette-results')) return resultsBox;
      return null;
    }
  };
  const document = {
    title: 'example.test · nakpanel',
    activeElement: null,
    documentElement: { dataset: { npTheme: 'light', npSidebarCollapsed: 'false' } },
    body: { dataset: { npRole: 'admin', npOperationsActor: '1:admin' } },
    getElementById(id) { return id === 'np-command-palette' ? dialog : null; },
    querySelector() { return null; },
    createElement: makeButton,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    location: { href: 'https://panel.test/sites/7', pathname: '/sites/7', search: '', assign: (u) => navigated.push(u) },
    localStorage: {
      getItem: (k) => storage.has(k) ? storage.get(k) : null,
      setItem: (k, v) => storage.set(k, String(v))
    },
    setTimeout(fn, delay) { const id = nextTimer++; timers.set(id, { fn, delay }); return id; },
    clearTimeout(id) { timers.delete(id); },
    NakpanelUI: {
      dialogs: {
        open(d) { d.open = true; openedDialogs.push(d.id); },
        close(d) { d.open = false; }
      },
      navigate(url) { navigated.push(url); },
      fetch: async (url) => {
        fetches.push(url);
        return {
          json: async () => ({
            ok: true,
            results: [{ kind: 'site', id: 7, label: 'example.test', url: '/sites/7', detail: 'Active' }]
          })
        };
      }
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./command-palette.js'), 'utf8'), {
    window,
    document,
    URL,
    AbortController
  });

  // Record a recent navigation
  docListeners.nakpanel_navigated = docListeners['nakpanel:navigated'];
  docListeners.nakpanel_navigated.forEach((fn) => fn({ detail: { url: 'https://panel.test/sites/7' } }));
  const savedRecents = JSON.parse(storage.get('nakpanel:recent:1:admin'));
  assert.equal(savedRecents.length, 1);
  assert.equal(savedRecents[0].url, '/sites/7');

  // Cmd+K opens palette
  let prevented = false;
  docListeners.keydown.forEach((fn) => fn({ metaKey: true, key: 'k', preventDefault() { prevented = true; } }));
  assert.equal(prevented, true);
  assert.equal(dialog.open, true);
  assert.equal(input.focused, true);
  assert.deepEqual(openedDialogs, ['np-command-palette']);
  assert.ok(resultsBox.children.length > 1, 'shows recent + quick actions on empty query');

  // Typing "example php" schedules debounced /search?q=example
  input.value = 'example php';
  docListeners.input.forEach((fn) => fn({ target: input }));
  assert.equal(timers.size, 1);
  const timerEntry = Array.from(timers.values())[0];
  timers.clear();
  timerEntry.fn();
  await new Promise((resolve) => setImmediate(resolve));

  assert.deepEqual(fetches, ['/search?q=example']);
  const items = resultsBox.querySelectorAll('[data-np-palette-item]');
  assert.ok(items.length >= 2);
  assert.equal(items[0].children[0].textContent, 'example.test -> PHP');

  // ArrowUp wraps to last item, ArrowDown wraps back to first item
  docListeners.keydown.forEach((fn) => fn({ key: 'ArrowUp', preventDefault() {} }));
  assert.equal(items[items.length - 1].getAttribute('aria-selected'), 'true');
  docListeners.keydown.forEach((fn) => fn({ key: 'ArrowDown', preventDefault() {} }));
  assert.equal(items[0].getAttribute('aria-selected'), 'true');

  // Enter on close button must NOT execute active item
  const closeBtn = { closest: (sel) => sel === '[data-np-dialog-close]' ? closeBtn : null };
  let closeEnterPrevented = false;
  docListeners.keydown.forEach((fn) => fn({ key: 'Enter', target: closeBtn, preventDefault() { closeEnterPrevented = true; } }));
  assert.equal(closeEnterPrevented, false);
  assert.equal(dialog.open, true);

  // Enter on a tab-focused result uses that row even when the input points to the first.
  docListeners.keydown.forEach((fn) => fn({ key: 'Enter', target: items[1], preventDefault() {} }));
  assert.equal(dialog.open, false);
  assert.equal(navigated.at(-1), '/sites/7');

  // Reopen with empty query -> shows items & sets aria-activedescendant;
  // then filter to zero matches -> clears aria-activedescendant, then Escape closes
  input.value = '';
  docListeners.keydown.forEach((fn) => fn({ ctrlKey: true, key: 'k', preventDefault() {} }));
  assert.equal(dialog.open, true);
  assert.ok(input.getAttribute('aria-activedescendant'));
  input.value = 'zzzz-nonexistent-command';
  docListeners.input.forEach((fn) => fn({ target: input }));
  timers.clear();
  assert.equal(input.getAttribute('aria-activedescendant'), null);
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  assert.equal(dialog.open, false);
});

test('command palette scopes search in support view, preserves executed recent label, clears timer on close, and reports search errors', async () => {
  const docListeners = {};
  const storage = new Map();
  const navigated = [];
  const fetches = [];
  const timers = new Map();
  let nextTimer = 1;
  let rejectSearch = false;

  function makeEl(tag) {
    const attrs = new Map();
    const classes = new Set();
    return {
      tagName: tag.toUpperCase(),
      id: '',
      type: 'button',
      className: '',
      textContent: '',
      children: [],
      classList: {
        toggle(name, on) { on ? classes.add(name) : classes.delete(name); },
        contains(name) { return classes.has(name); }
      },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.get(k) ?? null; },
      append(...nodes) { this.children.push(...nodes); },
      scrollIntoView() {},
      closest(sel) {
        return sel === '#np-command-palette [data-np-palette-item]' && attrs.has('data-np-palette-item') ? this : null;
      }
    };
  }

  const resultsBox = {
    children: [],
    replaceChildren(...nodes) { this.children = [...nodes]; },
    appendChild(node) { this.children.push(node); },
    contains(node) { return this.children.includes(node); },
    querySelectorAll(sel) {
      return sel === '[data-np-palette-item]' ? this.children.filter((c) => c.getAttribute('data-np-palette-item') !== null) : [];
    }
  };
  const input = {
    value: '',
    attrs: new Map(),
    focus() {},
    select() {},
    setAttribute(k, v) { this.attrs.set(k, String(v)); },
    removeAttribute(k) { this.attrs.delete(k); },
    getAttribute(k) { return this.attrs.get(k) ?? null; }
  };
  const dialog = {
    id: 'np-command-palette',
    open: false,
    querySelector(sel) {
      if (sel.includes('data-np-palette-input')) return input;
      if (sel.includes('data-np-palette-results')) return resultsBox;
      return null;
    }
  };
  const document = {
    title: 'Domain · nakpanel',
    activeElement: null,
    documentElement: { dataset: {} },
    body: { dataset: { npRole: 'admin', npOperationsActor: '1:admin' } },
    getElementById(id) { return id === 'np-command-palette' ? dialog : null; },
    querySelector() { return null; },
    createElement: makeEl,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    location: { href: 'https://panel.test/support/customers/42/sites/7', pathname: '/support/customers/42/sites/7', search: '', assign: (u) => navigated.push(u) },
    localStorage: {
      getItem: (k) => storage.has(k) ? storage.get(k) : null,
      setItem: (k, v) => storage.set(k, String(v))
    },
    setTimeout(fn, delay) { const id = nextTimer++; timers.set(id, { fn, delay }); return id; },
    clearTimeout(id) { timers.delete(id); },
    NakpanelUI: {
      dialogs: { open(d) { d.open = true; }, close(d) { d.open = false; } },
      navigate(url) {
        navigated.push(url);
        docListeners['nakpanel:navigated'].forEach((fn) => fn({ detail: { url: 'https://panel.test' + url } }));
      },
      fetch: async (url) => {
        fetches.push(url);
        if (rejectSearch) throw new Error('Network failure');
        return {
          ok: true,
          json: async () => ({
            ok: true,
            results: [
              { kind: 'site', id: 7, label: 'example.test', url: '/sites/7', detail: 'Active' },
              { kind: 'subscription', id: 20, label: 'Pro Plan', url: '/subscriptions/20', detail: 'Active' }
            ]
          })
        };
      }
    }
  };

  vm.runInNewContext(fs.readFileSync(require.resolve('./command-palette.js'), 'utf8'), {
    window, document, URL, AbortController
  });

  storage.set('nakpanel:recent:1:admin', JSON.stringify([{url: '/sites/10', label: 'Other customer'}]));
  docListeners.keydown.forEach((fn) => fn({ metaKey: true, key: 'k', preventDefault() {} }));
  assert.ok(!resultsBox.children.some((row) => row.children[0]?.textContent === 'Other customer'));
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));

  // Open palette and search in support context -> appends &support_customer_id=42 and prefixes site/subscription URLs
  docListeners.keydown.forEach((fn) => fn({ metaKey: true, key: 'k', preventDefault() {} }));
  input.value = 'example php';
  docListeners.input.forEach((fn) => fn({ target: input }));
  const timerEntry = Array.from(timers.values())[0];
  timers.clear();
  timerEntry.fn();
  await new Promise((resolve) => setImmediate(resolve));

  assert.deepEqual(fetches, ['/search?q=example&support_customer_id=42']);
  const items = resultsBox.querySelectorAll('[data-np-palette-item]');
  assert.equal(items[0].children[0].textContent, 'example.test -> PHP');

  // Execute tool item -> navigate triggers nakpanel:navigated with generic "Domain · nakpanel" title, but richer label is preserved
  docListeners.keydown.forEach((fn) => fn({ key: 'Enter', target: input, preventDefault() {} }));
  assert.equal(navigated.at(-1), '/support/customers/42/sites/7?tab=php');
  const recents = JSON.parse(storage.get('nakpanel:recent:1:admin:/support/customers/42'));
  assert.equal(recents[0].url, '/support/customers/42/sites/7?tab=php');
  assert.equal(recents[0].label, 'example.test -> PHP');

  // Reopen, search again, then Escape before timer fires -> closePalette clears searchTimer
  docListeners.keydown.forEach((fn) => fn({ metaKey: true, key: 'k', preventDefault() {} }));
  input.value = 'pending-query';
  docListeners.input.forEach((fn) => fn({ target: input }));
  assert.equal(timers.size, 1);
  docListeners.keydown.forEach((fn) => fn({ key: 'Escape', preventDefault() {} }));
  assert.equal(timers.size, 0);

  // Reopen with rejected /search and empty matchedActions -> explicit error message shown
  rejectSearch = true;
  docListeners.keydown.forEach((fn) => fn({ metaKey: true, key: 'k', preventDefault() {} }));
  input.value = 'zzzz-no-action';
  docListeners.input.forEach((fn) => fn({ target: input }));
  const errTimer = Array.from(timers.values())[0];
  timers.clear();
  errTimer.fn();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(resultsBox.children[0].textContent, 'Search failed. Check your connection or session.');
});

test('shell-init.js applies nakpanel-js class, theme, system matchMedia, sidebar collapse, and survives restricted localStorage', () => {
  const source = fs.readFileSync(require.resolve('./shell-init.js'), 'utf8');

  function runInit({ theme = null, collapsed = null, darkSystem = false, throwStorage = false, withClassList = false } = {}) {
    const classes = new Set();
    const metaScheme = { content: 'light dark' };
    const doc = {
      documentElement: {
        dataset: {},
        ...(withClassList ? { classList: { add: (c) => classes.add(c) } } : {})
      },
      querySelector: (s) => (s === 'meta[name="color-scheme"]' ? metaScheme : null)
    };
    const win = {
      matchMedia: () => ({ matches: darkSystem })
    };
    if (throwStorage) {
      Object.defineProperty(win, 'localStorage', {
        get() { throw new Error('SecurityError'); }
      });
    } else {
      win.localStorage = {
        getItem: (k) => (k === 'np-theme' ? theme : k === 'np-sidebar-collapsed' ? collapsed : null)
      };
    }
    vm.runInNewContext(source, { document: doc, window: win });
    return { dataset: doc.documentElement.dataset, classes, colorScheme: metaScheme.content };
  }

  assert.deepEqual(runInit().dataset, { npTheme: 'light' });
  assert.equal(runInit().colorScheme, 'light dark');
  assert.equal(runInit({ withClassList: true }).classes.has('nakpanel-js'), true);
  const explicitDark = runInit({ theme: 'dark', collapsed: 'true' });
  assert.deepEqual(explicitDark.dataset, { npTheme: 'dark', npSidebarCollapsed: 'true' });
  assert.equal(explicitDark.colorScheme, 'dark');
  const explicitLight = runInit({ theme: 'light' });
  assert.equal(explicitLight.colorScheme, 'light');
  assert.deepEqual(runInit({ theme: 'system', darkSystem: true }).dataset, { npTheme: 'dark' });
  assert.equal(runInit({ theme: 'system', darkSystem: true }).colorScheme, 'light dark');
  assert.deepEqual(runInit({ theme: 'system', darkSystem: false }).dataset, { npTheme: 'light' });
  const restricted = runInit({ throwStorage: true, withClassList: true });
  assert.deepEqual(restricted.dataset, { npTheme: 'light' });
  assert.equal(restricted.classes.has('nakpanel-js'), true);
});

test('command palette trigger inside sidebar returns focus to visible [data-np-menu] button', () => {
  const docListeners = {};
  const openTriggers = [];
  const menuBtn = { id: 'mobile-menu-btn' };
  const sideSearchBtn = {
    closest(sel) {
      if (sel === '[data-np-palette-open]') return sideSearchBtn;
      if (sel === '.np-routed-side') return {};
      return null;
    }
  };
  const resultsBox = { replaceChildren() {}, appendChild() {}, contains: () => false, querySelectorAll: () => [] };
  const input = { value: '', focus() {}, select() {}, setAttribute() {}, removeAttribute() {} };
  const dialog = {
    id: 'np-command-palette',
    open: false,
    querySelector(sel) {
      if (sel.includes('data-np-palette-input')) return input;
      if (sel.includes('data-np-palette-results')) return resultsBox;
      return null;
    }
  };
  const document = {
    activeElement: sideSearchBtn,
    body: { dataset: { npRole: 'admin' } },
    getElementById: (id) => (id === 'np-command-palette' ? dialog : null),
    querySelector: (s) => (s === '[data-np-menu]' ? menuBtn : null),
    createElement: () => ({ className: '', textContent: '', classList: { toggle() {} }, setAttribute() {}, append() {} }),
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); }
  };
  const window = {
    document,
    location: { pathname: '/dashboard', href: 'https://panel.test/dashboard' },
    setTimeout,
    clearTimeout,
    NakpanelUI: {
      dialogs: {
        open(dlg, trigger) { dlg.open = true; openTriggers.push(trigger); },
        close(dlg) { dlg.open = false; }
      }
    }
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('./command-palette.js'), 'utf8'), {
    window, document, URL, AbortController, Set, Map, JSON
  });
  docListeners.click.forEach((fn) => fn({ target: sideSearchBtn, preventDefault() {} }));
  assert.equal(dialog.open, true);
  assert.equal(openTriggers[0], menuBtn);
});

test('domain jumps and current shortcuts honor the available services', () => {
  const tools = ['overview', 'hosting', 'dns'];
  const rows = [{kind: 'site', label: 'records.test', id: 6, tools}];
  const prefix = '/support/customers/2';
  assert.deepEqual(buildDomainToolJumps(rows, 'records.test php dns ssl files mail', prefix).map(x => x.url),
    [prefix + '/sites/6?tab=dns']);
  const shortcuts = buildQuickActions('admin', '/sites/6', '', tools).filter(x => x.kind === 'tool');
  assert.deepEqual(shortcuts.map(x => x.id), ['site-overview', 'site-dns', 'site-hosting']);
});

test('site API and webhook searches open the domain tool', () => {
  for (const key of ['api', 'webhook', 'webhooks']) {
    const { tools, searchQuery } = parseCommandQuery('owned.test ' + key);
    assert.equal(searchQuery, 'owned.test');
    assert.equal(tools[0].suffix, '/api');
  }
});
