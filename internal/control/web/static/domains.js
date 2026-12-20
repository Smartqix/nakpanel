(function () {
  'use strict';
  function screenshotSize(buffer) {
    var data = new DataView(buffer);
    if (buffer.byteLength < 24 || data.getUint32(0) !== 0x89504e47 || data.getUint32(4) !== 0x0d0a1a0a ||
        data.getUint32(8) !== 13 || data.getUint32(12) !== 0x49484452) return null;
    var width = data.getUint32(16), height = data.getUint32(20);
    if (!width || !height || width > 4096 || height > 4096 || width * height > 4000000) return null;
    return {width:width, height:height};
  }

  function changedPixels(before, after, diff) {
    if (before.length !== after.length || before.length !== diff.length || before.length % 4) throw new Error('Image sizes differ');
    var count = 0;
    for (var i=0; i<before.length; i+=4) {
      var changed = before[i] !== after[i] || before[i+1] !== after[i+1] || before[i+2] !== after[i+2] || before[i+3] !== after[i+3];
      if (changed) count++;
      // Opaque white marks a change, opaque black an unchanged pixel.
      diff[i] = diff[i+1] = diff[i+2] = changed ? 255 : 0;
      diff[i+3] = 255;
    }
    return count;
  }

  function removalReady(form) {
    if (!form || form.getAttribute('aria-busy') === 'true' || form.dataset.npRemovalUncertain === 'true' || form.dataset.npRemovalStale === 'true') return false;
    var name = form.querySelector('[name="confirm_domain"]');
    var children = form.querySelector('[name="include_children"]');
    var permanent = form.querySelector('[name="acknowledge_permanent"]');
    return !!(name && name.value.trim() === form.dataset.npConfirmDomain && permanent && permanent.checked && (!children || children.checked));
  }
  function normalizeSubdomainLabel(value, parent) {
    var original = String(value || '').trim(), normalized = original.toLowerCase().replace(/\.$/, '');
    var suffix = '.' + String(parent || '').toLowerCase();
    var label = normalized.endsWith(suffix) ? normalized.slice(0, -suffix.length) : normalized;
    return /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label) ? label : original;
  }
  function subdomainError(value, parent) {
    if (!String(value || '').trim()) return '';
    var label = normalizeSubdomainLabel(value, parent);
    return /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label) ? '' : 'Enter 1–63 letters, numbers or hyphens, starting and ending with a letter or number.';
  }
  function menuLayout(anchor, height, viewportHeight) {
    var below=Math.max(0,viewportHeight-anchor.bottom-18), above=Math.max(0,anchor.top-18);
    var up=height>below && above>below;
    return {up:up,maxHeight:Math.floor(up?above:below)};
  }
  function resolveDomainView(stored, rowCount) {
    if (stored === 'cards' || stored === 'table') return stored;
    return Number(rowCount || 0) > 50 ? 'table' : 'cards';
  }
  function domainEntryKey(element) {
    if (!element) return '';
    var ds = element.dataset || {};
    if (ds.siteId) return 'id:' + ds.siteId;
    if (ds.npDomainCard && ds.npDomainCard !== 'true') return 'card:' + ds.npDomainCard;
    if (ds.siteUrl) return 'url:' + ds.siteUrl;
    if (ds.domain) return 'domain:' + ds.domain;
    var link = element.querySelector ? element.querySelector('a[href*="/sites/"]') : null;
    if (link) {
      var href = link.getAttribute ? link.getAttribute('href') : link.href;
      if (href) return 'url:' + href.split(/[?#]/)[0];
    }
    return '';
  }
  function syncDomainCards(inventory) {
    if (!inventory || !inventory.querySelectorAll) return;
    var cardsPanel = inventory.querySelector('[data-np-domain-cards-panel]');
    if (!cardsPanel) return;
    var clear = inventory.querySelector('[data-np-domain-clear]');
    if (clear) {
      var count = Array.from(inventory.querySelectorAll('[data-np-list-filter]')).filter(function (select) { return select.value; }).length;
      inventory.querySelector('[data-np-domain-filter-count]').textContent = count ? '(' + count + ')' : '';
      clear.hidden = !count && !inventory.querySelector('[data-np-list-search]').value;
    }
    var filter = inventory.querySelector('[data-np-list-filter="subscription"]');
    var add = filter && inventory.ownerDocument.querySelector('[data-np-add-domain]');
    if (filter && add && add.href) {
      var url = new URL(add.href);
      if (filter.value) url.searchParams.set('subscription_id', filter.value);
      else url.searchParams.delete('subscription_id');
      add.href = url.href;
    }
    var rows = Array.prototype.slice.call(inventory.querySelectorAll('[data-np-list-row]'));
    var cards = Array.prototype.slice.call(cardsPanel.querySelectorAll('[data-np-domain-card]'));
    if (!cards.length) return;

    var byKey = new Map();
    var unmatched = [];
    cards.forEach(function (card, index) {
      var key = domainEntryKey(card) || ('idx:' + index);
      if (!byKey.has(key)) byKey.set(key, card);
      else unmatched.push(card);
    });

    var ordered = [];
    rows.forEach(function (row, index) {
      var key = domainEntryKey(row) || ('idx:' + index);
      var card = byKey.get(key);
      if (!card) return;
      byKey.delete(key);
      card.hidden = Boolean(row.hidden);
      ordered.push(card);
    });
    byKey.forEach(function (card) {
      card.hidden = true;
      unmatched.push(card);
    });
    ordered.concat(unmatched).forEach(function (card) {
      if (typeof cardsPanel.appendChild === 'function') cardsPanel.appendChild(card);
    });
  }
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      screenshotSize: screenshotSize, changedPixels: changedPixels,
      removalReady: removalReady,
      normalizeSubdomainLabel: normalizeSubdomainLabel,
      menuLayout: menuLayout,
      subdomainError: subdomainError,
      resolveDomainView: resolveDomainView,
      domainEntryKey: domainEntryKey,
      syncDomainCards: syncDomainCards
    };
  }
  if (typeof window === 'undefined') return;
  var document = window.document;
  var comparisons = new WeakMap();
  function comparisonInputs(section) {
    return [section.querySelector('[data-np-before]'), section.querySelector('[data-np-after]')];
  }
  function resetComparison(section, clear) {
    comparisons.delete(section);
    var inputs = comparisonInputs(section);
    if (clear) inputs.forEach(function (field) {field.value = '';});
    var ready = inputs.every(function (field) {return field.files.length === 1;});
    section.querySelector('[data-np-diff]').disabled = !ready;
    section.querySelector('[data-np-diff-report]').textContent = ready ? 'Ready to compare.' : 'Choose both screenshots to compare.';
    section.querySelector('[data-np-diff-result]').hidden = true;
    section.querySelectorAll('canvas').forEach(function (canvas) {canvas.width = canvas.height = 1;});
  }
  document.addEventListener('change', function (event) {
    if (event.target.matches('[data-np-before], [data-np-after]')) resetComparison(event.target.closest('[data-np-compare]'), false);
  });
  document.addEventListener('click', async function (event) {
    var trigger = event.target.closest('[data-np-diff], [data-np-clear-diff]');
    if (!trigger) return;
    var section = trigger.closest('[data-np-compare]');
    if (trigger.hasAttribute('data-np-clear-diff')) {resetComparison(section, true); return;}
    var files = comparisonInputs(section).map(function (field) {return field.files[0];});
    var current = function () {return comparisons.get(section) === files && section.isConnected;};
    var report = section.querySelector('[data-np-diff-report]');
    var result = section.querySelector('[data-np-diff-result]');
    var canvases = section.querySelectorAll('canvas');
    comparisons.set(section, files);
    trigger.disabled = true;
    result.hidden = true;
    report.textContent = 'Comparing screenshots…';
    try {
      var pixels = [], size;
      for (var i=0; i<2; i++) {
        var file = files[i];
        if (!file || file.size > 8*1024*1024) throw new Error('size');
        var info = screenshotSize(await file.slice(0,24).arrayBuffer());
        if (!current()) return;
        if (!info) throw new Error('format');
        if (size && (size.width !== info.width || size.height !== info.height)) {
          report.textContent = 'Use screenshots taken at the same width and height.';
          return;
        }
        size = info;
        var bitmap = await createImageBitmap(file);
        try {
          if (!current()) return;
          if (bitmap.width !== size.width || bitmap.height !== size.height) throw new Error('dimensions');
          var canvas = canvases[i];
          canvas.width = size.width;
          canvas.height = size.height;
          var context = canvas.getContext('2d');
          context.drawImage(bitmap,0,0);
          pixels.push(context.getImageData(0,0,size.width,size.height).data);
        } finally {bitmap.close();}
      }
      var diff = new ImageData(size.width,size.height);
      var changed = changedPixels(pixels[0], pixels[1], diff.data);
      canvases[2].width = size.width;
      canvases[2].height = size.height;
      canvases[2].getContext('2d').putImageData(diff,0,0);
      result.hidden = false;
      report.textContent = changed ? changed.toLocaleString() + (changed === 1 ? ' pixel changed (' : ' pixels changed (') + (100*changed/(size.width*size.height)).toFixed(2) + '%). White marks changes. Review dynamic content before deciding whether to publish.' : 'Both screenshots have identical pixels.';
    } catch (_) {
      if (current()) report.textContent = 'Use two valid PNG screenshots up to 8 MiB each, 4 million pixels and 4,096 pixels per side.';
    } finally {
      if (current()) trigger.disabled = false;
    }
  });

  function updateNativeEditor(form) {
    var source = form.elements.namedItem('source');
    var bytes = new TextEncoder().encode(source.value).byteLength;
    var limit = 65536;
    source.setCustomValidity(bytes > limit ? 'Reduce the source to 64 KiB or less.' : '');
    form.querySelector('[data-np-native-count]').textContent =
      bytes > limit ? (bytes-limit).toLocaleString() + ' bytes over the limit' :
        bytes.toLocaleString() + ' of 65,536 bytes';
    form.querySelector('[data-np-native-example]').disabled = source.value.length > 0;
  }

  // A review uploads the archive for bounded metadata checks only. Changing
  // the selected file or runtime invalidates pending and displayed results.
  var nativeReviews = new WeakMap();
  document.addEventListener('click', async function (event) {
    var button = event.target.closest('[data-np-review-package]');
    if (!button || !button.form || !button.form.reportValidity()) return;
    var form = button.form;
    var status = form.querySelector('[data-np-dependency-report]');
    var payload = new FormData(form);
    payload.set('action','review');
    nativeReviews.set(form, payload);
    button.disabled = true;
    status.textContent = 'Checking archive and dependency manifest…';
    try {
      var response = await fetch(form.action, {
        method:'POST', body:payload, credentials:'same-origin', redirect:'error',
        headers:{ 'Accept':'application/json', 'X-Nakpanel-SPA':'true' }
      });
      var result = response.ok ? await response.json() : null;
      if (nativeReviews.get(form) !== payload) return;
      status.textContent = result && typeof result.review === 'string' ? result.review :
        response.status === 400 ? 'Check the entry point, runtime and combined ZIP limits. Dependencies belong in node_modules/ or vendor/ without duplicates.' :
        'Review unavailable. Reload the page and try again.';
    } catch (_) {
      if (nativeReviews.get(form) === payload) status.textContent = 'Review unavailable. Reload the page and try again.';
    } finally {
      if (nativeReviews.get(form) === payload) button.disabled = false;
    }
  });

  document.addEventListener('input', function (event) {
    if (event.target.matches('.np-native-source textarea')) updateNativeEditor(event.target.form);
    if (event.target.matches('.np-native-package input[type=file], .np-native-package select')) {
      var packageForm = event.target.form;
      nativeReviews.delete(packageForm);
      packageForm.querySelector('[data-np-review-package]').disabled = false;
      packageForm.querySelector('[data-np-dependency-report]').textContent = 'Check this selection before deploying. No code runs during review.';
    }
    if (event.target.matches('.np-native-package input[type=file]')) {
      var fields = Array.from(event.target.form.querySelectorAll('input[type=file]'));
      var uploads = fields.map(function (f) {return f.files[0];}).filter(Boolean);
      var issue = uploads.some(function (f) {return !/\.zip$/i.test(f.name) || !f.size;}) ?
        'Choose nonempty ZIP files.' : uploads.reduce(function (n, f) {return n + f.size;}, 0) > 524288 ?
        'Keep both ZIP files together under 512 KiB.' : '';
      fields.forEach(function (field) { field.setCustomValidity(issue); });
      event.target.form.querySelector('#native-zip-error').textContent = issue;
    }
  });

  document.addEventListener('click', function (event) {
    var insert = event.target.closest('[data-np-native-example]');
    if (!insert || !insert.form) return;
    var form = insert.form;
    var source = form.elements.namedItem('source');
    if (source.value) return;
    source.value = form.elements.namedItem('runtime').value === 'python' ?
      "import http.server\nimport os\nimport socket\nimport socketserver\n\n\nclass Handler(http.server.BaseHTTPRequestHandler):\n    def do_GET(self):\n        if self.path not in (\"/\", \"/healthz\"):\n            self.send_error(404)\n            return\n        body = f\"ok {release}\\n\".encode() if self.path == \"/healthz\" else b\"Hello from Python!\"\n        self.send_response(200)\n        self.send_header(\"Content-Type\", \"text/plain\")\n        self.send_header(\"Content-Length\", str(len(body)))\n        self.end_headers()\n        self.wfile.write(body)\n\n    def log_message(self, *args):\n        pass\n\n\nrelease = int(os.environ[\"NAKPANEL_RELEASE_ID\"])\nif os.getuid() == 0 or release <= 0:\n    raise SystemExit(1)\n\nwith socketserver.UnixStreamServer(\"\", Handler, bind_and_activate=False) as server:\n    server.socket.close()\n    server.socket = socket.socket(fileno=3)\n    server.serve_forever()\n" :
      "import http from 'node:http';\n\nconst id = process.env.NAKPANEL_RELEASE_ID;\nhttp.createServer((req, res) => {\n  const health = req.url === '/healthz';\n  res.writeHead(health || req.url === '/' ? 200 : 404, {'Content-Type': 'text/plain'});\n  res.end(health ? 'ok ' + id + '\\n' : req.url === '/' ? 'Hello from Node.js!' : 'Not found');\n}).listen({fd: 3});\n";
    source.dispatchEvent(new Event('input',{bubbles:true}));
    source.focus();
  });

  var VIEW_STORAGE_KEY = 'nakpanel:sites-view';

  function readStoredView() {
    try {
      return window.localStorage ? window.localStorage.getItem(VIEW_STORAGE_KEY) : null;
    } catch (_) {
      return null;
    }
  }
  function writeStoredView(view) {
    try {
      if (window.localStorage) window.localStorage.setItem(VIEW_STORAGE_KEY, view);
    } catch (_) {}
  }

  function findInventories(root) {
    var scope = root || document;
    var seen = new Set();
    var results = [];
    function add(node) {
      if (!node || seen.has(node)) return;
      seen.add(node);
      results.push(node);
    }
    if (scope.matches && scope.matches('[data-np-domain-view-root], .np-domain-inventory')) add(scope);
    if (scope.querySelectorAll) {
      scope.querySelectorAll('[data-np-domain-view-root], .np-domain-inventory').forEach(add);
    }
    return results;
  }

  function resolveInventoryPair(node) {
    var inventory = (node.matches && node.matches('.np-domain-inventory'))
      ? node
      : ((node.querySelector && node.querySelector('.np-domain-inventory')) || node);
    var viewRoot = (node.matches && node.matches('[data-np-domain-view-root]'))
      ? node
      : ((inventory.closest && inventory.closest('[data-np-domain-view-root]')) || inventory);
    return { viewRoot: viewRoot, inventory: inventory };
  }

  function applyDomainView(viewRoot, inventory, view) {
    if (!inventory) return;
    var activeView = view === 'table' ? 'table' : 'cards';
    var cardsPanel = viewRoot.querySelector('[data-np-domain-cards-panel]') || inventory.querySelector('[data-np-domain-cards-panel]');
    var tablePanel = viewRoot.querySelector('.np-table-scroll') || inventory.querySelector('.np-table-scroll');
    if (!cardsPanel) activeView = 'table';
    if (inventory.dataset) inventory.dataset.npActiveView = activeView;
    if (viewRoot && viewRoot !== inventory && viewRoot.dataset) viewRoot.dataset.npActiveView = activeView;
    if (cardsPanel) cardsPanel.hidden = activeView !== 'cards';
    if (tablePanel && cardsPanel) tablePanel.hidden = activeView !== 'table';
    var buttons = viewRoot.querySelectorAll ? viewRoot.querySelectorAll('[data-np-domain-view]') : [];
    buttons.forEach(function (button) {
      var pressed = button.getAttribute('data-np-domain-view') === activeView;
      button.setAttribute('aria-pressed', pressed ? 'true' : 'false');
      if (button.classList) button.classList.toggle('is-active', pressed);
    });
  }

  var boundCardHeadLinks = typeof WeakSet === 'function' ? new WeakSet() : null;

  function handleCardHeadLinkClick(link, event) {
    if (typeof event.stopPropagation === 'function') event.stopPropagation();
    if (!(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0)) {
      if (window.NakpanelUI && window.NakpanelUI.navigate) {
        if (typeof event.preventDefault === 'function') event.preventDefault();
        window.NakpanelUI.navigate(link.href, { anchor: link });
      }
    }
  }

  function bindCardHeadLinks(root) {
    var scope = root || document;
    if (!scope || !scope.querySelectorAll) return;
    scope.querySelectorAll('.np-domain-card-head a[href]').forEach(function (link) {
      if (!link || typeof link.addEventListener !== 'function') return;
      if (boundCardHeadLinks) {
        if (boundCardHeadLinks.has(link)) return;
        boundCardHeadLinks.add(link);
      } else if (link.dataset && link.dataset.npCardLinkBound === 'true') {
        return;
      } else if (link.dataset) {
        link.dataset.npCardLinkBound = 'true';
      }
      link.addEventListener('click', function (event) {
        handleCardHeadLinkClick(link, event);
      });
    });
  }

  function revealDeliveryTab(root) {
    var tab = root.querySelector && root.querySelector('.np-delivery-tabs a[aria-current="page"]');
    if (!tab || !tab.parentElement) return;
    var row = tab.parentElement;
    if (row.scrollWidth <= row.clientWidth) return;
    var selected = tab.getBoundingClientRect(), bounds = row.getBoundingClientRect();
    if (selected.left < bounds.left || selected.right > bounds.right) {
      row.scrollLeft += selected.left - bounds.left - (row.clientWidth - selected.width) / 2;
    }
  }

  function mountDomainInventories(root) {
    var stored = readStoredView();
    var visited = new Set();
    findInventories(root).forEach(function (node) {
      var pair = resolveInventoryPair(node);
      if (!pair.inventory || visited.has(pair.inventory)) return;
      visited.add(pair.inventory);
      var rows = pair.inventory.querySelectorAll ? pair.inventory.querySelectorAll('[data-np-list-row]') : [];
      var activeView = resolveDomainView(stored, rows.length);
      applyDomainView(pair.viewRoot, pair.inventory, activeView);
      syncDomainCards(pair.inventory);
    });
    bindCardHeadLinks(root);
  }

  function cardSiteURL(card) {
    if (!card) return '';
    if (card.dataset && card.dataset.siteUrl) return card.dataset.siteUrl;
    var link = card.querySelector ? card.querySelector('a[href*="/sites/"]') : null;
    return link ? link.getAttribute('href') : '';
  }

  function loadDomainCard(card) {
    if (!card || card.dataset.npCardLoaded === 'true' || card.dataset.npCardLoading === 'true') return;
    var url = cardSiteURL(card);
    var body = card.querySelector ? card.querySelector('[data-np-domain-card-body]') : null;
    if (!url || !body) return;

    card.dataset.npCardLoading = 'true';
    var loading = document.createElement('p');
    loading.className = 'np-domain-card-loading';
    loading.textContent = 'Loading domain tools…';
    body.replaceChildren(loading);

    var ui = window.NakpanelUI;
    var fetchFn = (ui && ui.fetch) ? ui.fetch : (window.fetch ? window.fetch.bind(window) : null);
    if (!fetchFn) {
      delete card.dataset.npCardLoading;
      return;
    }
    var signal = ui && ui.lifecycle && typeof ui.lifecycle.signal === 'function' ? ui.lifecycle.signal(card) : undefined;
    fetchFn(url, {
      headers: {
        Accept: 'text/html',
        'X-Nakpanel-Fragment': 'main',
        'X-Nakpanel-Target': 'domain-card-tools',
        'X-Nakpanel-Keep-Shell': 'true'
      },
      allowPageResponse: true,
      signal: signal
    })
      .then(function (response) { return response.text(); })
      .then(function (html) {
        if (!card.isConnected || (signal && signal.aborted)) return;
        var parsed = new DOMParser().parseFromString(html, 'text/html');
        var tools = parsed.querySelector('[data-np-fragment="domain-card-tools"]') || parsed.querySelector('.np-domain-overview-tools');
        if (!tools) throw new Error('Domain tools unavailable.');
        body.replaceChildren(document.importNode(tools, true));
        card.dataset.npCardLoaded = 'true';
        delete card.dataset.npCardLoading;
        if (ui && ui.lifecycle && typeof ui.lifecycle.mount === 'function') {
          ui.lifecycle.mount(body);
        }
      })
      .catch(function (error) {
        if (error && error.name === 'AbortError') {
          delete card.dataset.npCardLoading;
          return;
        }
        if (!card.isConnected) return;
        delete card.dataset.npCardLoading;
        var errBox = document.createElement('div');
        errBox.className = 'np-domain-card-error';
        var msg = document.createElement('p');
        msg.textContent = (error && error.message) || 'Could not load domain tools.';
        var retry = document.createElement('button');
        retry.type = 'button';
        retry.className = 'np-secondary-button';
        retry.setAttribute('data-np-domain-card-retry', '');
        retry.textContent = 'Retry';
        errBox.append(msg, retry);
        body.replaceChildren(errBox);
      });
  }

  function updateRemovalGate(root) {
    root.querySelectorAll('[data-np-removal-form]').forEach(function (form) {
      var button = form.querySelector('button[type="submit"]');
      if (button) button.disabled = !removalReady(form);
    });
  }
  function updateSubdomainField(form) {
    if (form.dataset.npSubmitting === 'true') return;
    var field = form.querySelector('[name="label"]');
    if (!field) return;
    var error = subdomainError(field.value, form.dataset.npParentDomain);
    var message = form.querySelector('[data-np-subdomain-field-error]');
    field.setAttribute('aria-invalid', error ? 'true' : 'false');
    field.setCustomValidity(error);
    if (message) { message.textContent = error; message.hidden = !error; }
    var suffix = form.querySelector('[data-np-subdomain-suffix]');
    if (suffix) suffix.hidden = field.value.trim().toLowerCase().replace(/\.$/, '').endsWith('.' + form.dataset.npParentDomain.toLowerCase());
  }
  window.NakpanelDomains = {
    updateRemovalGate: updateRemovalGate,
    subdomainError: subdomainError,
    syncDomainCards: syncDomainCards,
    resolveDomainView: resolveDomainView
  };
  function closeMenu(menu, restoreFocus) {
    menu.open = false;
    menu.classList.remove('np-domain-menu-up');
    if (restoreFocus) menu.querySelector('summary').focus();
  }
  function fitMenu(menu) {
    var content=menu.querySelector('.np-domain-actions-menu,.np-domain-more-menu');
    if (!content) return;
    var layout=menuLayout(menu.querySelector('summary').getBoundingClientRect(),content.scrollHeight+2,window.innerHeight);
    menu.classList.toggle('np-domain-menu-up',layout.up);
    content.style.maxHeight=layout.maxHeight+'px';
  }
  document.addEventListener('toggle', function (event) {
    var target = event.target;
    if (target && target.matches && target.matches('details[data-np-domain-card]')) {
      if (target.open) loadDomainCard(target);
      return;
    }
    var menu = target;
    if (!menu || !menu.matches || !menu.matches('details[data-np-domain-menu]') || !menu.open) return;
    document.querySelectorAll('details[data-np-domain-menu][open]').forEach(function (other) { if (other !== menu) closeMenu(other, false); });
    fitMenu(menu);
  }, true);
  window.addEventListener('resize',function(){document.querySelectorAll('details[data-np-domain-menu][open]').forEach(fitMenu);});
  document.addEventListener('scroll',function(event){if(event.target===document)document.querySelectorAll('details[data-np-domain-menu][open]').forEach(fitMenu);},true);
  document.addEventListener('click', function (event) {
    document.querySelectorAll('details[data-np-domain-menu][open]').forEach(function (menu) { if (!menu.contains(event.target)) closeMenu(menu, false); });
    var cardHeadLink = event.target.closest && event.target.closest('.np-domain-card-head a[href]');
    if (cardHeadLink) {
      handleCardHeadLinkClick(cardHeadLink, event);
      return;
    }
    var toggle = event.target.closest && event.target.closest('[data-np-domain-filters]');
    if (toggle) {
      toggle.setAttribute('aria-expanded', String(toggle.getAttribute('aria-expanded') !== 'true'));
      return;
    }
    var clear = event.target.closest && event.target.closest('[data-np-domain-clear]');
    if (clear) {
      var list = clear.closest('[data-np-list]');
      list.querySelectorAll('[data-np-list-filter]').forEach(function (select) { select.value = ''; });
      var search = list.querySelector('[data-np-list-search]');
      search.value = '';
      search.dispatchEvent(new Event('input', { bubbles: true }));
      search.focus();
      return;
    }
    var viewBtn = event.target.closest && event.target.closest('[data-np-domain-view]');
    if (viewBtn) {
      var nextView = viewBtn.getAttribute('data-np-domain-view');
      var container = viewBtn.closest('[data-np-domain-view-root], .np-domain-inventory');
      if (container && (nextView === 'cards' || nextView === 'table')) {
        var pair = resolveInventoryPair(container);
        writeStoredView(nextView);
        applyDomainView(pair.viewRoot, pair.inventory, nextView);
        syncDomainCards(pair.inventory);
      }
      return;
    }
    var retryBtn = event.target.closest && event.target.closest('[data-np-domain-card-retry]');
    if (retryBtn) {
      var card = retryBtn.closest('details[data-np-domain-card]');
      if (card) {
        delete card.dataset.npCardLoaded;
        delete card.dataset.npCardLoading;
        loadDomainCard(card);
      }
      return;
    }
    var switcherLink = event.target.closest && event.target.closest('details.np-domain-switcher a[href], [data-np-domain-switcher] a[href]');
    if (switcherLink) {
      var switcherMenu = switcherLink.closest('details');
      if (switcherMenu) switcherMenu.open = false;
      if (!(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0)) {
        if (window.NakpanelUI && window.NakpanelUI.navigate) {
          event.preventDefault();
          window.NakpanelUI.navigate(switcherLink.href, { anchor: switcherLink });
        }
      }
      return;
    }
    var refresh = event.target.closest('[data-np-domain-refresh]');
    if (refresh) {
      if (window.NakpanelUI && window.NakpanelUI.refresh) window.NakpanelUI.refresh();
      else window.location.reload();
    }
  });
  document.addEventListener('keydown', function (event) {
    if (event.key !== 'Escape' || document.querySelector('dialog[open]')) return;
    var menu = document.querySelector('details[data-np-domain-menu][open]');
    if (menu) { event.preventDefault(); closeMenu(menu, true); }
  });
  function changed(event) {
    if (event.target && event.target.matches && event.target.matches('select[data-np-domain-switcher]')) {
      if (event.target.value) {
        if (window.NakpanelUI && window.NakpanelUI.navigate) window.NakpanelUI.navigate(event.target.value);
        else window.location.assign(event.target.value);
      }
      return;
    }
    var form = event.target && event.target.closest ? event.target.closest('form') : null;
    if (!form) return;
    if (form.matches('[data-np-removal-form]')) updateRemovalGate(form.parentElement);
    if (form.matches('[data-np-create-subdomain-form]')) updateSubdomainField(form);
  }
  document.addEventListener('input', changed);
  document.addEventListener('change', changed);
  document.addEventListener('nakpanel:list-updated', function (event) {
    var list = event.target;
    if (list && (list.matches('.np-domain-inventory') || list.querySelector('[data-np-domain-cards-panel]'))) {
      syncDomainCards(list);
    }
  });
  document.addEventListener('focusout', function (event) {
    var input = event.target, form = input.closest('[data-np-create-subdomain-form]');
    if (!form || input.name !== 'label' || form.dataset.npSubmitting === 'true') return;
    var normalized = normalizeSubdomainLabel(input.value, form.dataset.npParentDomain);
    if (normalized !== input.value) { input.value = normalized; input.dispatchEvent(new Event('input', {bubbles:true})); }
  });
  if (window.NakpanelUI && window.NakpanelUI.lifecycle && typeof window.NakpanelUI.lifecycle.onMount === 'function') {
    window.NakpanelUI.lifecycle.onMount(function (root) {
      updateRemovalGate(root);
      revealDeliveryTab(root);
      mountDomainInventories(root);
    });
  }
  updateRemovalGate(document);
  revealDeliveryTab(document);
  mountDomainInventories(document);
})();
