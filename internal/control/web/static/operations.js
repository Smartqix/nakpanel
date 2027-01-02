(function () {
  'use strict';

  function createOperationsPoller(env) {
    let generation = 0, controller, timer, scope, identity, cursor = 0, started = false, failures = 0;
    const consumed = env.consumed || new Map();

    function clear() {
      if (timer) env.clearTimeout(timer);
      timer = null;
    }

    function schedule() {
      clear();
      if (started && !env.hidden()) {
        timer = env.setTimeout(poll, failures ? Math.min(60000, 5000 * Math.pow(2, failures)) : 5000);
      }
    }

    async function poll(once = false) {
      clear();
      if (!once && (!started || env.hidden())) return;
      if (once && env.hidden()) return;
      const ticket = generation;
      controller = new AbortController();
      try {
        const result = await env.load(controller.signal, cursor, scope);
        if (ticket !== generation || (!once && !started)) return;
        failures = 0;
        env.render(result.page);
        if (env.events) env.events((result.events || []).filter(e => !e.cursor || e.cursor > cursor));
        cursor = result.cursor;
        consumed.set(identity, cursor);
        env.error(false);
      } catch (err) {
        if (ticket === generation && (once || started) && err.name !== 'AbortError') {
          failures++;
          env.error(true, err);
        }
      } finally {
        if (ticket === generation && !once) schedule();
      }
    }

    return {
      mount(next, seed, authenticatedScope = next) {
        generation++;
        clear();
        if (controller) controller.abort();
        scope = next;
        identity = authenticatedScope;
        cursor = consumed.has(identity) ? consumed.get(identity) : Number(seed) || 0;
        consumed.set(identity, cursor);
        started = true;
        failures = 0;
        poll();
      },
      refresh() {
        if (started) {
          generation++;
          if (controller) controller.abort();
          return poll();
        }
      },
      refreshOnce(next, authenticatedScope) {
        if (next !== undefined) scope = next;
        if (authenticatedScope !== undefined) {
          identity = authenticatedScope;
          cursor = consumed.has(identity) ? consumed.get(identity) : cursor;
        }
        generation++;
        if (controller) controller.abort();
        return poll(true);
      },
      visibility() {
        generation++;
        clear();
        if (controller) controller.abort();
        if (started && !env.hidden()) poll();
      },
      stop() {
        generation++;
        started = false;
        clear();
        if (controller) controller.abort();
      }
    };
  }

  function createOperationsStream(env) {
    let generation = 0, source = null, retryTimer = null, scope = '', identity = '', cursor = 0, started = false, usingPoller = false, healthySince = 0;
    const consumed = env.consumed || new Map();
    const now = env.now || (() => Date.now());
    const upgradeDelay = env.upgradeIntervalMs || 60000;

    function clearRetry() {
      if (retryTimer) env.clearTimeout(retryTimer);
      retryTimer = null;
    }

    function closeSource() {
      if (source) {
        if (typeof source.close === 'function') source.close();
        source = null;
      }
    }

    function advanceCursor(next) {
      const num = Number(next);
      if (Number.isFinite(num) && num > cursor) {
        cursor = num;
        consumed.set(identity, cursor);
        if (env.onCursor) env.onCursor(cursor, identity);
      }
    }

    function scheduleUpgrade(delay = upgradeDelay) {
      clearRetry();
      if (!started || !usingPoller || env.hidden()) return;
      if (typeof env.EventSource !== 'function') return;
      retryTimer = env.setTimeout(() => {
        retryTimer = null;
        if (started && usingPoller && !env.hidden()) connect();
      }, delay);
    }

    function fallbackToPoller() {
      if (!started || usingPoller) return;
      usingPoller = true;
      healthySince = 0;
      if (env.startPoller) env.startPoller(scope, cursor, identity);
      scheduleUpgrade();
    }

    function connect() {
      closeSource();
      clearRetry();
      if (!started || env.hidden()) return false;
      const ES = env.EventSource;
      if (typeof ES !== 'function') {
        fallbackToPoller();
        return false;
      }
      const ticket = generation;
      usingPoller = false;
      healthySince = 0;
      if (env.stopPoller) env.stopPoller();
      if (consumed.has(identity)) {
        cursor = Math.max(cursor, Number(consumed.get(identity)) || 0);
      }
      const rawScope = typeof env.scopeQuery === 'function' ? env.scopeQuery() : (env.scopeQuery || '');
      const q = new URLSearchParams(rawScope);
      q.set('after', String(cursor));
      const url = (env.url || '/api/workspace/stream') + '?' + q.toString();
      const es = new ES(url);
      source = es;

      es.addEventListener('snapshot', ev => {
        if (ticket !== generation || !started || source !== es) return;
        let payload;
        try {
          payload = JSON.parse(ev.data);
        } catch (_) {
          return;
        }
        if (!payload || typeof payload !== 'object') return;
        if (payload.cursor != null) advanceCursor(payload.cursor);
        if (env.onError) env.onError(false);
        if (env.onSnapshot) env.onSnapshot(payload);
      });

      es.addEventListener('operation_event', ev => {
        if (ticket !== generation || !started || source !== es) return;
        let event;
        try {
          event = JSON.parse(ev.data);
        } catch (_) {
          return;
        }
        if (!event || typeof event !== 'object') return;
        if (event.cursor && event.cursor <= cursor) return;
        if (event.cursor) advanceCursor(event.cursor);
        if (env.onEvent) env.onEvent(event);
      });

      es.addEventListener('error', () => {
        if (ticket !== generation || !started || source !== es) return;
        closeSource();
        fallbackToPoller();
      });

      es.addEventListener('auth_expired', () => {
        if (ticket !== generation || !started || source !== es) return;
        generation++;
        started = false;
        usingPoller = false;
        healthySince = 0;
        closeSource();
        clearRetry();
        if (env.stopPoller) env.stopPoller();
        if (env.onError) env.onError(true, { status: 401 });
      });

      return true;
    }

    return {
      mount(nextScope, seed, authenticatedScope = nextScope) {
        generation++;
        closeSource();
        clearRetry();
        scope = nextScope;
        identity = authenticatedScope;
        cursor = consumed.has(identity) ? consumed.get(identity) : Number(seed) || 0;
        consumed.set(identity, cursor);
        started = true;
        usingPoller = false;
        healthySince = 0;
        connect();
      },
      setScope(nextScope) {
        scope = nextScope;
      },
      visibility() {
        generation++;
        closeSource();
        clearRetry();
        if (!started) return;
        if (env.hidden()) {
          if (usingPoller && env.visibilityPoller) env.visibilityPoller();
          return;
        }
        if (usingPoller) {
          if (env.visibilityPoller) env.visibilityPoller();
          scheduleUpgrade();
        } else {
          connect();
        }
      },
      online() {
        if (!started || env.hidden()) return;
        if (usingPoller || !source) connect();
      },
      notifyPollResult(ok) {
        if (!started || !usingPoller) return;
        if (!ok) {
          healthySince = 0;
          clearRetry();
          return;
        }
        const ts = now();
        if (!healthySince) {
          healthySince = ts;
          if (!retryTimer) scheduleUpgrade();
          return;
        }
        if (ts - healthySince >= upgradeDelay) {
          connect();
        }
      },
      isStarted() { return started; },
      isStreaming() { return started && !!source && !usingPoller; },
      isPolling() { return started && usingPoller; },
      identity() { return identity; },
      cursor() { return cursor; },
      stop() {
        generation++;
        started = false;
        usingPoller = false;
        healthySince = 0;
        closeSource();
        clearRetry();
        if (env.stopPoller) env.stopPoller();
      }
    };
  }

  function terminalResults(events) {
    return events.filter(e => e.kind === 'issue.resolved' || e.kind === 'task.failed' || e.kind === 'task.cancelled' || e.kind === 'task.succeeded' && e.trigger === 'manual' && e.operation_kind !== 'reconcile_system');
  }

  async function loadPreferenceForm(form, load, apply, report) {
    if (!form) return;
    const version = Number(form.dataset.npOpLoadVersion || 0) + 1;
    form.dataset.npOpLoadVersion = String(version);
    form.dataset.npOpLoaded = 'false';
    const controls = Array.from(form.querySelectorAll('input[name],select,button[type=submit]'));
    controls.forEach(c => c.disabled = true);
    try {
      const p = await load();
      if (!form.isConnected || form.dataset.npOpLoadVersion !== String(version)) return;
      apply(p);
      form.dataset.npOpLoaded = 'true';
      controls.forEach(c => c.disabled = false);
    } catch (e) {
      if (form.isConnected && form.dataset.npOpLoadVersion === String(version)) report(e.message + ' Reload this page to try again.');
    }
  }

  // Local, fixed guidance. Never echo log lines or pass them to another service.
  const diagnostics = {
    storage: ['Storage limit reached', 'Check disk space, inode usage and the subscription quota. Preserve backups before removing unused files.'],
    access: ['Access was denied', 'Check the site account, file ownership and database grants. Keep permissions limited to the application.'],
    memory: ['Memory limit reached', 'Compare the PHP memory limit with the workload. Check plugins, workers and the plan limit.'],
    upstream: ['The web server lost contact with the application', 'Check PHP-FPM, slow database queries and worker capacity at the same time as the request.'],
    php: ['PHP stopped while processing a request', 'Compare the runtime and required extensions with the last working release. Review the application error at this time.'],
    dns: ['Domain validation or DNS needs review', 'Check public A and AAAA records, delegation and challenge routing for each hostname. Verify DNS before retrying SSL.'],
    backup: ['The recovery point needs verification', 'Check storage access, free space and the encryption key. Confirm the last successful backup before retrying or restoring.'],
    mail: ['Mail delivery or import needs review', 'Check mailbox quota, routing and the queue for the affected address. Verify delivery before resending.'],
    wordpress: ['WordPress could not finish the requested change', 'Refresh the Toolkit inventory. Verify database access and PHP compatibility before retrying the affected step.'],
    deployment: ['The deployment needs review', 'Check the selected commit, Composer requirements, environment and health path. Verify the active release before retrying or rolling back.'],
    task: ['A background process needs review', 'Check the command, working directory, runtime and dependencies. Confirm whether it already changed data before running it again.'],
    hosting: ['Check the hosting configuration', 'Review website status, PHP runtime and web server logs. Verify which changes took effect before retrying.'],
    native: ['The application runtime needs review', 'Check the Node.js or Python entry point, runtime version and health response. Confirm which release is serving traffic before switching versions.'],
    updates: ['The package transaction needs review', 'Refresh the update inventory. Compare the selected versions and check whether additional packages are required before retrying.'],
    webhook: ['The webhook could not be delivered', 'Check the delivery status and receiver availability in API & webhooks. Verify the last receipt before resending an event.'],
    unknown: ['No specific cause identified', 'Compare the time of the event with recent changes and the affected service logs. Check current state before repeating the action.'],
  };
  const diagnosticTopics = new Set(Object.values(diagnostics).map(([title]) => title));

  function explainFailure(kind, line = '') {
    const sample = String(line).slice(0, 4096).toLowerCase();
    if (/no space left|disk quota exceeded/.test(sample))
      return diagnostics.storage;
    if (/permission denied|access denied/.test(sample))
      return diagnostics.access;
    if (/allowed memory size|out of memory/.test(sample))
      return diagnostics.memory;
    if (/upstream timed out|gateway timeout|upstream prematurely|bad gateway/.test(sample))
      return diagnostics.upstream;
    if (kind === 'native_app' || /modulenotfounderror|cannot find module|traceback \(most recent call last\)|syntaxerror:/.test(sample)) return diagnostics.native;
    if (['system_apply_updates','preview_updates','install_updates'].includes(kind)) return diagnostics.updates;
    if (kind === 'notify_site_status') return diagnostics.webhook;
    if (/uncaught|fatal error|parse error/.test(sample))
      return diagnostics.php;
    if (/certificate|acme|nxdomain/.test(sample) || ['tls','dns','issue_certificate','renew_certificate','apply_dns_zone'].includes(kind))
      return diagnostics.dns;
    if (['backup','create_backup','restore_backup','server_backup'].includes(kind))
      return diagnostics.backup;
    if (['mail','mail_import','notification_delivery'].includes(kind))
      return diagnostics.mail;
    if (['wordpress_operation','wordpress'].includes(kind))
      return diagnostics.wordpress;
    if (['deploy_php_release','rollback_php_release','php_deployment','git_deploy','git_fetch'].includes(kind))
      return diagnostics.deployment;
    if (['task','run_scheduled_task','php_worker'].includes(kind))
      return diagnostics.task;
    if (['hosting','create_site','php_fpm','nginx_error'].includes(kind))
      return diagnostics.hosting;
    return diagnostics.unknown;
  }

  function explainLog(lines, source) {
    const entries = lines.slice(0, 250);
    const matches = new Map();
    entries.forEach((line, index) => {
      if (!/error|failed|denied|fatal|timed out|no space left|quota exceeded|bad gateway|nxdomain|cannot find module|traceback \(most recent call last\)/i.test(String(line).slice(0,4096))) return;
      const [title, detail] = explainFailure(source, line);
      if (!matches.has(title)) matches.set(title, {title, detail, lines:[]});
      matches.get(title).lines.push(index + 1);
    });
    return [...matches.values()];
  }

  // Input to the browser model comes exclusively from the fixed catalog.
  // Never copy DOM content, task fields, source names, line numbers or logs.
  async function localExplanation(model, topic, signal) {
    if (!diagnosticTopics.has(topic) || !model?.availability || !model?.create) return {state:'unsupported'};
    const options = {
      expectedInputs: [{type:'text', languages:['en']}],
      expectedOutputs: [{type:'text', languages:['en']}]
    };
    let session;
    try {
      signal.throwIfAborted();
      const availability = await model.availability(options);
      signal.throwIfAborted();
      if (availability !== 'available') return {state:'unavailable'};
      session = await model.create({...options, signal});
      signal.throwIfAborted();
      const prompt = 'Explain the following generic web hosting problem to a site owner in plain English. ' +
        'Use two short sentences. Give a possible cause and a safe read-only check. ' +
        'Do not include links, commands, code, requests for secrets or configuration changes. ' +
        'Do not claim access to any system. Problem category: ' + topic;
      const answer = await session.prompt(prompt, {signal});
      signal.throwIfAborted();
      if (typeof answer !== 'string' || !answer.trim()) return {state:'failed'};
      // Suggestions are plain text, never action targets. Reject obvious links,
      // shell snippets and credential requests even when a model ignores its prompt.
      if (/https?:|www\.|\]\(|[\u0060\u202A-\u202E\u2066-\u2069]|\b(sudo|curl|wget|chmod|chown|systemctl|ssh|rm -|apt-get|password|passphrase|private key|access token|api key)\b/i.test(answer)) return {state:'failed'};
      return {state:'ready', text:answer.trim().slice(0, 900)};
    } catch (_) {
      return {state:signal.aborted ? 'cancelled' : 'failed'};
    } finally {
      try { session?.destroy(); } catch (_) { /* Already destroyed by abort. */ }
    }
  }

  function appendLocalHelp(root, topics, scope) {
    const allowed = [...new Set(topics)].filter(topic => diagnosticTopics.has(topic));
    if (!allowed.length || scope?.aborted) return;
    const details = root.closest('details');
    const box = node('div', null, 'np-local-help');
    const choice = node('label', null, 'np-check');
    const consent = node('input');
    consent.type = 'checkbox';
    consent.autocomplete = 'off';
    choice.append(consent, node('span', 'Allow on-device AI for this explanation'));
    box.append(choice, node('small', 'Uses a model already on this device. Only the problem category is shared with it. No logs, account details or commands are sent.'));
    if (allowed.length === 1) box.append(node('small', 'Selected problem · ' + allowed[0]));
    const picker = node('select');
    if (allowed.length > 1) {
      const label = node('label', 'Problem category');
      allowed.forEach(topic => picker.append(node('option', topic)));
      label.append(picker);
      box.append(label);
    }
    const actions = node('div', null, 'np-button-row');
    const status = node('div');
    status.setAttribute('role','status');
    status.setAttribute('aria-live','polite');
    status.hidden = true;
    let active;
    const ask = button('Explain with AI', run);
    const cancel = button('Cancel', () => {
      stop('Cancelled. The standard checks are still available.');
      ask.focus();
    });
    actions.append(ask, cancel);
    box.append(actions, status);
    root.append(box);
    function sync() {
      ask.disabled = !consent.checked || !!active;
      picker.disabled = !consent.checked || !!active;
      cancel.hidden = !active;
    }
    function show(message) {
      status.textContent = message;
      status.hidden = !message;
    }
    function stop(message = '') {
      if (active) {
        clearTimeout(active.timer);
        active.abort();
        active = null;
      }
      show(message);
      sync();
    }
    function clear() {
      consent.checked = false;
      stop();
    }
    function visibility() {
      if (!details.open) clear();
    }
    consent.addEventListener('change', () => consent.checked ? sync() : clear());
    picker.addEventListener('change', () => show(''));
    details.addEventListener('toggle', visibility);
    window.addEventListener('pagehide', clear);
    scope?.addEventListener('abort', () => {
      clear();
      details.removeEventListener('toggle', visibility);
      window.removeEventListener('pagehide', clear);
    }, {once:true});
    clear();
    async function run() {
      if (active || !consent.checked || !details.open || scope?.aborted) return;
      const controller = new AbortController();
      active = controller;
      sync();
      show('Checking for an on-device model…');
      controller.timer = setTimeout(() => {
        if (active === controller) stop('The local model took too long. Use the standard checks or try again.');
      }, 20000);
      const topic = allowed.length === 1 ? allowed[0] : allowed[picker.selectedIndex];
      let result;
      try {
        result = await localExplanation(window.LanguageModel, topic, controller.signal);
      } catch (_) {
        result = {state:'unsupported'};
      }
      if (active !== controller || !root.isConnected || !details.open) return;
      if (result.state === 'ready') {
        stop('AI suggestion · Check this against the standard guidance. ' + result.text);
      } else if (result.state === 'unsupported') {
        stop('This browser does not support on-device AI. Use the standard checks above.');
      } else if (result.state === 'unavailable') {
        stop('No on-device model is ready. Nakpanel will not download one. Use the standard checks above.');
      } else {
        stop('The local model could not explain this problem. Use the standard checks above.');
      }
    }
  }

  // The cause and next step come first. General checks stay one click below.
  function failureHelp(root, kind, cause, technical) {
    if (cause) {
      const note = node('section', null, 'np-notice np-notice-fail');
      note.dataset.npCause = '';
      note.append(node('strong', cause.title), node('p', cause.next));
      if (technical) {
        const raw = node('details', null, 'np-technical');
        raw.open = true;
        raw.append(node('summary', 'Technical details'), node('pre', technical));
        note.append(raw);
      }
      root.append(note);
    }
    const [title, detail] = cause && diagnostics[cause.topic] || explainFailure(kind);
    const help = node('details', null, 'np-failure-help');
    help.append(node('summary', 'More to check'), node('strong', title), node('p', detail));
    root.append(help);
    appendLocalHelp(help, [title], detailController?.signal);
  }

  function settingsLink(data, text) {
    const destination = settingsDestination(data.settings_url, window.location.pathname);
    if (!destination) return null;
    const link = node('a', text || data.settings_label || 'Open settings', 'np-btn np-btn-secondary');
    link.href = destination;
    return link;
  }

  async function retryTask(id, trigger) {
    if (trigger) trigger.disabled = true;
    const inDialog = !!trigger?.closest('dialog');
    try {
      await request(endpoint + '/tasks/' + id + '/retry', { method: 'POST' });
      if (inDialog) await openDetail('tasks', id);
      status('Trying again now. This list updates by itself.', inDialog);
      refreshView();
    } catch (e) {
      if (trigger) trigger.disabled = false;
      status(e.status === 409 ? 'This task can no longer be retried. Newer work has replaced it.' : e.message, inDialog);
    }
  }

  function settingsDestination(path, pathname) {
    if (typeof path !== 'string' || !path.startsWith('/') || /[\\\u0000-\u0020]/.test(path)) return '';
    let url;
    try { url = new URL(path, 'https://nakpanel.invalid'); } catch (_) { return ''; }
    if (url.origin !== 'https://nakpanel.invalid') return '';
    const support = pathname.match(/^\/support\/customers\/[1-9][0-9]*(?=\/|$)/);
    return (support && /^\/(sites|subscriptions)\/[1-9][0-9]*(?=\/|\?|$)/.test(path) ? support[0] : '') + url.pathname + url.search;
  }

  function canRefreshOperationsRows(tab, paged, dialogOpen, focused) {
    return !dialogOpen && (!paged || tab === 'inbox') && (tab === 'inbox' || !focused);
  }

  async function loadOperationsWindow(load, query, size, signal) {
    const q = new URLSearchParams(query), wanted = Math.max(25, Number(size) || 25);
    q.set('limit', String(Math.min(200, wanted)));
    const first = await load(q, signal);
    if (q.get('view') !== 'inbox') return first;
    let page = first, items = [...(page.notifications || [])];
    const cursors = new Set();
    while (items.length < wanted && page.next_before && !cursors.has(page.next_before)) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
      cursors.add(page.next_before);
      q.set('before', page.next_before);
      q.set('limit', String(Math.min(200, wanted - items.length)));
      page = await load(q, signal);
      items.push(...(page.notifications || []));
    }
    return { ...first, notifications: items, next_before: page.next_before };
  }

  function createOperationsPagination(env) {
    let version = 0, active;
    return {
      async run(trigger) {
        if (active) return false;
        const context = env.capture();
        if (!context) return false;
        const job = { version: ++version, context, controller: new AbortController(), trigger };
        active = job;
        env.pending(trigger, true);
        const current = () => job.version === version && env.isCurrent(context);
        try {
          const page = await env.load(context, job.controller.signal);
          if (!current()) return false;
          env.append(context, page);
          return true;
        } catch (e) {
          if (current() && e.name !== 'AbortError') env.error(e);
          return false;
        } finally {
          if (active === job) {
            active = null;
            env.pending(trigger, false);
          }
        }
      },
      cancel() {
        version++;
        if (active) {
          active.controller.abort();
          env.pending(active.trigger, false);
          active = null;
        }
      }
    };
  }

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      explainFailure, explainLog, localExplanation,
      createOperationsPoller,
      createOperationsStream,
      terminalResults,
      loadPreferenceForm,
      settingsDestination,
      canRefreshOperationsRows,
      loadOperationsWindow,
      createOperationsPagination
    };
  }

  if (typeof window === 'undefined') return;
  window.NakpanelExplainLog = explainLog;
  window.NakpanelLocalHelp = appendLocalHelp;
  const doc = window.document, ui = window.NakpanelUI, notifications = window.NakpanelNotifications;
  if (!ui || !notifications) return;

  const endpoint = '/api/workspace/operations';
  let current = '', currentShell, mountedIdentity = '', detailVersion = 0, detailController, returnFocus, returnFocusToggle = 'inbox', selectedIssue, confirmation, selectedDetail;
  const $ = (s, r = doc) => r.querySelector(s), $$ = (s, r = doc) => Array.from(r.querySelectorAll(s));
  const notificationViews = new Map(), receiptBusy = new Set(), sharedConsumed = new Map(), handledToastIDs = new Set();
  let previewStatus = 'all', shellObserver, receiptActions, toastManager = null, taskDock = null, lastCounts = null, scopedRefreshController = null;

  function ensureToasts() {
    const api = window.NakpanelToasts;
    if (!api) return;
    if (!toastManager) {
      if (typeof api.getSharedToastManager === 'function') {
        toastManager = api.getSharedToastManager({ window, document: doc });
      } else if (typeof api.createToastManager === 'function') {
        toastManager = api.createToastManager({ window, document: doc });
      }
    }
    if (!taskDock && typeof api.createTaskDock === 'function') {
      taskDock = api.createTaskDock({ window, document: doc });
    }
  }

  function notificationView(root) {
    if (!root) return null;
    if (notificationViews.has(root)) return notificationViews.get(root);
    const controller = notifications.createNotificationView(root, {
      identity: mountedIdentity,
      density: root.dataset.npNotificationDensity,
      onOpen: (item, trigger) => {
        selectedIssue = null;
        if (item.issue_id) openDetail('issues', item.issue_id, item.read_at ? null : item.id);
        else if (item.operation_id) openDetail('tasks', item.operation_id, item.read_at ? null : item.id);
        else openNotification(item.id, trigger);
      },
      onReceipt: (id, action, trigger) => receipt(id, action, trigger)
    });
    notificationViews.set(root, controller);
    return controller;
  }

  function positionPreview() {
    const trigger = $('[data-np-op-toggle="inbox"]'), panel = $('[data-np-notification-preview]');
    if (!trigger || !panel || panel.hidden) return;
    const viewport = window.visualViewport, offsetX = viewport?.offsetLeft || 0, offsetY = viewport?.offsetTop || 0, rect = trigger.getBoundingClientRect();
    const p = notifications.notificationPopoverPosition(
      { right: rect.right - offsetX, bottom: rect.bottom - offsetY },
      { width: viewport?.width || window.innerWidth, height: viewport?.height || window.innerHeight }
    );
    Object.assign(panel.style, { left: p.left + offsetX + 'px', top: p.top + offsetY + 'px', width: p.width + 'px', maxHeight: p.maxHeight + 'px' });
  }

  function closeQuick(restore = false) {
    $$('[data-np-op-toggle]').forEach(b => {
      const panel = $('#np-op-' + b.dataset.npOpToggle);
      if (!panel) return;
      const open = !panel.hidden;
      panel.hidden = true;
      b.setAttribute('aria-expanded', 'false');
      if (open && restore) b.focus();
    });
    notificationViews.forEach(controller => {
      controller.closeMenu();
      controller.flush();
    });
  }

  function notificationCounts(counts) {
    const badge = notifications.notificationBadge(counts.unread);
    $$('[data-np-op-count]').forEach(n => {
      const key = n.dataset.npOpCount, count = counts[key] || 0;
      n.textContent = notifications.notificationBadge(count).text;
      n.hidden = count === 0;
      if (key === 'open_issues' && n.closest) {
        const navLink = n.closest('.np-routed-nav-item');
        if (navLink) {
          const baseLabel = navLink.getAttribute('aria-label') || 'Activity';
          navLink.setAttribute('data-np-tooltip', count > 0 ? baseLabel + ' (' + count + ')' : baseLabel);
        }
      }
    });
    const bell = $('[data-np-op-toggle="inbox"]');
    if (bell) bell.setAttribute('aria-label', badge.label);
    $$('[data-np-notification-count]').forEach(n => n.textContent = counts.unread ? counts.unread + ' unread' : 'All read');
    $$('[data-np-op-read-all]').forEach(b => {
      b.dataset.npHasUnread = String(counts.unread > 0);
      b.disabled = !counts.unread || receiptBusy.has('all');
    });
  }

  function receiptError(error, retry) {
    notificationViews.forEach(controller => controller.setError(error.message, retry));
    if (modal()?.open) {
      const region = $('[data-np-op-detail-status]');
      region.hidden = false;
      region.replaceChildren(node('span', 'Opened, but could not mark the notification read. ' + error.message));
      if (retry) region.append(button('Retry', retry));
    }
  }

  function setupReceiptActions() {
    receiptActions?.destroy();
    receiptBusy.clear();
    receiptActions = notifications.createNotificationActions({
      identity: () => mountedIdentity,
      mutate: (id, action, signal) => request(endpoint + '/notifications/' + (action === 'read-all' ? 'read-all?' + scopeQuery() : id + '/' + action), { method: 'POST', signal }),
      pending: (id, busy) => {
        if (busy) receiptBusy.add(String(id));
        else receiptBusy.delete(String(id));
        notificationViews.forEach(controller => controller.setPending(id, busy));
        $$('[data-np-op-read-all]').forEach(b => b.disabled = receiptBusy.has('all') || b.dataset.npHasUnread === 'false');
      },
      clearError: () => {
        notificationViews.forEach(controller => controller.setError(''));
        if (modal()?.open) status('', true);
      },
      success: (id, action) => {
        notificationViews.forEach((controller, root) => {
          if (action === 'read-all') return;
          controller.closeMenu();
          let items = controller.items();
          items = action === 'archive' ? items.filter(n => Number(n.id) !== Number(id)) : items.map(n => Number(n.id) === Number(id) ? { ...n, read_at: new Date().toISOString() } : n);
          const compact = root.dataset.npNotificationDensity === 'compact', statusVal = compact ? previewStatus : new URLSearchParams(window.location.search).get('status');
          if (statusVal === 'unread') items = items.filter(n => !n.read_at);
          controller.render(items, { identity: mountedIdentity, status: statusVal, search: !compact && new URLSearchParams(window.location.search).get('q'), force: true });
        });
        if (action === 'read' && selectedDetail?.kind === 'notifications' && Number(selectedDetail.id) === Number(id)) {
          const state = $('[data-np-notification-detail-read]');
          if (state) state.textContent = 'Read';
        }
      },
      refresh: () => refreshView(),
      error: receiptError
    });
  }

  function node(tag, text, cls) {
    const n = doc.createElement(tag);
    if (text != null) n.textContent = text;
    if (cls) n.className = cls;
    return n;
  }

  function button(text, handler, cls = 'np-btn np-btn-secondary') {
    const b = node('button', text, cls);
    b.type = 'button';
    b.addEventListener('click', handler);
    return b;
  }

  function label(s) {
    return ({
      waiting_retry: 'Waiting to retry',
      succeeded: 'Succeeded',
      failed: 'Failed',
      queued: 'Queued',
      running: 'Running',
      cancelled: 'Cancelled',
      open: 'Open',
      acknowledged: 'Acknowledged',
      checking: 'Checking',
      resolved: 'Fixed'
    })[s] || s;
  }

  async function request(path, options = {}) {
    let response;
    try {
      response = await ui.fetch(path, {
        cache: 'no-store',
        ...options,
        headers: { Accept: 'application/json', ...(options.body ? { 'Content-Type': 'application/json' } : {}), ...options.headers }
      });
    } catch (e) {
      if (e.status === 404) e.message = 'This resource is no longer available in your scope.';
      throw e;
    }
    if (!response.ok) {
      const err = Error(response.status === 404 ? 'This resource is no longer available in your scope.' : response.status === 409 ? 'The resource changed. Refresh and check again.' : 'The request could not be completed. Check status before trying again.');
      err.status = response.status;
      throw err;
    }
    return response.status === 204 || response.status === 202 && !response.headers.get('Content-Type')?.includes('json') ? null : response.json();
  }

  function scopeQuery() { return $('[data-np-operations-shell]')?.dataset.npOperationsScope || ''; }
  function view() { return $('[data-np-operations]')?.dataset.npOperationsView || 'issues'; }

  function pageQuery(tab, before) {
    const q = new URLSearchParams(scopeQuery());
    q.set('view', tab);
    const url = new URL(window.location.href);
    if (tab === view()) {
      ['q', 'status', 'severity'].forEach(k => {
        if (url.searchParams.has(k)) q.set(k, url.searchParams.get(k));
      });
    }
    if (before) q.set('before', before);
    return q;
  }

  function rows(root, page, tab, append = false) {
    if (!root) return;
    if (tab === 'inbox') {
      const controller = notificationView(root), compact = root.dataset.npNotificationDensity === 'compact', q = new URLSearchParams(window.location.search);
      const items = append ? [...controller.items(), ...(page.notifications || [])] : page.notifications || [];
      controller.render(items, { identity: mountedIdentity, status: compact ? previewStatus : q.get('status'), search: !compact && q.get('q'), force: append });
      return;
    }
    if (!append) root.replaceChildren();
    const items = tab === 'tasks' ? page.tasks : tab === 'history' ? page.history : page.issues;
    (items || []).forEach(item => {
      if (append && $('[data-np-op-row-id="' + item.id + '"]', root)) return;
      const row = node('article', null, 'np-op-row');
      row.dataset.npOpRowId = item.id;
      const body = node('div');
      row.append(body);
      if (tab === 'issues' || tab === 'tasks') {
        body.append(button(item.title, () => openDetail(tab, item.id), 'np-op-title'), node('p', item.target));
        if (tab === 'issues') {
          const dot = node('span', null, 'np-op-severity np-op-severity-' + item.severity);
          dot.setAttribute('aria-label', item.severity + ' severity');
          row.prepend(dot);
        }
        const tone = item.state === 'resolved' || item.state === 'succeeded' ? 'ok' : item.state === 'failed' || item.severity === 'critical' ? 'fail' : item.state === 'running' || item.state === 'checking' ? 'run' : 'pend';
        const state = node('span', label(item.state), 'np-status-pill np-status-pill-' + tone);
        row.append(state);
        body.append(node('small', item.cause ? item.cause.title + '. ' + item.cause.next : item.summary || item.stage || ''));
        if (tab === 'tasks' && item.can_retry) row.append(button('Retry', event => retryTask(item.id, event.currentTarget)));
        else if (tab === 'tasks' && item.cause) row.append(button('What to do', () => openDetail(tab, item.id)));
      } else if (tab === 'history') {
        body.append(node('strong', item.summary), node('p', item.kind.replaceAll('.', ' · ').replaceAll('_', ' ')));
        if (item.issue_id) body.append(button('View issue', () => openDetail('issues', item.issue_id)));
        else if (item.operation_id) body.append(button('View task', () => openDetail('tasks', item.operation_id)));
      }
      const at = item.observed_at || item.updated_at || item.created_at;
      const time = node('time', ui.format.time(at));
      time.dateTime = at;
      row.append(time);
      root.append(row);
    });
    if (!root.children.length) root.append(node('p', tab === 'inbox' ? 'Your inbox is clear.' : 'No ' + tab + ' match this view.', 'np-empty'));
  }

  function status(message, detail = false) {
    const n = $(detail ? '[data-np-op-detail-status]' : '[data-np-op-status]');
    if (n) {
      const restore = detail && !message && n.contains(doc.activeElement);
      n.textContent = message;
      if (detail) n.hidden = !message;
      if (restore) $('[data-np-op-close]')?.focus();
    }
  }

  // Navigation replaces the topbar. Retain consumed results until dismissal or a scope change.
  const retainedResults = new Map();

  function presentResults(events) {
    terminalResults(events).forEach(e => retainedResults.set(e.id, e));
    const surface = $('[data-np-op-results]'), list = $('[data-np-op-result-list]');
    if (!surface || !list) return;
    retainedResults.forEach(e => {
      if ($('[data-np-op-result-id="' + e.id + '"]', list)) return;
      const row = node('article', null, 'np-op-result');
      row.dataset.npOpResultId = e.id;
      row.append(node('p', e.summary));
      if (e.issue_id) row.append(button('View issue', () => openDetail('issues', e.issue_id)));
      else if (e.operation_id) row.append(button('View task', () => { selectedIssue = null; openDetail('tasks', e.operation_id); }));
      list.append(row);
    });
    surface.hidden = !list.children.length;
  }

  function showTerminalToasts(events) {
    const terminal = terminalResults(events);
    if (!toastManager || typeof toastManager.show !== 'function') return terminal;
    const modalOpen = !!(modal()?.open || doc.querySelector?.('dialog[open]') || doc.body?.classList?.contains?.('np-modal-open'));
    const fallback = [];
    terminal.forEach(e => {
      const toastId = e.id != null ? 'op-event-' + e.id : undefined;
      if (toastId && handledToastIDs.has(toastId)) return;
      const tone = e.kind === 'task.failed' ? 'error' : e.kind === 'task.cancelled' ? 'warning' : 'success';
      const title = e.kind === 'issue.resolved' ? 'Problem fixed' : e.kind === 'task.failed' ? 'Task failed' : e.kind === 'task.cancelled' ? 'Task cancelled' : 'Task completed';
      const actionLabel = e.kind === 'task.failed' && (e.issue_id || e.operation_id) ? 'Explain failure' : e.issue_id ? 'View issue' : e.operation_id ? 'View task' : '';
      const displayed = toastManager.show({
        id: toastId,
        title,
        message: e.summary || '',
        tone,
        actionLabel,
        onAction: actionLabel ? () => {
          if (e.issue_id) openDetail('issues', e.issue_id);
          else if (e.operation_id) {
            selectedIssue = null;
            openDetail('tasks', e.operation_id);
          }
        } : undefined
      });
      if (displayed || modalOpen) {
        if (toastId) handledToastIDs.add(toastId);
      } else {
        fallback.push(e);
      }
    });
    return fallback;
  }

  function handleEvents(events) {
    if (!events || !events.length) return;
    const fallback = showTerminalToasts(events);
    if (fallback.length) {
      presentResults(fallback);
    } else {
      const surface = $('[data-np-op-results]');
      if (surface && !retainedResults.size) surface.hidden = true;
    }
    if (modal()?.open && selectedDetail && ['issues', 'tasks'].includes(selectedDetail.kind) && !$('[data-np-op-confirm]') && events.some(e => selectedDetail.kind === 'issues' ? e.issue_id === selectedDetail.id : e.operation_id === selectedDetail.id)) {
      openDetail(selectedDetail.kind, selectedDetail.id);
    }
    if (terminalResults(events).length && $('[data-np-operations]')?.dataset.npOpPaged) {
      status('Activity changed. Refresh to see the latest results.');
    }
  }

  function normalizeTasks(tasks) {
    const list = Array.isArray(tasks) ? tasks : (tasks && tasks.items) || [];
    return list.map(i => ({
      ...i,
      title: i.title || i.label || 'Background task',
      updated_at: i.updated_at || i.finalized_at || i.created_at
    }));
  }

  function error(failed, cause) {
    const message = cause?.status === 401 ? 'Your session expired. Refresh this page and sign in again.' : 'Connection interrupted. Showing the last known updates.';
    $$('[data-np-op-shell-status]').forEach(n => n.textContent = failed ? message : '');
    $$('[data-np-notification-status]').forEach(n => {
      n.textContent = failed ? message : '';
      n.hidden = !failed;
    });
    if (failed) status(message);
    doc.documentElement.toggleAttribute('data-np-operations-stale', failed);
  }

  const poller = createOperationsPoller({
    consumed: sharedConsumed,
    setTimeout: window.setTimeout.bind(window),
    clearTimeout: window.clearTimeout.bind(window),
    hidden: () => doc.hidden,
    load: async (signal, cursor) => {
      const q = pageQuery(view() === 'preferences' ? 'issues' : view());
      const feedQ = new URLSearchParams(scopeQuery());
      feedQ.set('after', cursor);
      feedQ.set('limit', 200);
      const [page, feed, tasks, inbox] = await Promise.all([
        loadOperationsWindow((query, signal) => request(endpoint + '?' + query, { signal }), q, view() === 'inbox' ? $('[data-np-operations]')?.dataset.npOpWindow : 25, signal),
        request(endpoint + '/events?' + feedQ, { signal }),
        request('/api/workspace/tasks?' + scopeQuery(), { signal }),
        request(endpoint + '?' + notifications.notificationPreviewQuery(scopeQuery(), previewStatus), { signal })
      ]);
      return { cursor: feed.cursor, events: feed.events, page: { page, tasks, inbox, more: feed.more } };
    },
    render: ({ page, tasks, inbox }) => {
      notificationCounts(page.counts);
      const panel = $('[data-np-operations]');
      if (panel && view() !== 'preferences' && canRefreshOperationsRows(view(), !!panel.dataset.npOpPaged, !!modal()?.open, !!$('[data-np-op-rows]')?.contains(doc.activeElement))) {
        rows($('[data-np-op-rows]'), page, view());
        panel.dataset.npOpNext = page.next_before || 0;
        const more = $('[data-np-op-more]');
        if (more) more.hidden = !page.next_before;
        status('Last checked ' + ui.format.time(page.checked_at) + '.');
      }
      // Quick tasks use the same durable operation DTO as the full page.
      const normalizedTasks = normalizeTasks(tasks);
      rows($('[data-np-op-quick-tasks]'), { tasks: normalizedTasks }, 'tasks');
      rows($('[data-np-op-quick-inbox]'), inbox, 'inbox');
      taskDock?.render(normalizedTasks, {
        identity: mountedIdentity,
        onOpenTask: id => { selectedIssue = null; openDetail('tasks', id); }
      });
      if (typeof CustomEvent === 'function' && doc.dispatchEvent) doc.dispatchEvent(new CustomEvent('np:operations-updated'));
    },
    events: handleEvents,
    error: (failed, cause) => {
      error(failed, cause);
      stream.notifyPollResult(!failed);
    }
  });

  function readDomCounts() {
    // A badge that shows 99+ does not say how many there are.
    const read = key => {
      const raw = ($('[data-np-op-count="' + key + '"]')?.textContent || '').trim();
      return /^\d+$/.test(raw) ? Number(raw) : (raw === '99+' ? null : 0);
    };
    return {unread: read('unread'), open_issues: read('open_issues')};
  }

  async function refreshScopedRegions({ refreshInbox = false, refreshRows = false } = {}) {
    const ticketIdentity = mountedIdentity, ticketCurrent = current;
    const quickInbox = refreshInbox ? $('[data-np-op-quick-inbox]') : null;
    const panel = refreshRows ? $('[data-np-operations]') : null;
    const tab = panel ? view() : '';
    const shouldRefreshRows = Boolean(panel && tab !== 'preferences' && canRefreshOperationsRows(tab, !!panel.dataset.npOpPaged, !!modal()?.open, !!$('[data-np-op-rows]')?.contains(doc.activeElement)));
    if (!quickInbox && !shouldRefreshRows) return;
    scopedRefreshController?.abort();
    const controller = new AbortController();
    scopedRefreshController = controller;
    const signal = controller.signal;
    const jobs = [];
    if (quickInbox) {
      jobs.push(
        request(endpoint + '?' + notifications.notificationPreviewQuery(scopeQuery(), previewStatus), { signal })
          .then(inbox => {
            if (signal.aborted || mountedIdentity !== ticketIdentity) return;
            rows($('[data-np-op-quick-inbox]'), inbox, 'inbox');
          })
          .catch(() => {})
      );
    }
    if (shouldRefreshRows) {
      const q = pageQuery(tab);
      jobs.push(
        loadOperationsWindow((query, sig) => request(endpoint + '?' + query, { signal: sig }), q, tab === 'inbox' ? panel.dataset.npOpWindow : 25, signal)
          .then(page => {
            if (signal.aborted || mountedIdentity !== ticketIdentity || current !== ticketCurrent) return;
            const livePanel = $('[data-np-operations]');
            if (!livePanel || view() !== tab || !canRefreshOperationsRows(tab, !!livePanel.dataset.npOpPaged, !!modal()?.open, !!$('[data-np-op-rows]')?.contains(doc.activeElement))) return;
            if (page.counts) notificationCounts(page.counts);
            rows($('[data-np-op-rows]'), page, tab);
            livePanel.dataset.npOpNext = page.next_before || 0;
            const more = $('[data-np-op-more]');
            if (more) more.hidden = !page.next_before;
            status('Last checked ' + ui.format.time(page.checked_at) + '.');
          })
          .catch(() => {})
      );
    }
    await Promise.all(jobs);
  }

  const stream = createOperationsStream({
    EventSource: window.EventSource,
    consumed: sharedConsumed,
    setTimeout: window.setTimeout.bind(window),
    clearTimeout: window.clearTimeout.bind(window),
    hidden: () => doc.hidden,
    scopeQuery,
    onSnapshot(payload) {
      const prev = lastCounts || readDomCounts();
      const nextCounts = payload.counts || {};
      const unreadChanged = Boolean(payload.counts && nextCounts.unread != null && prev.unread !== null && Number(nextCounts.unread) !== prev.unread);
      const issuesChanged = Boolean(payload.counts && nextCounts.open_issues != null && prev.open_issues !== null && Number(nextCounts.open_issues) !== prev.open_issues);
      if (payload.counts) {
        lastCounts = {
          unread: nextCounts.unread != null ? Number(nextCounts.unread) : prev.unread,
          open_issues: nextCounts.open_issues != null ? Number(nextCounts.open_issues) : prev.open_issues
        };
        notificationCounts(payload.counts);
      }
      const normalizedTasks = normalizeTasks(payload.tasks);
      rows($('[data-np-op-quick-tasks]'), { tasks: normalizedTasks }, 'tasks');
      taskDock?.render(normalizedTasks, {
        identity: mountedIdentity,
        onOpenTask: id => { selectedIssue = null; openDetail('tasks', id); }
      });
      if (unreadChanged || issuesChanged) {
        const previewOpen = !$('#np-op-inbox')?.hidden;
        refreshScopedRegions({
          refreshInbox: previewOpen || unreadChanged,
          refreshRows: true
        });
      }
      if (typeof CustomEvent === 'function' && doc.dispatchEvent) {
        doc.dispatchEvent(new CustomEvent('nakpanel:operations-update', { detail: payload }));
      }
    },
    onEvent(e) {
      handleEvents([e]);
      const previewOpen = !$('#np-op-inbox')?.hidden;
      refreshScopedRegions({
        refreshInbox: previewOpen,
        refreshRows: true
      });
    },
    onError: error,
    startPoller(nextScope, seed, id) {
      poller.mount(nextScope, seed, id);
    },
    stopPoller() {
      poller.stop();
    },
    visibilityPoller() {
      poller.visibility();
    }
  });

  function refreshView() {
    if (stream.isPolling()) return poller.refresh();
    return poller.refreshOnce(current || window.location.pathname + window.location.search, mountedIdentity);
  }

  const pagination = createOperationsPagination({
    capture() {
      const panel = $('[data-np-operations]'), root = $('[data-np-op-rows]');
      return panel && root ? { key: current, identity: mountedIdentity, panel, root, tab: view(), query: pageQuery(view(), panel.dataset.npOpNext) } : null;
    },
    isCurrent: c => c.key === current && c.identity === mountedIdentity && c.panel.isConnected && c.panel === $('[data-np-operations]') && c.root === $('[data-np-op-rows]'),
    load: (c, signal) => request(endpoint + '?' + c.query, { signal }),
    append(c, page) {
      rows(c.root, page, c.tab, true);
      c.panel.dataset.npOpNext = page.next_before || 0;
      c.panel.dataset.npOpPaged = 'true';
      if (c.tab === 'inbox') c.panel.dataset.npOpWindow = String(c.root.querySelectorAll('[data-np-notification-id]').length);
      const more = $('[data-np-op-more]', c.panel);
      if (more) more.hidden = !page.next_before;
    },
    pending: (trigger, busy) => { if (trigger) trigger.disabled = busy; },
    error: e => status(e.message)
  });

  async function receipt(id, action, trigger, options = {}) {
    const origin = [...notificationViews].find(([root]) => trigger && root.contains(trigger));
    const removed = action === 'archive' || (origin && (origin[0].dataset.npNotificationDensity === 'compact' ? previewStatus : new URLSearchParams(window.location.search).get('status')) === 'unread');
    const restore = origin?.[1].focusAfter(id, removed);
    const saved = await receiptActions.run(id, action, options);
    if (saved && !modal()?.open) {
      if (restore) restore();
      else if (trigger) notifications.restoreNotificationFocus(trigger, $('[data-np-op-toggle="inbox"]') || $('#np-operations-title'));
    }
    return saved;
  }

  function modal() { return $('#np-operation-detail'); }
  function restoreDetailFocus() { notifications.restoreNotificationFocus(returnFocus, $('[data-np-op-toggle="' + returnFocusToggle + '"]') || $('#np-operations-title') || $('#main-content')); }

  function closeDetail(refresh = true) {
    detailVersion++;
    detailController?.abort();
    const dialog = modal();
    if (dialog?.open) {
      if (ui.dialogs) ui.dialogs.close(dialog);
      else dialog.close();
    }
    selectedDetail = null;
    restoreDetailFocus();
    if (refresh) refreshView();
  }

  function showDetail(dialog, trigger) {
    if (!dialog.open) returnFocusToggle = $('#np-op-tasks')?.hidden === false ? 'tasks' : 'inbox';
    closeQuick();
    dialog.classList.toggle('np-notification-detail', selectedDetail?.kind === 'notifications');
    if (ui.dialogs) ui.dialogs.open(dialog, trigger);
    else dialog.showModal();
    $('[data-np-op-close]', dialog)?.focus();
  }

  async function openNotification(id, trigger) {
    const dialog = modal();
    if (!dialog) return;
    dialog.classList.add('np-notification-detail');
    const ticket = ++detailVersion;
    detailController?.abort();
    detailController = new AbortController();
    returnFocus = trigger || doc.activeElement;
    selectedDetail = { kind: 'notifications', id: Number(id) };
    selectedIssue = null;
    confirmation = null;
    $('#np-op-detail-title').textContent = 'Notification';
    const body = $('[data-np-op-detail-body]');
    body.replaceChildren(node('p', 'Loading notification…'));
    status('', true);
    showDetail(dialog, returnFocus);
    const signal = detailController.signal, isCur = () => ticket === detailVersion && dialog.open && !signal.aborted;
    await notifications.loadNotificationDetail({
      isCurrent: isCur,
      load: () => request(endpoint + '/notifications/' + id + '?' + scopeQuery(), { signal }),
      render: data => {
        $('#np-op-detail-title').textContent = data.title;
        body.replaceChildren(node('p', data.summary, 'np-notification-detail-message'));
        const meta = node('dl', null, 'np-notification-detail-meta');
        for (const [key, value] of [['Resource', data.target || 'Workspace'], ['Received', ui.format.time(data.created_at)], ['Status', data.read_at ? 'Read' : 'Unread']]) {
          const term = node('dt', key), definition = node('dd', value);
          if (key === 'Status') definition.dataset.npNotificationDetailRead = '';
          meta.append(term, definition);
        }
        const footer = node('div', null, 'np-notification-detail-footer');
        footer.append(node('small', 'Read status is personal to your account.'), button('Done', () => closeDetail()));
        body.append(meta, footer);
      },
      read: data => data.read_at ? Promise.resolve(true) : markOpenedNotification(id, ticket),
      error: e => {
        body.replaceChildren(node('p', e.message));
        const retry = button('Try again', () => openNotification(id, returnFocus));
        body.append(retry);
        status(e.status === 401 ? 'Sign in again to load this notification.' : 'Notification details could not be loaded. No read status was changed.', true);
      }
    });
  }

  async function openDetail(kind, id, notificationID) {
    const dialog = modal();
    if (!dialog) {
      const url = new URL('/activity', window.location.origin);
      url.searchParams.set('tab', kind);
      url.searchParams.set(kind === 'issues' ? 'issue' : 'task', id);
      window.location.assign(url);
      return;
    }
    const ticket = ++detailVersion;
    detailController?.abort();
    detailController = new AbortController();
    if (!dialog.open) returnFocus = doc.activeElement;
    selectedDetail = { kind, id: Number(id) };
    confirmation = null;
    const body = $('[data-np-op-detail-body]');
    body.replaceChildren(node('p', 'Loading current details…'));
    status('', true);
    if (!dialog.open) showDetail(dialog, returnFocus);
    try {
      const data = await request(endpoint + '/' + kind + '/' + id, { signal: detailController.signal });
      if (ticket !== detailVersion || !dialog.open) return;
      body.replaceChildren();
      if (kind === 'tasks') {
        renderTask(body, data);
        await markOpenedNotification(notificationID, ticket);
        return;
      }
      selectedIssue = data;
      $('#np-op-detail-title').textContent = data.title;
      const open = data.state !== 'resolved', admin = doc.body.dataset.npRole === 'admin' && !location.pathname.startsWith('/support/');
      body.append(node('p', data.target), node('span', label(data.state), 'np-status-pill np-status-pill-' + (!open ? 'ok' : data.severity === 'critical' ? 'fail' : 'pend')));
      if (!data.cause || !open) body.append(node('p', data.summary));
      if (open && data.resource_available !== false) {
        failureHelp(body, data.kind === 'operation_failed' ? String(data.condition || '').split(':')[0] : data.kind, data.cause);
      }
      const actions = node('div', null, 'np-op-actions');
      if (open && data.resource_available && admin && data.kind === 'backup') actions.append(button('Retry backup', () => preflight(data)));
      const link = settingsLink(data);
      if (link) actions.append(link);
      else body.append(node('p', data.settings_unavailable || 'You cannot open these settings with your current access.'));
      if (open && ['backup', 'tls', 'hosting', 'mail'].includes(data.kind)) actions.append(button('Check again', () => mutateIssue(id, 'verify')));
      if (open && !data.acknowledged_at) actions.append(button('Acknowledge', () => mutateIssue(id, 'acknowledge')));
      body.append(actions);
      body.append(node('p', 'Last seen ' + ui.format.time(data.observed_at) + (data.occurrences > 1 ? ' · happened ' + data.occurrences + ' times' : '') + (data.acknowledged_at ? ' · acknowledged ' + ui.format.time(data.acknowledged_at) : ''), 'np-muted'));
      if (data.verification) {
        const rc = node('section', null, 'np-op-receipt');
        rc.append(node('h3', 'Fixed'), node('p', data.verification.summary), node('p', ui.format.time(data.verification.observed_at)));
        body.append(rc);
      } else if (open) {
        body.append(node('p', data.last_check_status === 'unknown' && data.kind !== 'operation_failed' ? 'The last check could not confirm a fix, so this issue stays open.' : 'This issue closes by itself once the problem is fixed.', 'np-muted'));
      }
      await markOpenedNotification(notificationID, ticket);
      if (data.operation_id && ticket === detailVersion) {
        const task = await request(endpoint + '/tasks/' + data.operation_id, { signal: detailController.signal });
        if (ticket === detailVersion) renderTask(body, task);
      }
    } catch (e) {
      if (ticket === detailVersion && e.name !== 'AbortError') {
        body.replaceChildren(node('p', e.message));
        status('Details could not be loaded. Existing resources were preserved.', true);
      }
    }
  }

  async function markOpenedNotification(id, ticket) {
    if (!id || ticket !== detailVersion || !modal()?.open) return false;
    return receipt(id, 'read', null, { signal: detailController.signal, isCurrent: () => ticket === detailVersion && !!modal()?.open });
  }

  function renderTask(root, data) {
    const op = data.operation;
    $('#np-op-detail-title').textContent = selectedIssue?.operation_id === op.id ? selectedIssue.title : op.title;
    root.append(node('h3', selectedIssue ? 'Task' : 'Status'), node('p', label(op.state) + ' · ' + op.target));
    const known = $('[data-np-cause]', root);
    if ((op.cause || op.state === 'failed') && !known && !$('.np-failure-help', root)) failureHelp(root, op.kind, op.cause, data.technical);
    else if (known && data.technical && !$('.np-technical', known)) {
      const raw = node('details', null, 'np-technical');
      raw.open = true;
      raw.append(node('summary', 'Technical details'), node('pre', data.technical));
      known.append(raw);
    }
    if (op.cause || op.state === 'failed') {
      const actions = node('div', null, 'np-op-actions');
      if (op.can_retry) actions.append(button('Retry', event => retryTask(op.id, event.currentTarget)));
      const link = $('a.np-btn-secondary', root) ? null : settingsLink(data);
      if (link) actions.append(link);
      if (actions.children.length) root.append(actions);
    }
    if ((data.attempts || []).length) root.append(node('h3', 'Attempts'));
    (data.attempts || []).forEach(a => {
      const row = node('article', null, 'np-op-attempt');
      row.append(node('strong', 'Attempt ' + a.number + ' · ' + label(a.state)), node('p', ui.format.time(a.started_at) + (a.finished_at ? ' → ' + ui.format.time(a.finished_at) : '')));
      root.append(row);
    });
    if (!(data.attempts || []).length && op.state === 'queued') root.append(node('p', 'Waiting to start.'));
  }

  async function mutateIssue(id, action) {
    try {
      await request(endpoint + '/issues/' + id + '/' + action, { method: 'POST' });
      status(action === 'verify' ? 'Checking again. The issue closes when the check passes.' : 'Acknowledged. The issue stays open until the problem is fixed.', true);
      refreshView();
      if (action === 'acknowledge') await openDetail('issues', id);
    } catch (e) {
      status(e.message, true);
    }
  }

  async function preflight(issue) {
    const body = $('[data-np-op-detail-body]');
    const previous = $('[data-np-op-confirm]', body);
    previous?.remove();
    const section = node('section', null, 'np-op-confirm');
    section.dataset.npOpConfirm = '';
    section.append(node('h3', 'Retry backup'), node('p', 'A new backup will be created from current settings. Existing archives and failed attempts will be kept.'));
    body.prepend(section);
    try {
      const p = await request(endpoint + '/issues/' + issue.id + '/preflight');
      section.append(node('p', p.target || ''));
      (p.checks || []).forEach(c => section.append(node('p', (c.passed ? '✓ ' : '○ ') + c.label)));
      if (!p.allowed) {
        section.append(node('p', p.reason || 'Current prerequisites prevent this action.'));
        return;
      }
      confirmation = p.confirmation;
      const lbl = node('label'), check = node('input');
      check.type = 'checkbox';
      lbl.append(check, doc.createTextNode(' I understand this creates a new backup and uses current storage capacity.'));
      section.append(lbl);
      const retry = button('Create backup and retry', async () => {
        retry.disabled = true;
        try {
          const result = await request(endpoint + '/issues/' + issue.id + '/recover', { method: 'POST', body: JSON.stringify({ confirmation, confirmed: check.checked }) });
          section.replaceChildren(node('h3', 'Backup started'), node('p', 'Nakpanel is trying again, then checks the result.'), button('View task', () => { selectedIssue = null; openDetail('tasks', result.operation_id); }));
          refreshView();
        } catch (e) {
          status(e.message, true);
          retry.disabled = false;
        }
      });
      retry.disabled = true;
      check.addEventListener('change', () => retry.disabled = !check.checked);
      section.append(retry);
      check.focus();
    } catch (e) {
      section.append(node('p', e.message));
    }
  }

  async function loadPreferences(onlyPolicy = false) {
    const policy = $('[data-np-op-delivery-policy]');
    const policyLoad = loadPreferenceForm(policy, () => request(endpoint + '/delivery-policy'), p => {
      policy.elements.enabled.checked = p.enabled;
      $('[data-np-op-policy-health]', policy).textContent = p.smtp_configured ? 'SMTP is configured. Acceptance is recorded separately from inbox arrival.' : 'Server SMTP is not configured. Ask the operator to configure it.';
    }, message => $('[data-np-op-policy-status]', policy).textContent = message);
    if (onlyPolicy) { await policyLoad; return; }
    const form = $('[data-np-op-preferences]');
    await Promise.all([policyLoad, loadPreferenceForm(form, () => request(endpoint + '/preferences'), p => {
      form.elements.email_mode.value = p.email_mode;
      $('[data-np-op-delivery-health]', form).textContent = p.delivery_health || 'Email acceptance is recorded separately from inbox state.';
    }, message => $('[data-np-op-preference-status]', form).textContent = message)]);
  }

  function mount() {
    const shell = $('[data-np-operations-shell]');
    if (!shell) {
      stream.stop();
      poller.stop();
      taskDock?.render([], { identity: '' });
      currentShell = null;
      return;
    }
    const key = window.location.pathname + window.location.search;
    const identity = (doc.body.dataset.npOperationsActor || doc.body.dataset.npRole) + '|' + scopeQuery();
    const identityChanged = identity !== mountedIdentity;
    if (key === current && shell === currentShell && !identityChanged) return;
    pagination.cancel();
    if (modal()?.open) closeDetail(false);
    current = key;
    currentShell = shell;
    notificationViews.forEach(controller => controller.destroy());
    notificationViews.clear();
    shellObserver?.disconnect();
    // The shared stack lives outside the swapped fragment, including queued
    // actions and screen reader announcements from the previous customer.
    if (identityChanged && mountedIdentity !== undefined) {
      toastManager?.destroy();
      toastManager = null;
    }
    ensureToasts();
    if (identityChanged) {
      retainedResults.clear();
      handledToastIDs.clear();
      lastCounts = readDomCounts();
      previewStatus = 'all';
      $('[data-np-op-result-list]')?.replaceChildren();
      const results = $('[data-np-op-results]');
      if (results) results.hidden = true;
      mountedIdentity = identity;
      taskDock?.render([], { identity: mountedIdentity });
    }
    $$('[data-np-notification-list]').forEach(root => {
      const controller = notificationView(root);
      controller.render(controller.items(), {
        identity,
        force: true,
        status: root.dataset.npNotificationDensity === 'compact' ? previewStatus : new URLSearchParams(window.location.search).get('status')
      });
    });
    if (!receiptActions || identityChanged) setupReceiptActions();
    if (window.ResizeObserver) {
      shellObserver = new ResizeObserver(positionPreview);
      shellObserver.observe(shell);
    }
    presentResults([]);
    if (!stream.isStarted() || identityChanged) {
      stream.mount(key, shell.dataset.npOperationsCursor, identity);
    } else if (stream.isPolling()) {
      poller.mount(key, shell.dataset.npOperationsCursor, identity);
    } else {
      stream.setScope(key);
    }
    loadPreferences();
    const q = new URLSearchParams(window.location.search), openRequested = () => {
      if (current !== key) return;
      if (q.get('issue')) openDetail('issues', q.get('issue'));
      else if (q.get('task')) openDetail('tasks', q.get('task'));
    };
    if (ui.dialogs) openRequested();
    else doc.addEventListener('DOMContentLoaded', openRequested, { once: true });
  }

  doc.addEventListener('np:operations-refresh', refreshView);

  doc.addEventListener('click', async event => {
    const target = event.target.closest('button');
    if (!target) return;
    if (target.matches('[data-np-op-retry]')) { retryTask(target.dataset.npOpRetry, target); return; }
    if (target.matches('[data-np-op-detail]')) { selectedIssue = null; openDetail(target.dataset.npOpDetail, target.dataset.npOpId, target.dataset.npOpOpenNotification); }
    if (target.matches('[data-np-notification-close]')) closeQuick(true);
    if (target.matches('[data-np-notification-filter]')) {
      const preview = target.closest('[data-np-notification-preview]');
      if (preview) {
        previewStatus = target.dataset.npNotificationFilter;
        $$('[data-np-notification-filter]', preview).forEach(b => b.setAttribute('aria-pressed', String(b === target)));
        notificationView($('[data-np-op-quick-inbox]')).closeMenu();
        const loading = $('[data-np-notification-status]', preview);
        loading.textContent = 'Loading notifications…';
        loading.hidden = false;
        refreshView();
      } else {
        const form = target.closest('form');
        form.elements.status.value = target.dataset.npNotificationFilter === 'unread' ? 'unread' : '';
        form.requestSubmit();
      }
    }
    if (target.matches('[data-np-op-dismiss-results]')) { retainedResults.clear(); $('[data-np-op-result-list]').replaceChildren(); $('[data-np-op-results]').hidden = true; }
    if (target.matches('[data-np-op-close]')) closeDetail();
    if (target.matches('[data-np-op-refresh]')) { delete $('[data-np-operations]').dataset.npOpPaged; refreshView(); }
    if (target.matches('[data-np-op-read]')) receipt(target.dataset.npOpRead, 'read', target);
    if (target.matches('[data-np-op-archive]')) receipt(target.dataset.npOpArchive, 'archive', target);
    if (target.matches('[data-np-op-read-all]')) receipt('all', 'read-all', target);
    if (target.matches('[data-np-op-more]')) pagination.run(target);
    if (target.matches('[data-np-op-toggle]')) {
      const id = 'np-op-' + target.dataset.npOpToggle, panel = $('#' + id), open = panel.hidden;
      closeQuick();
      panel.hidden = !open;
      target.setAttribute('aria-expanded', String(open));
      if (open) { positionPreview(); panel.focus(); refreshView(); }
    }
  });

  doc.addEventListener('click', e => { if (!e.target.closest('.np-op-top') && !e.target.closest('dialog')) closeQuick(); });
  doc.addEventListener('keydown', e => { if (e.key === 'Escape') { if ($('dialog[open]')) return; closeQuick(true); } });
  doc.addEventListener('cancel', e => { if (e.target === modal()) { e.preventDefault(); closeDetail(); } }, true);
  doc.addEventListener('close', e => {
    // A queued close from the previous view can arrive after the same
    // dialog has reopened. Its controller now belongs to the new request.
    if (e.target === modal() && !e.target.open) {
      detailVersion++;
      detailController?.abort();
      selectedDetail = null;
      if (!$('dialog[open]')) restoreDetailFocus();
    }
  }, true);
  doc.addEventListener('submit', async e => {
    const form = e.target;
    if (form.matches('[data-np-op-delivery-policy]')) {
      e.preventDefault();
      e.stopImmediatePropagation();
      if (form.dataset.npOpLoaded !== 'true') return;
      const save = $('button[type=submit]', form);
      save.disabled = true;
      try {
        await request(endpoint + '/delivery-policy', { method: 'POST', body: JSON.stringify({ enabled: form.elements.enabled.checked }) });
        $('[data-np-op-policy-status]', form).textContent = 'Server policy saved.';
        await loadPreferences(true);
      } catch (err) {
        $('[data-np-op-policy-status]', form).textContent = err.message;
      } finally {
        save.disabled = form.dataset.npOpLoaded !== 'true';
      }
      return;
    }
    if (!form.matches('[data-np-op-preferences]')) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (form.dataset.npOpLoaded !== 'true') return;
    const st = $('[data-np-op-preference-status]', form), save = $('button[type="submit"]', form);
    save.disabled = true;
    try {
      await request(endpoint + '/preferences', { method: 'POST', body: JSON.stringify({ email_mode: form.elements.email_mode.value }) });
      st.textContent = 'Preferences saved. Critical and security notices remain in your inbox.';
    } catch (err) {
      st.textContent = err.message;
    } finally {
      save.disabled = false;
    }
  }, true);

  window.addEventListener('resize', positionPreview);
  window.addEventListener('scroll', positionPreview, true);
  window.visualViewport?.addEventListener('resize', positionPreview);
  window.visualViewport?.addEventListener('scroll', positionPreview);
  window.addEventListener('online', () => stream.online());
  doc.addEventListener('visibilitychange', () => stream.visibility());
  window.addEventListener('pagehide', () => {
    pagination.cancel();
    scopedRefreshController?.abort();
    scopedRefreshController = null;
    stream.stop();
    poller.stop();
    receiptActions?.destroy();
    receiptActions = null;
    toastManager?.destroy();
    toastManager = null;
    taskDock?.destroy();
    taskDock = null;
  });
  window.addEventListener('pageshow', event => {
    // Initial mount already opened any requested task or issue.
    if (event.persisted) { current = ''; mount(); }
  });

  if (ui.lifecycle) {
    ui.lifecycle.onMount(mount);
    ui.lifecycle.onUnmount(root => {
      const opsPanel = $('[data-np-operations]');
      const mainUnmount = root.id === 'main-content' || !!(opsPanel && root.contains?.(opsPanel));
      const shellUnmount = !!(currentShell && (root === doc || root === currentShell || root.contains?.(currentShell)));
      if (mainUnmount || shellUnmount) {
        pagination.cancel();
        scopedRefreshController?.abort();
        scopedRefreshController = null;
        detailVersion++;
        detailController?.abort();
        if (modal()?.open) closeDetail(false);
        current = '';
      }
      if (shellUnmount) {
        receiptActions?.destroy();
        receiptActions = null;
        stream.stop();
        poller.stop();
        currentShell = null;
      }
    });
  }

  mount();
})();
