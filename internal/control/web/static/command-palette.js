(function () {
  'use strict';

  var DOMAIN_TOOLS = [
    { key: 'hosting', aliases: ['hosting'], label: 'Hosting settings', suffix: '?tab=hosting' },
    { key: 'web-server', aliases: ['web-server', 'webserver'], label: 'Hosting & nginx', suffix: '/web-server' },
    { key: 'php', aliases: ['php'], label: 'PHP settings', suffix: '?tab=php' },
    { key: 'ssl', aliases: ['ssl', 'tls', 'https'], label: 'SSL/TLS certificates', suffix: '?tab=ssl' },
    { key: 'dns', aliases: ['dns'], label: 'DNS settings', suffix: '?tab=dns' },
    { key: 'mail', aliases: ['mail'], label: 'Mail accounts', suffix: '?tab=mail' },
    { key: 'files', aliases: ['files'], label: 'File Manager', suffix: '/files' },
    { key: 'access', aliases: ['ftp', 'sftp', 'access'], label: 'FTP / SFTP access', suffix: '/access' },
    { key: 'git', aliases: ['git'], label: 'Git deployment', suffix: '/git' },
    { key: 'wordpress', aliases: ['wp', 'wordpress'], label: 'WordPress Toolkit', suffix: '/wordpress' },
    { key: 'databases', aliases: ['db', 'databases'], label: 'Databases', suffix: '?tab=databases' },
    { key: 'backups', aliases: ['backups'], label: 'Backups & restore', suffix: '?tab=backups' },
    { key: 'applications', aliases: ['apps', 'applications', 'laravel', 'composer'], label: 'PHP applications', suffix: '/applications' },
    { key: 'staging', aliases: ['staging'], label: 'Staging', suffix: '/staging' },
    { key: 'redis', aliases: ['redis', 'valkey', 'cache'], label: 'Valkey cache', suffix: '/redis' },
    { key: 'logs', aliases: ['logs'], label: 'Logs', suffix: '/logs' },
    { key: 'api', aliases: ['api', 'webhook', 'webhooks'], label: 'API & webhooks', suffix: '/api' },
    { key: 'scheduled-tasks', aliases: ['cron', 'tasks', 'scheduled-tasks'], label: 'Scheduled tasks', suffix: '/scheduled-tasks' },
    { key: 'statistics', aliases: ['stats', 'statistics'], label: 'Statistics', suffix: '/statistics' }
  ];

  var TOOL_BY_ALIAS = Object.create(null);
  DOMAIN_TOOLS.forEach(function (tool) {
    tool.aliases.forEach(function (alias) {
      TOOL_BY_ALIAS[alias] = tool;
    });
  });

  function supportPrefixFromPath(pathname) {
    var match = String(pathname || '').match(/^(\/support\/customers\/\d+)(?=\/|$)/);
    return match ? match[1] : '';
  }

  function currentSiteIDFromPath(pathname) {
    var clean = String(pathname || '').split(/[?#]/)[0];
    var match = clean.match(/^(?:\/support\/customers\/\d+)?\/sites\/(\d+)(?:\/|$)/);
    return match ? match[1] : '';
  }

  function parseCommandQuery(raw) {
    var tokens = String(raw || '').trim().split(/\s+/).filter(Boolean);
    if (!tokens.length) {
      return { searchQuery: '', tools: [] };
    }
    var firstTool = tokens.length;
    while (firstTool > 1 && TOOL_BY_ALIAS[tokens[firstTool - 1].toLowerCase()]) firstTool--;
    var searchQuery = tokens.slice(0, firstTool).join(' ');
    var tools = [];
    var seen = Object.create(null);
    for (var i = firstTool; i < tokens.length; i += 1) {
      var token = tokens[i].toLowerCase();
      var tool = TOOL_BY_ALIAS[token];
      if (tool && !seen[tool.key]) {
        seen[tool.key] = true;
        tools.push(tool);
      }
    }
    return { searchQuery: searchQuery, tools: tools };
  }

  function buildDomainToolJumps(results, query, supportPrefix) {
    var parsed = typeof query === 'string' ? parseCommandQuery(query) : (query || { tools: [] });
    var tools = Array.isArray(parsed.tools) ? parsed.tools : [];
    if (!tools.length || !Array.isArray(results) || !results.length) return [];
    var jumps = [];
    results.forEach(function (item) {
      if (!item || item.kind !== 'site' || !item.id) return;
      var prefix = supportPrefix || supportPrefixFromPath(item.url || '');
      var base = prefix + '/sites/' + item.id;
      tools.forEach(function (tool) {
        if (item.tools && !item.tools.includes(tool.key)) return;
        jumps.push({
          label: (item.label || ('Site #' + item.id)) + ' -> ' + tool.label,
          url: base + tool.suffix,
          kind: 'tool',
          detail: tool.label
        });
      });
    });
    return jumps;
  }

  function buildQuickActions(role, pathname, supportPrefix, availableTools) {
    var normalizedRole = String(role || '').toLowerCase();
    var prefix = supportPrefix != null ? String(supportPrefix) : supportPrefixFromPath(pathname);
    var actions = [
      {
        id: 'add-website',
        label: 'Add website',
        detail: 'Choose a website or domain service',
        kind: 'action',
        url: prefix ? prefix + '/site-new' : '/sites/new',
        keywords: 'add website domain create new site'
      }
    ];
    if (!prefix && pathname !== '/sites/new') {
      actions.push({id:'quick-php', label:'Quick PHP setup', detail:'Create a PHP website', kind:'action',
        dialogId:'site-dialog', url:'/sites/new?type=php', keywords:'quick php website'});
    }
    if (!prefix && (normalizedRole === 'admin' || normalizedRole === 'reseller')) {
      actions.push({
        id: 'add-customer',
        label: 'Add customer',
        detail: 'Create a customer account',
        kind: 'action',
        dialogId: 'customer-dialog',
        url: '/customers',
        keywords: 'add customer client account new'
      });
    }
    if (!prefix && normalizedRole === 'admin') {
      actions.push({
        id: 'server-components',
        label: 'Server Components',
        detail: 'Check hosting dependencies and repair services',
        kind: 'action',
        url: '/tools-settings/components',
        keywords: 'components service health phpmyadmin composer valkey repair'
      });
      actions.push({
        id: 'tools-settings',
        label: 'Tools & Settings',
        detail: 'Server administration and system settings',
        kind: 'action',
        url: '/tools-settings',
        keywords: 'tools settings server admin'
      });
    } else if (normalizedRole === 'reseller') {
      actions.push({
        id: 'tools-utilities',
        label: 'Tools & Utilities',
        detail: 'Provider capacity and defaults',
        kind: 'action',
        url: '/tools-utilities',
        keywords: 'tools utilities settings provider'
      });
    }
    actions.push({
      id: 'activity',
      label: 'Activity',
      detail: 'Issues, tasks, and notifications',
      kind: 'action',
      url: prefix + '/activity',
      keywords: 'activity issues tasks logs notifications'
    });
    if (!prefix) {
      actions.push({
        id: 'account-2fa',
        label: 'Account security',
        detail: 'Passkeys, two-factor authentication and active sessions',
        kind: 'action',
        url: '/account/2fa',
        keywords: '2fa totp security authenticator password recovery codes passkeys devices sessions'
      });
    }
    actions.push(
      {
        id: 'toggle-theme',
        label: 'Toggle theme',
        detail: 'Switch between light and dark mode',
        kind: 'action',
        action: 'toggle-theme',
        keywords: 'toggle theme dark light mode appearance'
      },
      {
        id: 'toggle-sidebar',
        label: 'Toggle sidebar',
        detail: 'Collapse or expand navigation sidebar',
        kind: 'action',
        action: 'toggle-sidebar',
        keywords: 'toggle sidebar collapse expand navigation menu'
      }
    );

    var siteID = currentSiteIDFromPath(pathname);
    if (siteID) {
      var siteBase = prefix + '/sites/' + siteID;
      var shortcuts = [
        { key: 'overview', label: 'Current domain -> Overview', suffix: '?tab=overview' },
        { key: 'hosting', label: 'Current domain -> Hosting settings', suffix: '?tab=hosting' },
        { key: 'php', label: 'Current domain -> PHP settings', suffix: '?tab=php' },
        { key: 'ssl', label: 'Current domain -> SSL/TLS certificates', suffix: '?tab=ssl' },
        { key: 'dns', label: 'Current domain -> DNS settings', suffix: '?tab=dns' },
        { key: 'mail', label: 'Current domain -> Mail accounts', suffix: '?tab=mail' },
        { key: 'files', label: 'Current domain -> File Manager', suffix: '/files' },
        { key: 'databases', label: 'Current domain -> Databases', suffix: '?tab=databases' },
        { key: 'backups', label: 'Current domain -> Backups & restore', suffix: '?tab=backups' },
        { key: 'git', label: 'Current domain -> Git deployment', suffix: '/git' },
        { key: 'logs', label: 'Current domain -> Logs', suffix: '/logs' }
      ];
      shortcuts.forEach(function (shortcut) {
        if (availableTools && !availableTools.includes(shortcut.key)) return;
        actions.push({
          id: 'site-' + shortcut.key,
          label: shortcut.label,
          detail: 'Current site #' + siteID,
          kind: 'tool',
          url: siteBase + shortcut.suffix,
          keywords: 'current domain site ' + shortcut.label.toLowerCase()
        });
      });
    }
    return actions;
  }

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      parseCommandQuery: parseCommandQuery,
      buildDomainToolJumps: buildDomainToolJumps,
      buildQuickActions: buildQuickActions,
      supportPrefixFromPath: supportPrefixFromPath
    };
  }
  if (typeof window === 'undefined' || !window.document) return;

  var document = window.document;
  var KIND_LABELS = {
    site: 'Website',
    customer: 'Customer',
    subscription: 'Subscription',
    database: 'Database',
    mail_domain: 'Mail domain',
    mailbox: 'Mailbox',
    tool: 'Domain tool',
    action: 'Quick action',
    recent: 'Recent'
  };

  function actorKey() {
    var body = document.body;
    var actor = (body && body.dataset && (body.dataset.npOperationsActor || body.dataset.npRole)) || 'user';
    var scope = supportPrefixFromPath(window.location.pathname);
    return 'nakpanel:recent:' + actor + (scope ? ':' + scope : '');
  }

  function readRecents() {
    try {
      if (!window.localStorage) return [];
      var raw = window.localStorage.getItem(actorKey());
      var parsed = raw ? JSON.parse(raw) : [];
      return Array.isArray(parsed) ? parsed.filter(function (entry) { return entry && entry.url; }) : [];
    } catch (_) {
      return [];
    }
  }

  function writeRecent(entry) {
    if (!entry || !entry.url) return;
    try {
      if (!window.localStorage) return;
      var url = new URL(entry.url, window.location.href);
      if (/^\/(?:login|logout)(?:\/|$)/.test(url.pathname)) return;
      var normalizedUrl = url.pathname + url.search;
      var label = String(entry.label || normalizedUrl).replace(/\s+·\s+nakpanel$/i, '').trim() || normalizedUrl;
      var list = readRecents().filter(function (item) { return item.url !== normalizedUrl; });
      list.unshift({ url: normalizedUrl, label: label, detail: entry.detail || normalizedUrl, kind: 'recent' });
      window.localStorage.setItem(actorKey(), JSON.stringify(list.slice(0, 8)));
    } catch (_) {}
  }

  function getPalette() {
    return document.getElementById('np-command-palette');
  }

  function getInput(dialog) {
    return dialog && dialog.querySelector('[data-np-palette-input], input[type="search"], input[type="text"], input');
  }

  function getResultsList(dialog) {
    return dialog && dialog.querySelector('[data-np-palette-results], [role="listbox"], .np-palette-results');
  }

  function openPalette(trigger) {
    var dialog = getPalette();
    if (!dialog) return;
    var ui = window.NakpanelUI;
    if (ui && ui.dialogs && ui.dialogs.open) {
      ui.dialogs.open(dialog, trigger || document.activeElement);
    } else if (dialog.showModal && !dialog.open) {
      dialog.showModal();
    }
    var input = getInput(dialog);
    if (input) {
      input.focus();
      if (typeof input.select === 'function') input.select();
    }
    updatePaletteResults(dialog, input ? input.value : '');
  }

  function scopeSearchResultURL(url, prefix) {
    if (!prefix || typeof url !== 'string') return url;
    if (/^\/support\/customers\/\d+(?:\/|$)/.test(url)) return url;
    if (/^\/(?:sites|subscriptions)(?:\/|\?|$)/.test(url)) return prefix + url;
    return url;
  }

  function normalizeRecentURL(raw) {
    if (!raw) return '';
    try {
      var url = new URL(raw, window.location.href);
      return url.pathname + url.search;
    } catch (_) {
      return '';
    }
  }

  function closePalette() {
    window.clearTimeout(searchTimer);
    searchTimer = 0;
    if (searchController) {
      searchController.abort();
      searchController = null;
    }
    var dialog = getPalette();
    if (!dialog || !dialog.open) return;
    var ui = window.NakpanelUI;
    if (ui && ui.dialogs && ui.dialogs.close) {
      ui.dialogs.close(dialog);
    } else if (dialog.close) {
      dialog.close();
    }
  }

  var activeItems = [];
  var activeIndex = -1;
  var searchTimer = 0;
  var searchController = null;
  var lastExecutedRecent = null;

  function matchesAction(action, rawQuery) {
    var tokens = String(rawQuery || '').trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!tokens.length) return true;
    var haystack = [action.label, action.detail, action.keywords].filter(Boolean).join(' ').toLowerCase();
    return tokens.every(function (token) { return haystack.indexOf(token) !== -1; });
  }

  function setActiveIndex(dialog, index) {
    var list = getResultsList(dialog);
    if (!list) return;
    var rows = Array.prototype.slice.call(list.querySelectorAll('[data-np-palette-item]'));
    if (!rows.length) {
      activeIndex = -1;
      return;
    }
    activeIndex = ((index % rows.length) + rows.length) % rows.length;
    rows.forEach(function (row, i) {
      var selected = i === activeIndex;
      row.classList.toggle('is-active', selected);
      row.setAttribute('aria-selected', selected ? 'true' : 'false');
      if (selected && typeof row.scrollIntoView === 'function') {
        row.scrollIntoView({ block: 'nearest' });
      }
    });
    var input = getInput(dialog);
    if (input && rows[activeIndex] && rows[activeIndex].id) {
      input.setAttribute('aria-activedescendant', rows[activeIndex].id);
    }
  }

  function renderPaletteItems(dialog, items, emptyMessage) {
    var list = getResultsList(dialog);
    if (!list) return;
    activeItems = items.slice();
    list.replaceChildren();
    if (!items.length) {
      activeIndex = -1;
      var emptyInput = getInput(dialog);
      if (emptyInput && typeof emptyInput.removeAttribute === 'function') {
        emptyInput.removeAttribute('aria-activedescendant');
      }
      var empty = document.createElement('p');
      empty.className = 'np-palette-empty';
      empty.textContent = emptyMessage || 'No matching commands or resources.';
      list.appendChild(empty);
      return;
    }
    items.forEach(function (item, index) {
      var button = document.createElement('button');
      button.type = 'button';
      button.className = 'np-palette-item';
      button.id = 'np-palette-item-' + index;
      button.setAttribute('role', 'option');
      button.setAttribute('data-np-palette-item', String(index));
      button.setAttribute('aria-selected', index === 0 ? 'true' : 'false');

      var title = document.createElement('strong');
      title.textContent = item.label || item.url || '';
      var meta = document.createElement('span');
      meta.className = 'np-palette-item-meta';
      var kindLabel = KIND_LABELS[item.kind] || 'Resource';
      meta.textContent = item.detail ? kindLabel + ' · ' + item.detail : kindLabel;
      button.append(title, meta);
      list.appendChild(button);
    });
    setActiveIndex(dialog, 0);
  }

  function runToggleTheme() {
    var ui = window.NakpanelUI;
    if (ui && typeof ui.toggleTheme === 'function') {
      ui.toggleTheme();
      return;
    }
    var button = document.querySelector('[data-np-theme-toggle]');
    if (button) {
      button.click();
      return;
    }
    var root = document.documentElement;
    var next = root.dataset.npTheme === 'dark' ? 'light' : 'dark';
    root.dataset.npTheme = next;
    var schemeMeta = document.querySelector && document.querySelector('meta[name="color-scheme"]');
    if (schemeMeta) {
      schemeMeta.content = next;
    }
    try {
      if (window.localStorage) window.localStorage.setItem('np-theme', next);
    } catch (_) {}
  }

  function runToggleSidebar() {
    var ui = window.NakpanelUI;
    if (ui && typeof ui.toggleSidebar === 'function') {
      ui.toggleSidebar();
      return;
    }
    var button = document.querySelector('[data-np-sidebar-toggle]');
    if (button) {
      button.click();
      return;
    }
    var root = document.documentElement;
    var collapsed = root.dataset.npSidebarCollapsed === 'true';
    var next = !collapsed;
    root.dataset.npSidebarCollapsed = next ? 'true' : 'false';
    try {
      if (window.localStorage) window.localStorage.setItem('np-sidebar-collapsed', next ? 'true' : 'false');
    } catch (_) {}
  }

  function executeItem(item) {
    if (!item) return;
    closePalette();
    if (item.action === 'toggle-theme') {
      runToggleTheme();
      return;
    }
    if (item.action === 'toggle-sidebar') {
      runToggleSidebar();
      return;
    }
    var ui = window.NakpanelUI;
    if (item.dialogId) {
      var targetDialog = document.getElementById(item.dialogId);
      if (targetDialog && ui && ui.dialogs && ui.dialogs.open) {
        if (ui.dialogs.prefill) ui.dialogs.prefill(targetDialog, null);
        ui.dialogs.open(targetDialog, document.activeElement);
        return;
      }
    }
    if (item.url) {
      writeRecent(item);
      lastExecutedRecent = { url: normalizeRecentURL(item.url), at: Date.now() };
      if (ui && ui.navigate) {
        ui.navigate(item.url);
      } else {
        window.location.assign(item.url);
      }
    }
  }

  function updatePaletteResults(dialog, rawValue) {
    window.clearTimeout(searchTimer);
    if (searchController) {
      searchController.abort();
      searchController = null;
    }
    var raw = String(rawValue || '');
    var role = (document.body && document.body.dataset && document.body.dataset.npRole) || '';
    var pathname = window.location ? window.location.pathname : '/';
    var prefix = supportPrefixFromPath(pathname);
    var domain = document.querySelector('[data-np-delivery-tools]');
    var tools = domain && domain.dataset.npDeliveryTools;
    var quickActions = buildQuickActions(role, pathname, prefix, tools && tools.split(' '));

    if (!raw.trim()) {
      var recents = readRecents();
      renderPaletteItems(dialog, recents.concat(quickActions), 'Start typing to search sites, customers, or commands.');
      return;
    }

    var parsed = parseCommandQuery(raw);
    var matchedActions = quickActions.filter(function (action) {
      return matchesAction(action, raw);
    });

    if (!parsed.searchQuery) {
      renderPaletteItems(dialog, matchedActions);
      return;
    }

    renderPaletteItems(dialog, matchedActions, 'Searching…');
    searchTimer = window.setTimeout(function () {
      searchTimer = 0;
      var controller = new AbortController();
      searchController = controller;
      var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : window.fetch.bind(window);
      var supportMatch = prefix.match(/\/customers\/(\d+)$/);
      var supportID = supportMatch ? supportMatch[1] : '';
      var searchURL = '/search?q=' + encodeURIComponent(parsed.searchQuery) + (supportID ? '&support_customer_id=' + encodeURIComponent(supportID) : '');
      fetchFn(searchURL, {
        credentials: 'same-origin',
        headers: { Accept: 'application/json' },
        signal: controller.signal
      })
        .then(function (response) {
          if (response && response.ok === false) throw new Error('Search failed');
          return response.json();
        })
        .then(function (data) {
          if (controller.signal.aborted || !dialog.open) return;
          var serverResults = (Array.isArray(data && data.results) ? data.results : []).map(function (item) {
            if (!item || !prefix) return item;
            return Object.assign({}, item, { url: scopeSearchResultURL(item.url, prefix) });
          });
          var jumps = buildDomainToolJumps(serverResults, parsed, prefix);
          var merged = jumps.concat(serverResults, matchedActions);
          renderPaletteItems(dialog, merged);
        })
        .catch(function (err) {
          if (err && err.name === 'AbortError') return;
          if (!dialog.open) return;
          renderPaletteItems(dialog, matchedActions, matchedActions.length ? undefined : 'Search failed. Check your connection or session.');
        });
    }, 150);
  }

  document.addEventListener('keydown', function (event) {
    if ((event.metaKey || event.ctrlKey) && !event.altKey && String(event.key || '').toLowerCase() === 'k') {
      var palette = getPalette();
      if (!palette) return;
      event.preventDefault();
      if (palette.open) closePalette();
      else openPalette(document.activeElement);
      return;
    }
    var dialog = getPalette();
    if (!dialog || !dialog.open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closePalette();
      return;
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      var input = getInput(dialog);
      var row = event.target && event.target.closest && event.target.closest('#np-command-palette [data-np-palette-item]');
      if (event.target && event.target !== input && !row) return;
      event.preventDefault();
      if (row && input) input.focus();
      var currentIndex = row ? Number(row.getAttribute('data-np-palette-item')) : activeIndex;
      setActiveIndex(dialog, currentIndex + (event.key === 'ArrowDown' ? 1 : -1));
      return;
    }
    if (event.key === 'Enter') {
      if (event.target && event.target.closest && event.target.closest('[data-np-dialog-close]')) return;
      var paletteInput = getInput(dialog);
      var paletteList = getResultsList(dialog);
      var inPalette = event.target === paletteInput || (paletteList && paletteList.contains && paletteList.contains(event.target));
      if (!inPalette) return;
      var focusedRow = event.target.closest && event.target.closest('#np-command-palette [data-np-palette-item]');
      var index = focusedRow ? Number(focusedRow.getAttribute('data-np-palette-item')) : activeIndex;
      var item = activeItems[index];
      if (item) {
        event.preventDefault();
        executeItem(item);
      }
    }
  });

  document.addEventListener('click', function (event) {
    var openTrigger = event.target && event.target.closest && event.target.closest('[data-np-palette-open]');
    if (openTrigger) {
      event.preventDefault();
      var inSide = openTrigger.closest && openTrigger.closest('.np-routed-side');
      var returnTarget = inSide ? ((document.querySelector && document.querySelector('[data-np-menu]')) || openTrigger) : openTrigger;
      openPalette(returnTarget);
      return;
    }
    var itemEl = event.target && event.target.closest && event.target.closest('#np-command-palette [data-np-palette-item]');
    if (itemEl) {
      var index = parseInt(itemEl.getAttribute('data-np-palette-item'), 10);
      if (!isNaN(index) && activeItems[index]) {
        event.preventDefault();
        executeItem(activeItems[index]);
      }
    }
  });

  document.addEventListener('focusin', function (event) {
    var row = event.target && event.target.closest && event.target.closest('#np-command-palette [data-np-palette-item]');
    if (row) setActiveIndex(getPalette(), Number(row.getAttribute('data-np-palette-item')));
  });

  document.addEventListener('input', function (event) {
    var dialog = getPalette();
    if (!dialog || !dialog.open) return;
    var input = getInput(dialog);
    if (event.target === input) {
      updatePaletteResults(dialog, input.value);
    }
  });

  document.addEventListener('nakpanel:navigated', function (event) {
    var detailUrl = event && event.detail && event.detail.url;
    var url = detailUrl || (window.location ? window.location.pathname + window.location.search : '');
    if (!url) return;
    var normalizedUrl = normalizeRecentURL(url);
    var top = readRecents()[0];
    if (top && normalizedUrl && top.url === normalizedUrl && lastExecutedRecent && lastExecutedRecent.url === normalizedUrl && (Date.now() - lastExecutedRecent.at) < 3000) {
      lastExecutedRecent = null;
      return;
    }
    writeRecent({ url: url, label: document.title || url });
  });
})();
