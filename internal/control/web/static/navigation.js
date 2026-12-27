(function () {
  'use strict';
  // Server routes that launch another document or change authentication context:
  // /db, /database-manager/{grantID}/{path...}, POST /databases/{id}/manager,
  // /login, /logout, /support/... and assets/downloads/exports. Webmail is
  // currently POST /webmail; terminal has no GET route yet, so reserve it too.
  var EXCLUDED_PATHS = ['/logout', '/login', '/assets', '/support', '/db', '/database-manager', '/webmail', '/terminal', '/tools-settings/terminal'];
  function excludedPath(pathname) {
    return EXCLUDED_PATHS.some(function (path) { return pathname === path || pathname.indexOf(path + '/') === 0; }) || /\/(?:download|export)/i.test(pathname) || /^\/databases\/[^/]+\/manager(?:\/|$)/.test(pathname);
  }
  function linkEligible(anchor, event, current) {
    if (!anchor || event.defaultPrevented || event.button != null && event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return false;
    var href = anchor.getAttribute('href'), target = anchor.getAttribute('target');
    if (!href || target !== null && target.toLowerCase() !== '_self' || anchor.hasAttribute('download') || anchor.hasAttribute('data-np-full-nav') || anchor.closest('[data-np-full-nav]')) return false;
    try {
      var url = new URL(href, current), before = new URL(current);
      if (!/^https?:$/.test(url.protocol) || url.origin !== before.origin) return false;
      if (url.pathname === before.pathname && url.search === before.search && (href.charAt(0) === '#' || url.hash || url.hash !== before.hash)) return false;
      return !excludedPath(url.pathname);
    } catch (_) { return false; }
  }
  function isCurrent(id, latest, signal) { return id === latest && !signal.aborted; }
  function decode(value) {
    return value.replace(/&(#x[\da-f]+|#\d+|amp|quot|apos|lt|gt);/gi, function (all, entity) {
      if (entity.charAt(0) === '#') {
        var code = entity.charAt(1).toLowerCase() === 'x' ? parseInt(entity.slice(2), 16) : Number(entity.slice(1));
        return code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : '\ufffd';
      }
      return {amp:'&', quot:'"', apos:"'", lt:'<', gt:'>'}[entity.toLowerCase()];
    });
  }
  function getAttr(node, name) {
    if (!node) return null;
    if (typeof node.getAttribute === 'function') return node.getAttribute(name);
    if (node.attributes) {
      var attrs = Array.from(node.attributes);
      for (var i = 0; i < attrs.length; i++) {
        if (attrs[i].name === name) return attrs[i].value;
      }
    }
    return null;
  }
  function hasAttr(node, name) {
    if (!node) return false;
    if (typeof node.hasAttribute === 'function') return node.hasAttribute(name);
    return getAttr(node, name) !== null;
  }
  function hasClass(node, cls) {
    if (!node) return false;
    if (node.classList && node.classList.contains(cls)) return true;
    var attr = getAttr(node, 'class');
    return typeof attr === 'string' && attr.split(/\s+/).indexOf(cls) !== -1;
  }
  function siteScopeFromURL(raw) {
    if (!raw) return null;
    try {
      var base = typeof window !== 'undefined' && window.location ? window.location.href : 'https://panel.invalid';
      var path = new URL(raw, base).pathname;
      var match = path.match(/^(\/support\/customers\/\d+)?\/sites\/(\d+)(?:\/([^/?#]+))?/);
      if (!match) return null;
      if (/\/sites\/\d+\/(?:files\/edit|setup|removal|site-removals)(?:\/|$)/.test(path)) return null;
      return (match[1] || '') + '/sites/' + match[2];
    } catch (_) { return null; }
  }
  function shellScopeKey(aside, topbar, support) {
    if (!aside || !topbar) return null;
    var opShell = topbar.querySelector ? topbar.querySelector('[data-np-operations-shell]') : null;
    var opScope = opShell ? (getAttr(opShell, 'data-np-operations-scope') || '') : '';
    var links = aside.querySelectorAll ? Array.from(aside.querySelectorAll('.np-routed-nav-item')) : [];
    var paths = links.map(function (link) {
      var href = getAttr(link, 'href') || '';
      try { return new URL(href, 'https://panel.invalid').pathname.replace(/\/+$/, '') || '/'; }
      catch (_) { return href; }
    });
    var subNav = topbar.querySelector ? topbar.querySelector('[data-np-subscription-nav]') : null;
    var subOptions = subNav && subNav.querySelectorAll ? JSON.stringify(Array.from(subNav.querySelectorAll('option'), function (option) {
      return [getAttr(option, 'value'), option.textContent];
    })) : '';
    return [opScope, support ? '1' : '0', links.length + ':' + paths.join(','), subOptions].join('|');
  }
  // Only parse the envelope here. The browser parses the nested page markup once
  // the response has passed this DOM-independent contract check.
  function parseFragmentMeta(html) {
    var tags = html.match(/<template\b[^>]*>/gi) || [], meta;
    tags.forEach(function (tag) {
      var attrs = {};
      tag.replace(/([\w-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g, function (_, key, double, single) { attrs[key] = decode(double == null ? single : double); });
      if (attrs['data-np-shell'] === 'meta') meta = attrs;
    });
    if (!meta) throw new Error('Invalid panel fragment.');
    return {
      tags: tags,
      title: meta['data-title'] || '',
      bodyClass: meta['data-body-class'] || '',
      route: meta['data-route'] || '',
      build: meta['data-build'] || '',
      keepShell: meta['data-keep-shell'] === 'true',
      target: meta['data-target'] || '',
      scope: meta['data-scope'] || ''
    };
  }
  function parseFragment(html) {
    var meta = parseFragmentMeta(html);
    if (!/<div\b[^>]*\bdata-np-fragment=["']main["']/i.test(html) || !meta.keepShell && !['sidebar', 'topbar', 'support'].every(function (part) { return meta.tags.some(function (tag) { return new RegExp('data-np-shell=["\']' + part + '["\']').test(tag); }); })) throw new Error('Incomplete panel fragment.');
    return {title:meta.title, bodyClass:meta.bodyClass, route:meta.route, build:meta.build, keepShell:meta.keepShell};
  }
  function optimisticActive(links, clicked) {
    var previous = Array.from(links).map(function (link) { return [link, link.classList.contains('is-active'), link.getAttribute('aria-current')]; });
    previous.forEach(function (entry) {
      entry[0].classList.toggle('is-active', entry[0] === clicked);
      if (entry[0] === clicked) entry[0].setAttribute('aria-current', 'page'); else entry[0].removeAttribute('aria-current');
    });
    var restored = false;
    return function () { if (restored) return; restored = true; previous.forEach(function (entry) {
      entry[0].classList.toggle('is-active', entry[1]);
      if (entry[2] === null) entry[0].removeAttribute('aria-current'); else entry[0].setAttribute('aria-current', entry[2]);
    }); };
  }
  function formMethod(form, submitter) { return ((submitter && submitter.getAttribute('formmethod')) || form.getAttribute('method') || 'get').toLowerCase(); }
  function formAction(form, submitter, current) { return new URL((submitter && submitter.getAttribute('formaction')) || form.getAttribute('action') || form.action || current, current).href; }
  function formEligible(form, event, current) {
    var submitter = event.submitter;
    if (!form || event.defaultPrevented || !form.closest('#main-content, dialog[open], [role="dialog"][aria-modal="true"], [data-np-drawer][open]')) return false;
    if (!/^(get|post)$/.test(formMethod(form, submitter)) || form.hasAttribute('data-np-full-nav') || form.hasAttribute('target') || submitter && (submitter.hasAttribute('data-np-full-nav') || submitter.hasAttribute('formtarget'))) return false;
    if (formEnctype(form, submitter) === 'text/plain') return false;
    if (Array.from(form.querySelectorAll('input[type="file"]')).some(function (input) { return input.files && input.files.length || input.value; })) return false;
    try { var url = new URL(formAction(form, submitter, current)); return url.origin === new URL(current).origin && !excludedPath(url.pathname); } catch (_) { return false; }
  }
  function urlencoded(entries) {
    var params = new URLSearchParams();
    for (var entry of entries) params.append(entry[0], typeof entry[1] === 'string' ? entry[1] : entry[1].name);
    return params;
  }
  function formURL(action, entries, current) {
    var url = new URL(action, current);
    url.search = urlencoded(entries).toString(); return url.href;
  }
  function formEnctype(form, submitter) { return ((submitter && submitter.getAttribute('formenctype')) || form.getAttribute('enctype') || 'application/x-www-form-urlencoded').toLowerCase(); }
  function createPrefetchCache(environment) {
    var entries = new Map(), pending = new Map(), queue = [], active = 0, generation = 0;
    var now = environment.now || Date.now;
    function clear() {
      generation++; entries.clear();
      queue.splice(0).forEach(function (task) { task.resolve(); });
      pending.forEach(function (task) { task.controller.abort(); }); pending.clear();
    }
    function drain() {
      while (active < 2 && queue.length) {
        var task = queue.shift(); active++; run(task);
      }
    }
    async function run(task) {
      try {
        var response = await environment.fetch(task.url, task.controller.signal, task.options);
        if (task.generation === generation && !task.controller.signal.aborted) {
          entries.delete(task.key); entries.set(task.key, {response:response, expires:now() + 30000});
          while (entries.size > 8) entries.delete(entries.keys().next().value);
        }
      } catch (_) { if (task.generation === generation) clear(); }
      finally {
        active--; if (pending.get(task.key) === task) pending.delete(task.key);
        task.resolve(); drain();
      }
    }
    function cacheKeyFor(url, target) {
      return target ? url + '|target:' + target : url;
    }
    return {
      clear:clear,
      get:function (url, target) {
        var key = cacheKeyFor(url, target);
        var entry = entries.get(key);
        if (!entry) return null;
        if (entry.expires <= now()) { entries.delete(key); return null; }
        return entry.response.clone();
      },
      prefetch:function (url, options) {
        var connection = environment.connection && environment.connection();
        if (connection && connection.saveData || new URL(url).searchParams.has('notice')) return Promise.resolve();
        var key = cacheKeyFor(url, options && options.target);
        if (entries.has(key) && entries.get(key).expires > now()) return Promise.resolve();
        if (pending.has(key)) return pending.get(key).promise;
        var task = {key:key, url:url, options:options || null, generation:generation, controller:new AbortController()};
        task.promise = new Promise(function (resolve) { task.resolve = resolve; });
        pending.set(key, task); queue.push(task); drain(); return task.promise;
      }
    };
  }
  function createLifecycle() {
    var mounts = [], unmounts = [], controllers = new WeakMap(), active = new Map();
    function signal(root) {
      if (!controllers.has(root)) {
        var controller = new AbortController(); controllers.set(root, controller); active.set(root, controller);
      }
      return controllers.get(root).signal;
    }
    return {
      onMount: function (fn) { mounts.push(fn); },
      onUnmount: function (fn) { unmounts.push(fn); },
      signal: signal,
      mount: function (root) { if (controllers.has(root) && controllers.get(root).signal.aborted) controllers.delete(root); signal(root); mounts.forEach(function (fn) { fn(root); }); },
      unmount: function (root) {
        if (!root) return;
        active.forEach(function (controller, element) {
          if (element === root || (root.contains && root.contains(element))) { controller.abort(); active.delete(element); }
        });
        unmounts.forEach(function (fn) { fn(root); });
      }
    };
  }
  if (typeof module !== 'undefined' && module.exports) module.exports = {urlencoded:urlencoded, formEnctype:formEnctype, linkEligible:linkEligible, isCurrent:isCurrent, parseFragment:parseFragment, parseFragmentMeta:parseFragmentMeta, siteScopeFromURL:siteScopeFromURL, shellScopeKey:shellScopeKey, createLifecycle:createLifecycle, EXCLUDED_PATHS:EXCLUDED_PATHS, optimisticActive:optimisticActive, formEligible:formEligible, formURL:formURL, createPrefetchCache:createPrefetchCache};
  if (typeof window === 'undefined') return;
  var ui = window.NakpanelUI, document = window.document;
  if (!ui) return;
  var lifecycle = ui.lifecycle = createLifecycle();
  if (document.body.dataset.npNav !== 'on') return;
  // Browsers reserve Sec-* request headers; Purpose is the script-settable
  // fallback that lets the server preserve one-shot cookies reliably.
  var prefetch = createPrefetchCache({connection:function () { return window.navigator && window.navigator.connection; }, fetch:async function (url, signal, options) {
    var headers = {Accept:'text/html', 'X-Nakpanel-Fragment':'main', 'Sec-Purpose':'prefetch', Purpose:'prefetch'};
    var targeted = Boolean(options && options.target);
    if (targeted) {
      headers['X-Nakpanel-Target'] = options.target;
      if (options.keepShell) headers['X-Nakpanel-Keep-Shell'] = 'true';
    }
    var response = await ui.fetch(url, {headers:headers, allowPageResponse:true, signal:signal});
    if (!(response.headers.get('Content-Type') || '').toLowerCase().includes('text/html') || response.headers.get('X-Nakpanel-Location')) throw new Error('Prefetch unavailable.');
    var meta = parseFragment(await response.clone().text());
    if (outdated(meta) || (meta.keepShell && !targeted)) throw new Error('Document requires navigation.');
    return response;
  }});
  var sequence = 0, controller, currentURL = window.location.href, currentState, renderedIndex, suppressedIndex = null;
  var inlineControllers = new WeakMap(), inlineSequences = new WeakMap();
  var history = window.history;
  history.scrollRestoration = 'manual';
  // Browsers throttle history writes: Chrome silently ignores them after about
  // 200 in 10 s and Safari throws after 100 in 30 s. Scroll positions therefore
  // live in memory per entry and reach history.state only when an entry is left
  // or scrolling settles, so the pushState a navigation needs stays reliable.
  var scrollMemory = new Map(), historyWrites = [], scrollTimer;
  function newEntryKey() { return Date.now().toString(36) + Math.random().toString(36).slice(2, 8); }
  function writeHistory(method, state, url, optional) {
    var now = Date.now();
    historyWrites = historyWrites.filter(function (at) { return now - at < 30000; });
    if (optional && historyWrites.length >= 40) return false;
    historyWrites.push(now);
    try { history[method](state, '', url); return true; } catch (_) { return false; }
  }
  function entryIndex(state) { return state && Number.isInteger(state.npIndex) ? state.npIndex : null; }
  renderedIndex = entryIndex(history.state);
  if (renderedIndex === null) renderedIndex = 0;
  currentState = Object.assign({}, history.state, {npNav:true, npKey:(history.state && history.state.npKey) || newEntryKey(), npIndex:renderedIndex, scrollY:window.scrollY});
  writeHistory('replaceState', currentState, currentURL);
  var live = document.createElement('div');
  live.className = 'np-sr-only'; live.setAttribute('aria-live', 'polite'); live.setAttribute('aria-atomic', 'true');
  document.body.appendChild(live);
  function renderedEntryIsCurrent() {
    if (!history.state || history.state.npKey !== currentState.npKey) return false;
    // Tool tabs own their hash within the same entry. Keep it when recording
    // scroll without adopting a pending Back/Forward navigation's address.
    if (window.location.href.split('#')[0] !== currentURL.split('#')[0]) return false;
    currentURL = window.location.href;
    return true;
  }
  function rememberScroll(optional) {
    if (!renderedEntryIsCurrent()) return;
    scrollMemory.set(currentState.npKey, window.scrollY);
    var state = Object.assign({}, currentState, {scrollY:window.scrollY});
    if (writeHistory('replaceState', state, currentURL, optional)) currentState = state;
  }
  // Lists keep their filters in the address without adding a history entry.
  ui.replaceAddress = function (url) {
    if (!renderedEntryIsCurrent()) return;
    if (writeHistory('replaceState', currentState, url, true)) currentURL = window.location.href;
  };
  function restoreRenderedEntry() {
    var targetIndex = entryIndex(history.state);
    if (renderedIndex !== null && targetIndex !== null) {
      if (renderedIndex !== targetIndex && suppressedIndex !== renderedIndex) {
        suppressedIndex = renderedIndex;
        history.go(renderedIndex - targetIndex);
      }
    } else if (window.location.href !== currentURL) writeHistory('pushState', currentState, currentURL);
  }
  function nextHistoryIndex(replace) {
    // A click may commit while Back is pending. Its native push truncates from
    // that traversed position, so the new index must describe that position.
    var index = entryIndex(history.state);
    if (index === null) index = renderedIndex;
    return index === null ? null : replace ? index : index + 1;
  }
  // popstate arrives after the address bar changes; keep the rendered entry's
  // scroll in memory as well as in history while it is current.
  window.addEventListener('scroll', function () {
    if (!renderedEntryIsCurrent()) return;
    scrollMemory.set(currentState.npKey, window.scrollY);
    window.clearTimeout(scrollTimer);
    scrollTimer = window.setTimeout(function () { rememberScroll(true); }, 250);
  }, {passive:true});
  function assign(url) { window.location.assign(url); }
  function swapRegion(selector, template) {
    var existing = document.querySelector(selector), next = template.content.firstElementChild;
    if (existing && next) {
      var scroll = existing.scrollTop;
      lifecycle.unmount(existing);
      existing.replaceChildren.apply(existing, Array.from(next.childNodes));
      // Root attributes carry state used by delegated handlers and accessibility.
      Array.from(existing.attributes).forEach(function (attr) { existing.removeAttribute(attr.name); });
      Array.from(next.attributes).forEach(function (attr) { existing.setAttribute(attr.name, attr.value); });
      existing.scrollTop = scroll;
      return existing;
    }
    if (existing) { lifecycle.unmount(existing); existing.remove(); }
    if (next) { document.querySelector('#main-content').before(next); return next; }
    return null;
  }
  function replaceShellDialog(template) {
    if (!template) return null;
    var existing = document.querySelector('#' + template.getAttribute('data-np-shell')), next = template.content.firstElementChild;
    if (existing) {
      if (existing.open && ui.dialogs) ui.dialogs.close(existing);
      lifecycle.unmount(existing);
      if (next) existing.replaceWith(next); else existing.remove();
    } else if (next) document.body.appendChild(next);
    return next;
  }
  function showError(main, url, options) {
    var prior = main.querySelector('[data-np-navigation-error]'); if (prior) prior.remove();
    var error = document.createElement('div'); error.dataset.npNavigationError = ''; error.className = 'np-notice np-notice-fail'; error.setAttribute('role', 'alert');
    var message = document.createElement('p'); message.textContent = "Couldn't load this page.";
    var retry = document.createElement('button'); retry.type = 'button'; retry.className = 'np-btn np-btn-secondary'; retry.textContent = 'Retry';
    retry.addEventListener('click', function () { navigate(url, options); });
    var link = document.createElement('a'); link.href = url; link.dataset.npFullNav = ''; link.textContent = 'Open normally';
    error.append(message, retry, document.createTextNode(' '), link); main.prepend(error);
  }
  // Domain tools render as adjacent panels. Group only their body in the live
  // document, leaving the full-page response and its existing elements intact.
  function scopeDomainBody(root) {
    var container = root || document.querySelector('#main-content');
    if (!container || container.querySelector('[data-np-nav-scope-body]')) return;
    var tabs = container.querySelector('.np-domain-primary-nav');
    if (!tabs || !tabs.nextSibling || typeof tabs.after !== 'function') return;
    var anchor = tabs;
    while (anchor.nextElementSibling && anchor.nextElementSibling.matches && anchor.nextElementSibling.matches('.np-domain-tools-dialog')) {
      anchor = anchor.nextElementSibling;
    }
    if (!anchor.nextSibling || typeof anchor.after !== 'function') return;
    var body = document.createElement('div'); body.setAttribute('data-np-nav-scope-body', '');
    anchor.after(body);
    while (body.nextSibling) body.appendChild(body.nextSibling);
  }
  function skeletonVariant(url) {
    try {
      var parsed = new URL(url, currentURL), path = parsed.pathname, tab = parsed.searchParams.get('tab') || '';
      var segment = tab || (path.match(/\/sites\/\d+\/([^/?#]+)/) || [])[1] || '';
      if (/^(dns|mail|mail-imports|databases|backups|scheduled-tasks|logs)$/.test(segment) ||
          /^\/(?:support\/customers\/\d+\/)?(?:customers|resellers|sites|subscriptions|service-plans|activity)\/?$/.test(path)) {
        return 'np-nav-skeleton--table';
      }
      if (/^(hosting|php|ssl|access|git|redis|preferences)$/.test(segment) ||
          /\/(?:tools-settings|tools-utilities|sites\/new)(?:\/|$)/.test(path)) {
        return 'np-nav-skeleton--form';
      }
      return 'np-nav-skeleton--cards';
    } catch (_) { return 'np-nav-skeleton--cards'; }
  }
  function feedback(main, url, signal) {
    var progress = document.querySelector('.np-nav-progress');
    var nextSite = siteScopeFromURL(url), curSite = siteScopeFromURL(currentURL);
    var sameSite = Boolean(nextSite && curSite && nextSite === curSite);
    var samePath = false;
    try { samePath = new URL(url, currentURL).pathname === new URL(currentURL).pathname; } catch (_) {}
    var region = (samePath || sameSite) ? main.querySelector('[data-np-nav-scope-body]') || main : main;
    var skeleton, stopped = false, wasInert = region.inert;
    if (progress) { window.clearTimeout(progress.npFadeTimer); progress.classList.remove('is-pending', 'is-complete'); }
    var barTimer = window.setTimeout(function () { if (progress) progress.classList.add('is-pending'); }, 120);
    var skeletonTimer = window.setTimeout(function () {
      region.classList.add('np-nav-loading'); region.setAttribute('aria-busy', 'true'); region.inert = true;
      skeleton = document.createElement('div'); skeleton.className = 'np-nav-skeleton ' + skeletonVariant(url); skeleton.setAttribute('aria-hidden', 'true');
      ['np-nav-skeleton-heading', 'np-nav-skeleton-bar', 'np-nav-skeleton-block', 'np-nav-skeleton-bar', 'np-nav-skeleton-block'].forEach(function (name) {
        var block = document.createElement('div'); block.className = name; skeleton.appendChild(block);
      });
      region.appendChild(skeleton);
    }, 300);
    function finish(success) {
      if (stopped) return; stopped = true;
      window.clearTimeout(barTimer); window.clearTimeout(skeletonTimer);
      if (skeleton) skeleton.remove();
      region.classList.remove('np-nav-loading'); region.inert = wasInert; region.removeAttribute('aria-busy');
      if (progress) {
        var visible = progress.classList.contains('is-pending'); progress.classList.remove('is-pending');
        if (success && visible) {
          progress.classList.add('is-complete');
          progress.npFadeTimer = window.setTimeout(function () { progress.classList.remove('is-complete'); }, 200);
        } else progress.classList.remove('is-complete');
      }
    }
    signal.addEventListener('abort', function () { finish(false); }, {once:true});
    return finish;
  }
  async function transition(swap, cleanup) {
    if (document.startViewTransition && !(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches)) {
      var view = document.startViewTransition(swap);
      // A superseded visual transition rejects ready and finished while the DOM
      // update still succeeds. Only the update callback decides navigation success.
      if (view.ready) view.ready.catch(function () {});
      if (view.finished) {
        view.finished.catch(function () {}).finally(function () { if (cleanup) cleanup(); });
      } else if (cleanup) {
        cleanup();
      }
      await view.updateCallbackDone;
    } else {
      swap();
      if (cleanup) cleanup();
    }
  }
  function setActiveState(node, active) {
    if (!node) return;
    if (node.classList) node.classList.toggle('is-active', active);
    // Keep mock Elements whose classList does not update the class attribute in sync.
    if (hasClass(node, 'is-active') !== active) {
      var classes = (getAttr(node, 'class') || '').split(/\s+/).filter(Boolean).filter(function (c) { return c !== 'is-active'; });
      if (active) classes.push('is-active');
      node.setAttribute('class', classes.join(' '));
    }
  }
  function syncSidebar(existingSide, nextSide) {
    var liveLinks = existingSide.querySelectorAll ? Array.from(existingSide.querySelectorAll('.np-routed-nav-item')) : [];
    var nextLinks = nextSide.querySelectorAll ? Array.from(nextSide.querySelectorAll('.np-routed-nav-item')) : [];
    liveLinks.forEach(function (link, idx) {
      var nextLink = nextLinks[idx];
      if (!nextLink) return;
      setActiveState(link, hasClass(nextLink, 'is-active'));
      if (getAttr(nextLink, 'aria-current') === 'page') link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
      var nextTip = getAttr(nextLink, 'data-np-tooltip');
      if (nextTip !== null) link.setAttribute('data-np-tooltip', nextTip);
      else link.removeAttribute('data-np-tooltip');
      var liveBadge = link.querySelector ? link.querySelector('.np-nav-badge') : null;
      var nextBadge = nextLink.querySelector ? nextLink.querySelector('.np-nav-badge') : null;
      if (nextBadge) {
        if (liveBadge) {
          liveBadge.textContent = nextBadge.textContent;
          liveBadge.hidden = Boolean(nextBadge.hidden || hasAttr(nextBadge, 'hidden'));
          var nextCls = getAttr(nextBadge, 'class');
          if (nextCls !== null) liveBadge.setAttribute('class', nextCls);
          var nextTitle = getAttr(nextBadge, 'title');
          if (nextTitle !== null) liveBadge.setAttribute('title', nextTitle);
          else liveBadge.removeAttribute('title');
        } else if (typeof link.appendChild === 'function') {
          link.appendChild(nextBadge);
        }
      } else if (liveBadge) {
        liveBadge.textContent = '';
        liveBadge.hidden = true;
      }
    });
    var liveSecurity = existingSide.querySelector ? existingSide.querySelector('.np-side-security') : null;
    var nextSecurity = nextSide.querySelector ? nextSide.querySelector('.np-side-security') : null;
    if (liveSecurity && nextSecurity) {
      setActiveState(liveSecurity, hasClass(nextSecurity, 'is-active'));
      if (getAttr(nextSecurity, 'aria-current') === 'page') liveSecurity.setAttribute('aria-current', 'page');
      else liveSecurity.removeAttribute('aria-current');
    }
    var liveHealth = existingSide.querySelector ? existingSide.querySelector('.np-side-health') : null;
    var nextHealth = nextSide.querySelector ? nextSide.querySelector('.np-side-health') : null;
    if (liveHealth && nextHealth) {
      var nextHealthHref = nextHealth.getAttribute('href');
      if (nextHealthHref !== null) liveHealth.setAttribute('href', nextHealthHref);
      var nextHealthCls = getAttr(nextHealth, 'class');
      if (nextHealthCls !== null) liveHealth.setAttribute('class', nextHealthCls);
      var nextHealthTitle = getAttr(nextHealth, 'title');
      if (nextHealthTitle !== null) liveHealth.setAttribute('title', nextHealthTitle);
      var nextHealthAria = getAttr(nextHealth, 'aria-label');
      if (nextHealthAria !== null) liveHealth.setAttribute('aria-label', nextHealthAria);
      var liveHealthText = liveHealth.querySelector ? liveHealth.querySelector('.np-side-health-text') : null;
      var nextHealthText = nextHealth.querySelector ? nextHealth.querySelector('.np-side-health-text') : null;
      if (liveHealthText && nextHealthText) liveHealthText.textContent = nextHealthText.textContent;
    }
    var liveBrandDot = existingSide.querySelector ? existingSide.querySelector('.np-brand-health-dot') : null;
    var nextBrandDot = nextSide.querySelector ? nextSide.querySelector('.np-brand-health-dot') : null;
    if (liveBrandDot && nextBrandDot) {
      var nextDotCls = getAttr(nextBrandDot, 'class');
      if (nextDotCls !== null) liveBrandDot.setAttribute('class', nextDotCls);
      var nextDotTitle = getAttr(nextBrandDot, 'title');
      if (nextDotTitle !== null) liveBrandDot.setAttribute('title', nextDotTitle);
    }
  }
  function syncTopbar(existingTop, nextTop) {
    var liveCrumb = existingTop.querySelector ? existingTop.querySelector('.np-breadcrumb') : null;
    var nextCrumb = nextTop.querySelector ? nextTop.querySelector('.np-breadcrumb') : null;
    if (liveCrumb && nextCrumb) liveCrumb.textContent = nextCrumb.textContent;
    var liveSub = existingTop.querySelector ? existingTop.querySelector('[data-np-subscription-nav]') : null;
    var nextSub = nextTop.querySelector ? nextTop.querySelector('[data-np-subscription-nav]') : null;
    if (liveSub && nextSub) {
      var nextSelected = nextSub.querySelector ? nextSub.querySelector('option[selected]') : null;
      var nextVal = nextSelected ? (getAttr(nextSelected, 'value') != null ? getAttr(nextSelected, 'value') : nextSelected.value) : nextSub.value;
      if (nextVal != null && liveSub.value !== nextVal) liveSub.value = nextVal;
    }
    var liveCounts = existingTop.querySelectorAll ? Array.from(existingTop.querySelectorAll('[data-np-op-count]')) : [];
    liveCounts.forEach(function (badge) {
      var key = getAttr(badge, 'data-np-op-count');
      if (!key || !nextTop.querySelector) return;
      var nextBadge = nextTop.querySelector('[data-np-op-count="' + key + '"]');
      if (nextBadge) {
        var txt = (nextBadge.textContent || '').trim();
        badge.textContent = nextBadge.textContent;
        badge.hidden = txt === '0' || txt === '' || Boolean(nextBadge.hidden || hasAttr(nextBadge, 'hidden'));
      }
    });
    var liveOpShell = existingTop.querySelector ? existingTop.querySelector('[data-np-operations-shell]') : null;
    var nextOpShell = nextTop.querySelector ? nextTop.querySelector('[data-np-operations-shell]') : null;
    if (liveOpShell && nextOpShell) {
      var liveCur = Number(getAttr(liveOpShell, 'data-np-operations-cursor') || 0);
      var nextCur = Number(getAttr(nextOpShell, 'data-np-operations-cursor') || 0);
      if (nextCur > liveCur) liveOpShell.setAttribute('data-np-operations-cursor', String(nextCur));
    }
  }
  function morphWithLifecycle(target, nextNode) {
    if (ui.morph) {
      ui.morph(target, nextNode, {
        syncRootAttributes: true,
        beforeRemove: function (node) { if (lifecycle && node && (node.nodeType === 1 || node.tagName)) lifecycle.unmount(node); },
        afterAdd: function (node) { if (lifecycle && node && (node.nodeType === 1 || node.tagName)) lifecycle.mount(node); }
      });
      return;
    }
    lifecycle.unmount(target);
    target.replaceChildren.apply(target, Array.from(nextNode.childNodes || []));
    Array.from(target.attributes || []).forEach(function (attr) { target.removeAttribute(attr.name); });
    Array.from(nextNode.attributes || []).forEach(function (attr) { target.setAttribute(attr.name, attr.value); });
    lifecycle.mount(target);
  }
  function syncLinksActiveState(liveLinks, nextLinks, finalURL) {
    if (!liveLinks || !liveLinks.length) return;
    if (nextLinks && nextLinks.length) {
      liveLinks.forEach(function (link, idx) {
        var href = getAttr(link, 'href');
        var nextLink = nextLinks.find(function (cand) { return getAttr(cand, 'href') === href; }) || nextLinks[idx];
        if (!nextLink) return;
        setActiveState(link, hasClass(nextLink, 'is-active'));
        if (getAttr(nextLink, 'aria-current') === 'page') link.setAttribute('aria-current', 'page');
        else link.removeAttribute('aria-current');
      });
      return;
    }
    if (!finalURL) return;
    var targetURL;
    try { targetURL = new URL(finalURL, currentURL); } catch (_) { return; }
    liveLinks.forEach(function (link) {
      var href = getAttr(link, 'href') || '', active = false;
      if (href) {
        try {
          var linkURL = new URL(href, currentURL);
          active = linkURL.pathname === targetURL.pathname && linkURL.search === targetURL.search;
        } catch (_) {}
      }
      setActiveState(link, active);
      if (active) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    });
  }
  function syncDomainNav(main, content, finalURL, options) {
    var liveNav = main.querySelector ? main.querySelector('.np-domain-primary-nav') : null;
    if (!liveNav) return;
    var nextNav = content && content.querySelector ? content.querySelector('.np-domain-primary-nav') : null;
    var liveLinks = liveNav.querySelectorAll ? Array.from(liveNav.querySelectorAll('a[href]')) : [];
    var nextLinks = nextNav && nextNav.querySelectorAll ? Array.from(nextNav.querySelectorAll('a[href]')) : null;
    syncLinksActiveState(liveLinks, nextLinks, finalURL);
    if (nextNav) {
      var liveMore = liveNav.querySelector('.np-domain-more'), nextMore = nextNav.querySelector('.np-domain-more');
      var liveSummary = (liveMore && liveMore.querySelector ? liveMore.querySelector('summary') : null) || liveNav.querySelector('summary');
      var nextSummary = (nextMore && nextMore.querySelector ? nextMore.querySelector('summary') : null) || nextNav.querySelector('summary');
      if (liveSummary && nextSummary) {
        setActiveState(liveSummary, hasClass(nextSummary, 'is-active'));
        if (ui.morph) ui.morph(liveSummary, nextSummary, { syncRootAttributes: true });
      }
      var liveTrigger = liveNav.querySelector('.np-domain-tools-trigger'), nextTrigger = nextNav.querySelector('.np-domain-tools-trigger');
      var liveStrong = liveTrigger && liveTrigger.querySelector ? liveTrigger.querySelector('strong') : null;
      var nextStrong = nextTrigger && nextTrigger.querySelector ? nextTrigger.querySelector('strong') : null;
      if (liveStrong && nextStrong) liveStrong.textContent = nextStrong.textContent;
    }
    var detailsMore = liveNav.querySelector('.np-domain-more');
    if (detailsMore && !options.refresh) detailsMore.open = false;
  }
  function syncDomainToolsDrawer(main, content, finalURL) {
    var liveDrawer = (main.querySelector && (main.querySelector('.np-domain-tools-drawer') || main.querySelector('[id^="domain-tools-"]'))) ||
      (document.querySelector && document.querySelector('[id^="domain-tools-"]')) || null;
    if (!liveDrawer || !liveDrawer.querySelectorAll) return;
    var nextDrawer = content && content.querySelector ? (content.querySelector('.np-domain-tools-drawer') || content.querySelector('[id^="domain-tools-"]')) : null;
    var liveLinks = Array.from(liveDrawer.querySelectorAll('.np-domain-drawer-group a[href]'));
    if (!liveLinks.length) liveLinks = Array.from(liveDrawer.querySelectorAll('a[href]'));
    var nextLinks = null;
    if (nextDrawer && nextDrawer.querySelectorAll) {
      nextLinks = Array.from(nextDrawer.querySelectorAll('.np-domain-drawer-group a[href]'));
      if (!nextLinks.length) nextLinks = Array.from(nextDrawer.querySelectorAll('a[href]'));
    }
    syncLinksActiveState(liveLinks, nextLinks, finalURL);
  }
  function syncDomainContext(main, content) {
    var liveHeader = main.querySelector('[data-np-domain-context]');
    var nextHeader = content.querySelector('[data-np-domain-context]');
    if (liveHeader && nextHeader) {
      morphWithLifecycle(liveHeader, nextHeader);
      var liveDialog = main.querySelector('.np-subdomain-dialog');
      var nextDialog = content.querySelector('.np-subdomain-dialog');
      if (liveDialog && nextDialog) {
        morphWithLifecycle(liveDialog, nextDialog);
      } else if (liveDialog) {
        lifecycle.unmount(liveDialog);
        liveDialog.remove();
      } else if (nextDialog) {
        liveHeader.after(nextDialog);
        lifecycle.mount(nextDialog);
      }
    }
    var liveStrip = main.querySelector('.np-domain-status-strip');
    var nextStrip = content.querySelector('.np-domain-status-strip');
    if (liveStrip && nextStrip) morphWithLifecycle(liveStrip, nextStrip);
  }
  function canonicalSiteScope(raw, fallbackURL) {
    var fallback = siteScopeFromURL(fallbackURL);
    var prefix = '';
    if (fallback) {
      var fbMatch = fallback.match(/^(\/support\/customers\/\d+)\/sites\/\d+$/);
      if (fbMatch) prefix = fbMatch[1];
    }
    if (!raw) {
      if (!fallback) return null;
      var m = fallback.match(/^(?:(\/support\/customers\/\d+))?\/sites\/(\d+)$/);
      return m ? ((m[1] ? m[1] + ':site:' : 'site:') + m[2]) : fallback;
    }
    var trimmed = String(raw).trim();
    if (/^\d+$/.test(trimmed)) return (prefix ? prefix + ':site:' : 'site:') + trimmed;
    var pathMatch = trimmed.match(/^(?:(\/support\/customers\/\d+))?\/sites\/(\d+)(?:\/|$)/);
    if (pathMatch) {
      var p = pathMatch[1] || prefix;
      return (p ? p + ':site:' : 'site:') + pathMatch[2];
    }
    return trimmed;
  }
  function siteScopeOfContainer(container, fallbackURL) {
    if (!container) return canonicalSiteScope(null, fallbackURL);
    var body = container.querySelector ? container.querySelector('[data-np-nav-scope-body]') : null;
    var explicit = (body && getAttr(body, 'data-np-site-scope')) || getAttr(container, 'data-np-site-scope');
    if (!explicit && container.querySelector) {
      var scoped = container.querySelector('[data-np-site-scope]');
      if (scoped) explicit = getAttr(scoped, 'data-np-site-scope');
    }
    return canonicalSiteScope(explicit, fallbackURL);
  }
  function stripFallbacks(root) {
    if (!root || !root.querySelectorAll) return;
    root.querySelectorAll('noscript').forEach(function (node) { node.remove(); });
    root.querySelectorAll('template').forEach(function (template) { stripFallbacks(template.content); });
  }
  function isSitesListURL(raw) {
    try { return /^(?:\/support\/customers\/\d+)?\/sites\/?$/.test(new URL(raw, currentURL).pathname); }
    catch (_) { return false; }
  }
  // The panel was updated after this tab opened, so its scripts are out of date.
  function outdated(meta) { return meta.build !== (document.body.dataset.npBuild || ''); }
  var scripts = new Map();
  document.querySelectorAll('script[src]').forEach(function (node) { scripts.set(node.src, Promise.resolve()); });
  // Load what the next page needs before it shows, in the order given.
  function loadScripts(parsed) {
    var list = parsed.querySelector('template[data-np-shell="scripts"]'), sources = list && list.getAttribute('data-src');
    return Promise.all((sources || '').split(' ').filter(Boolean).map(function (source) {
      var url = new URL(source, window.location.href).href;
      if (!scripts.has(url)) scripts.set(url, new Promise(function (resolve, reject) {
        var node = document.createElement('script');
        node.async = false; node.src = url; node.onload = resolve;
        node.onerror = function () { scripts.delete(url); node.remove(); reject(new Error('This page could not load completely. Try again.')); };
        document.head.append(node);
      }));
      return scripts.get(url);
    }));
  }
  async function commitFragment(html, meta, finalURL, options, main, current, finish) {
    var parsed = new DOMParser().parseFromString(html, 'text/html');
    await loadScripts(parsed);
    // DOMParser disables scripting, so noscript fallback controls are real
    // elements here. Template contents are separate trees and need the same pass.
    stripFallbacks(parsed);
    var content = parsed.querySelector('[data-np-fragment="main"]');
    var sidebar = parsed.querySelector('template[data-np-shell="sidebar"]'), topbar = parsed.querySelector('template[data-np-shell="topbar"]'), support = parsed.querySelector('template[data-np-shell="support"]');
    var dialogs = Array.from(parsed.querySelectorAll('template[data-np-shell]')).filter(function (template) { return /-dialog$/.test(template.getAttribute('data-np-shell')); });
    if (!content || !meta.keepShell && (!sidebar || !topbar || !support)) throw new Error('Incomplete fragment.');
    scopeDomainBody(content);
    var liveBody = main.querySelector ? main.querySelector('[data-np-nav-scope-body]') : null;
    var nextBody = content.querySelector ? content.querySelector('[data-np-nav-scope-body]') : null;
    var liveSiteScope = siteScopeOfContainer(main, currentURL), nextSiteScope = siteScopeOfContainer(content, finalURL);
    var sameSiteScope = Boolean(liveBody && nextBody && liveSiteScope && nextSiteScope && liveSiteScope === nextSiteScope);
    // Replace the main region when only one side has the website header.
    var reuseDomainBody = sameSiteScope &&
      Boolean(main.querySelector('[data-np-domain-context]')) === Boolean(content.querySelector('[data-np-domain-context]'));
    var samePathRefresh = false;
    try { samePathRefresh = Boolean(options.refresh && ui.morph && new URL(finalURL, currentURL).pathname === new URL(currentURL).pathname); } catch (_) {}

    var transitionAnchor = options.anchor && options.anchor.style && options.anchor.isConnected !== false &&
      document.startViewTransition && !(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches) &&
      isSitesListURL(currentURL) && Boolean(siteScopeFromURL(finalURL)) ? options.anchor : null;
    var transitionTitle = null;
    if (transitionAnchor) transitionAnchor.style.viewTransitionName = 'np-domain-title';

    await transition(function () {
      if (!current()) return;
      finish(true);
      document.querySelectorAll('dialog[open]').forEach(function (dialog) { if (ui.dialogs) ui.dialogs.close(dialog); });
      // Write the address first: what starts on the new page reads it.
      var scrollY = options.pop ? options.scrollY || 0 : options.refresh || (options.post && meta.keepShell) ? window.scrollY : 0;
      if ((!meta.keepShell || !options.post || options.redirected) && (!options.post || options.redirected)) {
        currentURL = finalURL;
        var key = options.pop ? (options.state && options.state.npKey) || newEntryKey() : options.replace || options.refresh ? currentState.npKey : newEntryKey();
        renderedIndex = options.pop ? entryIndex(options.state) : nextHistoryIndex(options.replace || options.refresh);
        currentState = Object.assign({}, options.pop ? options.state : {}, {npNav:true, npKey:key, scrollY:scrollY});
        if (renderedIndex !== null) currentState.npIndex = renderedIndex;
        writeHistory(options.replace || options.pop || options.refresh ? 'replaceState' : 'pushState', currentState, finalURL);
      }
      var incomingNotice = null;
      if (reuseDomainBody) {
        Array.from(main.childNodes || []).forEach(function (child) {
          if (child !== liveBody && hasClass(child, 'np-notice') && typeof child.remove === 'function') {
            child.remove();
          }
        });
        var incomingNotices = Array.from(content.childNodes || []).filter(function (child) {
          return child !== nextBody && hasClass(child, 'np-notice');
        });
        for (var i = incomingNotices.length - 1; i >= 0; i--) {
          var noticeNode = incomingNotices[i];
          if (typeof noticeNode.remove === 'function') noticeNode.remove();
          if (typeof main.prepend === 'function') main.prepend(noticeNode);
          incomingNotice = noticeNode;
        }
        if (samePathRefresh) {
          morphWithLifecycle(liveBody, nextBody);
        } else {
          lifecycle.unmount(liveBody);
          liveBody.replaceChildren.apply(liveBody, Array.from(nextBody.childNodes || []));
          Array.from(liveBody.attributes || []).forEach(function (attr) { liveBody.removeAttribute(attr.name); });
          Array.from(nextBody.attributes || []).forEach(function (attr) { liveBody.setAttribute(attr.name, attr.value); });
          lifecycle.mount(liveBody);
        }
        syncDomainNav(main, content, finalURL, options);
        syncDomainToolsDrawer(main, content, finalURL);
        syncDomainContext(main, content);
      } else {
        lifecycle.unmount(main);
        main.replaceChildren.apply(main, Array.from(content.childNodes));
      }
      if (transitionAnchor) {
        transitionAnchor.style.viewTransitionName = '';
        transitionTitle = (main.querySelector && main.querySelector('h1#np-domain-title')) || (document.querySelector && document.querySelector('#np-domain-title')) || null;
        if (transitionTitle && transitionTitle.style) transitionTitle.style.viewTransitionName = 'np-domain-title';
      }

      var regions = [];
      if (!meta.keepShell) {
        var existingSide = document.querySelector('.np-routed-side'), existingTop = document.querySelector('.np-routed-top'), existingSupport = document.querySelector('.np-support-banner');
        var nextSide = sidebar.content && sidebar.content.firstElementChild, nextTop = topbar.content && topbar.content.firstElementChild, nextSupport = support.content && support.content.firstElementChild;
        var liveScope = shellScopeKey(existingSide, existingTop, existingSupport), nextScope = shellScopeKey(nextSide, nextTop, nextSupport);
        if (liveScope !== null && liveScope === nextScope) {
          syncSidebar(existingSide, nextSide);
          syncTopbar(existingTop, nextTop);
          regions = [swapRegion('.np-support-banner', support)].concat(dialogs.map(replaceShellDialog));
        } else {
          regions = [swapRegion('.np-routed-side', sidebar), swapRegion('.np-routed-top', topbar), swapRegion('.np-support-banner', support)].concat(dialogs.map(replaceShellDialog));
        }
      }
      if (sameSiteScope || !meta.keepShell) {
        document.body.className = meta.bodyClass;
        document.body.dataset.npRoute = meta.route;
      }
      document.title = meta.title;
      var scrim = document.querySelector('.np-mobile-scrim') || document.querySelector('[data-np-menu-close]'); if (scrim) scrim.hidden = true;
      if (document.body && document.body.classList && typeof document.body.classList.remove === 'function') document.body.classList.remove('np-sidebar-open');
      var routedMain = document.querySelector('.np-routed-main'); if (routedMain) routedMain.inert = false;
      var menuBtn = document.querySelector('[data-np-menu]'); if (menuBtn && menuBtn.setAttribute) menuBtn.setAttribute('aria-expanded', 'false');
      if (!reuseDomainBody) { scopeDomainBody(); lifecycle.mount(main); }
      regions.forEach(function (region) { if (region) lifecycle.mount(region); });
      currentURL = window.location.href; currentState = history.state || currentState;
      var reopened = options.drawer && ui.dialogs && ui.dialogs.restore(options.drawer, main);
      var focusRoot = reuseDomainBody ? liveBody : main;
      var target = options.post && ((reuseDomainBody && incomingNotice) || focusRoot.querySelector('[data-np-result]') || focusRoot.querySelector('.np-notice, [role="alert"], [role="status"]') || focusRoot.querySelector('[aria-invalid="true"]')) || focusRoot.querySelector('h1') || (reuseDomainBody ? focusRoot.querySelector('h2') || main.querySelector('h1') : null) || focusRoot;
      if (!reopened && !options.preserveFocus) {
        if (!target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1'); target.focus({preventScroll:true});
      }
      window.scrollTo(0, scrollY); live.textContent = meta.title;
      document.dispatchEvent(new CustomEvent('nakpanel:navigated', {detail:{url:currentURL}}));
    }, function () {
      if (transitionAnchor && transitionAnchor.style) transitionAnchor.style.viewTransitionName = '';
      if (transitionTitle && transitionTitle.style) transitionTitle.style.viewTransitionName = '';
    });
  }
  function formError(form, failure, normalURL) {
    // Nothing was saved, so leaving the page must still warn.
    if (form.hasAttribute('data-np-dirty-guard')) form.dataset.npDirty = 'true';
    ui.forms.showError(form, typeof failure === 'string' ? {message: failure, link: normalURL} : failure);
  }
  function resetSubmittedDialog(form) {
    if (!form.closest('dialog, [role="dialog"], [data-np-drawer]')) return;
    form.reset();
    // reset() restores defaults; even a default password must never persist.
    form.querySelectorAll('input[type="password"]').forEach(function (field) { field.value = ''; });
  }
  // An error page carries its explanation in the main region.
  function errorPageMessage(html) {
    var failure = new DOMParser().parseFromString(html, 'text/html');
    var details = failure.querySelector('#main-content, [data-np-fragment="main"], main') || failure.body;
    return Array.from(details.querySelectorAll('h1, h2, p')).map(function (node) { return node.textContent; }).join(' ').replace(/\s+/g, ' ').trim().slice(0, 300);
  }

  function resolveTargetElement(root, target) {
    if (!root || !target) return null;
    if (/^[#.\[]/.test(target)) return root.querySelector ? root.querySelector(target) : null;
    return (root.querySelector && (root.querySelector('[data-np-target="' + target + '"]') || root.querySelector('#' + target) || root.querySelector(target))) || null;
  }
  async function submitInlineForm(form, submitter, action, body) {
    var prev = inlineControllers.get(form);
    if (prev) prev.abort();
    var inlineController = new AbortController();
    inlineControllers.set(form, inlineController);
    var seq = (inlineSequences.get(form) || 0) + 1;
    inlineSequences.set(form, seq);
    var signal = inlineController.signal;
    function current() { return inlineSequences.get(form) === seq && !signal.aborted; }

    var triggerControl = submitter || (document.activeElement && form.contains && form.contains(document.activeElement) ? document.activeElement : null);
    var targetSelector = (form.dataset && form.dataset.npTarget) || getAttr(form, 'data-np-target') || '';
    var liveTargetBefore = resolveTargetElement(document, targetSelector) || (form.closest ? form.closest('[data-np-inline-target]') : null);
    var triggerInsideTarget = Boolean(triggerControl && liveTargetBefore && liveTargetBefore.contains && liveTargetBefore.contains(triggerControl));

    ui.setBusy(form, true);
    if (form.classList) form.classList.add('is-busy');
    if (submitter && submitter.classList) submitter.classList.add('is-busy');

    try {
      var payload = formEnctype(form, submitter) === 'multipart/form-data' ? body : urlencoded(body);
      var headers = {Accept:'text/html', 'X-Nakpanel-Fragment':'main'};
      if (targetSelector) headers['X-Nakpanel-Target'] = targetSelector;
      var response = await ui.fetch(action, {method:'POST', body:payload, headers:headers, allowPageResponse:true, signal:signal});
      if (!current()) return;
      var location = response.headers.get('X-Nakpanel-Location'); if (location) { assign(location); return; }
      if (!response.ok) {
        var refusal = await ui.forms.readFailure(response, errorPageMessage);
        if (!current()) return;
        formError(form, refusal);
        return;
      }
      if (!(response.headers.get('Content-Type') || '').toLowerCase().includes('text/html') || /attachment/i.test(response.headers.get('Content-Disposition') || '')) {
        formError(form, 'The action returned a download or another response that cannot be displayed here. Check its status before repeating it.', currentURL);
        return;
      }
      var html = await response.text();
      if (!current()) return;
      var meta;
      try { meta = parseFragment(html); } catch (_) {}
      if (meta && outdated(meta) && response.redirected) { assign(response.url); return; }
      if (meta) {
        var parsed = new DOMParser().parseFromString(html, 'text/html');
        stripFallbacks(parsed);
        var liveTarget = liveTargetBefore;
        var nextTarget = resolveTargetElement(parsed, targetSelector) ||
          (liveTarget && liveTarget.getAttribute && getAttr(liveTarget, 'id') ? parsed.querySelector('#' + getAttr(liveTarget, 'id')) : null) ||
          parsed.querySelector('[data-np-inline-target]') ||
          (liveTarget && liveTarget.matches && liveTarget.matches('[data-np-nav-scope-body]') ? parsed.querySelector('[data-np-nav-scope-body]') : null);
        if (liveTarget && nextTarget) {
          morphWithLifecycle(liveTarget, nextTarget);
          if (form.hasAttribute && form.hasAttribute('data-np-dirty-guard')) form.dataset.npDirty = 'false';
          if (meta.title) document.title = meta.title;
          live.textContent = meta.title || 'Action completed';
          document.dispatchEvent(new CustomEvent('nakpanel:navigated', {detail:{url:currentURL}}));
          return;
        }
        var main = document.querySelector('#main-content');
        if (main) {
          await commitFragment(html, meta, response.url || action, {post:true, redirected:response.redirected, preserveFocus:true}, main, current, function () {});
        }
      }
    } catch (error) {
      if (!current()) return;
      if (error.status === 401) { assign(error.location || '/login'); return; }
      formError(form, 'The request could not finish. Your values are still here. Check status before submitting again; the action may already have been accepted.');
    } finally {
      if (inlineSequences.get(form) === seq) {
        if (form.classList) form.classList.remove('is-busy');
        if (submitter && submitter.classList) submitter.classList.remove('is-busy');
        ui.setBusy(form, false);
        if (triggerControl && triggerControl.isConnected !== false && typeof triggerControl.focus === 'function') {
          var stillMounted = triggerInsideTarget ? (liveTargetBefore && liveTargetBefore.contains && liveTargetBefore.contains(triggerControl)) : (!document.body || !document.body.contains || document.body.contains(triggerControl));
          if (stillMounted) triggerControl.focus({preventScroll:true});
        }
      }
    }
  }
  async function submitForm(event) {
    // Even forms claimed by another delegate can mutate the page's resources.
    prefetch.clear(); cancelIntents();
    var form = event.target;
    if (!formEligible(form, event, window.location.href)) return;
    event.preventDefault();
    var submitter = event.submitter, action = formAction(form, submitter, window.location.href);
    // Construct before setBusy disables the successful submitter.
    var body = new FormData(form, submitter);
    if (formMethod(form, submitter) === 'get') { return navigate(formURL(action, body, window.location.href)); }
    if (hasAttr(form, 'data-np-inline-action')) { return submitInlineForm(form, submitter, action, body); }
    if (form.dataset.npNavSubmitting === 'true') return;
    var drawer = ui.dialogs && ui.dialogs.capture ? ui.dialogs.capture(form) : null;
    form.dataset.npNavSubmitting = 'true'; ui.setBusy(form, true); rememberScroll();
    if (controller) controller.abort();
    controller = new AbortController();
    var signal = controller.signal, id = ++sequence, main = document.querySelector('#main-content');
    function current() { return isCurrent(id, sequence, signal); }
    var finishFeedback = feedback(main, action, signal), committed = false, leavingDocument = false;
    function finish(success) {
      if (success) {
        committed = true;
        if (form.hasAttribute('data-np-dirty-guard')) form.dataset.npDirty = 'false';
      }
      finishFeedback(success);
    }
    main.setAttribute('aria-busy', 'true');
    try {
      // Match native encoding so handlers see exactly what a normal submission sends.
      var payload = formEnctype(form, submitter) === 'multipart/form-data' ? body : urlencoded(body);
      var response = await ui.fetch(action, {method:'POST', body:payload, headers:{Accept:'text/html', 'X-Nakpanel-Fragment':'main'}, allowPageResponse:true, signal:signal});
      if (!current()) return;
      var location = response.headers.get('X-Nakpanel-Location'); if (location) { leavingDocument = true; assign(location); return; }
      if (!response.ok) {
        var failure = await ui.forms.readFailure(response, errorPageMessage);
        if (!current()) return;
        finish(false); formError(form, failure); return;
      }
      if (!(response.headers.get('Content-Type') || '').toLowerCase().includes('text/html') || /attachment/i.test(response.headers.get('Content-Disposition') || '')) {
        finish(false); formError(form, 'The action returned a download or another response that cannot be displayed here. Check its status before repeating it.', currentURL); return;
      }
      var html = await response.text(); if (!current()) return;
      var meta;
      try { meta = parseFragment(html); } catch (_) { /* An HTML action may return a standalone document response. */ }
      resetSubmittedDialog(form);
      // The action has completed; its destination loads with a plain GET.
      if (meta && outdated(meta) && response.redirected) { finish(true); assign(response.url); return; }
      if (meta) {
        await commitFragment(html, meta, response.url || action, {post:true, redirected:response.redirected, drawer:drawer}, main, current, finish);
      } else {
        var parsed = new DOMParser().parseFromString(html, 'text/html');
        parsed.body.querySelectorAll('script, style').forEach(function (node) { node.remove(); });
        var panel = document.createElement('section'); panel.className = 'np-notice np-nav-response'; panel.setAttribute('tabindex', '-1'); panel.setAttribute('role', 'status'); panel.textContent = parsed.body.textContent;
        await transition(function () {
          if (!current()) return;
          finish(true);
          document.querySelectorAll('dialog[open]').forEach(function (dialog) { if (ui.dialogs) ui.dialogs.close(dialog); });
          lifecycle.unmount(main); main.replaceChildren(panel);
          if (response.redirected) {
            currentURL = response.url || action; currentState = {npNav:true, npKey:newEntryKey(), scrollY:0};
            renderedIndex = nextHistoryIndex(false);
            if (renderedIndex !== null) currentState.npIndex = renderedIndex;
            writeHistory('pushState', currentState, currentURL); window.scrollTo(0, 0);
          }
          lifecycle.mount(main); panel.focus(); live.textContent = 'Action response';
          document.dispatchEvent(new CustomEvent('nakpanel:navigated', {detail:{url:currentURL}}));
        });
      }
    } catch (error) {
      prefetch.clear(); cancelIntents();
      if (!current()) return;
      if (error.status === 401) { leavingDocument = true; assign(error.location || '/login'); return; }
      finish(false); formError(form, 'The request could not finish. Your values are still here. Check status before submitting again; the action may already have been accepted.');
    } finally {
      prefetch.clear(); finish(false);
      if (current() && !committed && !leavingDocument) restoreRenderedEntry();
      if (current()) main.removeAttribute('aria-busy');
      form.dataset.npNavSubmitting = 'false'; ui.setBusy(form, false);
    }
  }
  async function navigate(raw, options) {
    options = Object.assign({}, options);
    if (options.pop) options.state = history.state;
    var url = new URL(raw, window.location.href).href;
    if (controller) controller.abort();
    controller = new AbortController();
    var signal = controller.signal, id = ++sequence, main = document.querySelector('#main-content');
    if (new URL(url).origin !== window.location.origin || excludedPath(new URL(url).pathname)) { assign(url); return; }
    if (!main) { assign(url); return; }
    if (!options.pop) rememberScroll();
    var finish = feedback(main, url, signal), committed = false, leavingDocument = false;
    function leaveDocument(target) { assign(target); leavingDocument = true; }
    var bar = options.anchor && options.anchor.closest && options.anchor.closest('.np-domain-primary-nav, .np-tabs, .np-routed-nav');
    var restore = bar ? optimisticActive(bar.querySelectorAll('a[href], summary'), options.anchor) : function () {};
    // A newer traversal or click now owns the address bar. Only its eventual
    // failure may recover the rendered entry; aborting must not move history.
    signal.addEventListener('abort', function () { if (!committed) restore(); }, {once:true});
    main.setAttribute('aria-busy', 'true');
    function current() { return isCurrent(id, sequence, signal); }
    async function canLeave() {
      if (!current()) return false;
      if (!main.querySelector('[data-np-dirty-guard][data-np-dirty="true"]')) return true;
      var leave = await ui.confirm('Leave this page? Your changes will be lost.');
      if (!current()) return false;
      if (!leave) restoreRenderedEntry();
      return leave;
    }
    async function openDocument(target) {
      if (!await canLeave() || !current()) return;
      // The explicit confirmation covers these forms; avoid a second native
      // beforeunload prompt while performing the document fallback.
      main.querySelectorAll('[data-np-dirty-guard][data-np-dirty="true"]').forEach(function (form) { form.dataset.npDirty = 'false'; });
      leaveDocument(target);
    }
    try {
      var requestHeaders = {Accept:'text/html', 'X-Nakpanel-Fragment':'main'};
      var nextSiteScope = siteScopeFromURL(url), curSiteScope = siteScopeFromURL(currentURL);
      var sameSiteNav = Boolean(nextSiteScope && curSiteScope && nextSiteScope === curSiteScope);
      var inMainAnchor = Boolean(options.anchor && options.anchor.closest && options.anchor.closest('#main-content'));
      var anchorTarget = inMainAnchor ? ((options.anchor.dataset && options.anchor.dataset.npTarget) || getAttr(options.anchor, 'data-np-target') || '') : '';
      if ((options.pop && sameSiteNav) || (inMainAnchor && (sameSiteNav || anchorTarget)) || (!options.anchor && sameSiteNav)) {
        requestHeaders['X-Nakpanel-Target'] = anchorTarget || 'domain-body';
        requestHeaders['X-Nakpanel-Keep-Shell'] = 'true';
      }
      var response = !options.refresh && !options.pop && prefetch.get(url, requestHeaders['X-Nakpanel-Target']) || await ui.fetch(url, {headers:requestHeaders, allowPageResponse:true, signal:signal});
      if (!current()) return;
      var location = response.headers.get('X-Nakpanel-Location');
      if (location) { leaveDocument(location); return; }
      if (!(response.headers.get('Content-Type') || '').toLowerCase().includes('text/html')) { await openDocument(url); return; }
      var html = await response.text();
      if (!current()) return;
      var meta = parseFragment(html), final = new URL(response.url || url), requested = new URL(url);
      // Fetch response URLs omit anchors; keep anchors that belong to the final
      // route so its mounted tab controller can select the requested panel.
      if (!final.hash && final.pathname === requested.pathname && final.search === requested.search) final.hash = requested.hash;
      var finalURL = final.href;
      if (outdated(meta)) { await openDocument(finalURL); return; }
      if (!await canLeave() || !current()) return;
      if (!options.pop) rememberScroll();
      await commitFragment(html, meta, finalURL, options, main, current, function (success) { committed = success; finish(success); });
    } catch (error) {
      prefetch.clear(); cancelIntents();
      if (!current()) return;
      if (error.status === 401) { leaveDocument(error.location || '/login'); return; }
      restoreRenderedEntry();
      showError(main, url, Object.assign({}, options, {pop:false}));
    } finally {
      finish(false);
      if (!committed) { restore(); if (id === sequence && !leavingDocument) restoreRenderedEntry(); }
      if (current()) main.removeAttribute('aria-busy');
    }
  }
  ui.navigate = navigate;
  ui.refresh = async function () { prefetch.clear(); cancelIntents(); try { return await navigate(window.location.href, {replace:true, refresh:true}); } finally { prefetch.clear(); cancelIntents(); } };
  // On the window, so document delegates claim an interaction first (dialogs,
  // tabs and action links), whenever their script was loaded.
  window.addEventListener('DOMContentLoaded', function () { scopeDomainBody(); }, {once:true});
  window.addEventListener('click', function (event) {
    var anchor = event.target.closest && event.target.closest('a[href]');
    if (!anchor || !anchor.closest('.np-routed-side, .np-routed-top, #main-content')) return;
    if (!linkEligible(anchor, event, window.location.href)) return;
    event.preventDefault(); navigate(anchor.href, {anchor:anchor});
  });
  var intents = new Map();
  function cancelIntents() { intents.forEach(function (timer) { window.clearTimeout(timer); }); intents.clear(); }
  function intent(event) {
    var anchor = event.target.closest && event.target.closest('a[href]');
    if (!anchor || hasAttr(anchor, 'data-np-dialog-open') || hasAttr(anchor, 'data-np-no-prefetch')) return;
    if (!linkEligible(anchor, {}, window.location.href) || intents.has(anchor)) return;
    var url = new URL(anchor.href, window.location.href).href;
    var nextSiteScope = siteScopeFromURL(url), curSiteScope = siteScopeFromURL(currentURL);
    var sameSiteNav = Boolean(nextSiteScope && curSiteScope && nextSiteScope === curSiteScope);
    var inMainAnchor = Boolean(anchor.closest && anchor.closest('#main-content'));
    var anchorTarget = (anchor.dataset && anchor.dataset.npTarget) || getAttr(anchor, 'data-np-target') || '';
    var prefetchOptions = (sameSiteNav || (inMainAnchor && anchorTarget)) ? {target: anchorTarget || 'domain-body', keepShell: true} : null;
    intents.set(anchor, window.setTimeout(function () { intents.delete(anchor); prefetch.prefetch(url, prefetchOptions); }, 65));
  }
  function leaveIntent(event) {
    var anchor = event.target.closest && event.target.closest('a[href]');
    if (anchor && event.relatedTarget && anchor.contains(event.relatedTarget)) return;
    if (intents.has(anchor)) { window.clearTimeout(intents.get(anchor)); intents.delete(anchor); }
  }
  document.addEventListener('pointerenter', intent, true);
  document.addEventListener('pointerleave', leaveIntent, true);
  document.addEventListener('focusin', intent);
  document.addEventListener('focusout', leaveIntent);
  // Capture invalidation also covers feature handlers that stop propagation.
  window.addEventListener('submit', function () { prefetch.clear(); cancelIntents(); }, true);
  window.addEventListener('submit', submitForm);
  window.addEventListener('popstate', function (event) {
    if (suppressedIndex !== null && entryIndex(event.state) === suppressedIndex) { suppressedIndex = null; return; }
    suppressedIndex = null;
    if (!(event.state && event.state.npNav)) return;
    // The outgoing page is still rendered, so its position is still current.
    if (currentState && currentState.npKey) scrollMemory.set(currentState.npKey, window.scrollY);
    var key = event.state.npKey, saved = key && scrollMemory.has(key) ? scrollMemory.get(key) : event.state.scrollY;
    navigate(window.location.href, {replace:true, pop:true, scrollY:saved});
  });
})();
