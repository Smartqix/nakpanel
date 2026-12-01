(function () {
  'use strict';

  function resolveEnv(env) {
    const opts = env || {};
    const win = opts.window || (typeof window !== 'undefined' ? window : null);
    const doc = opts.document || win?.document;
    const setTimeoutFn = opts.setTimeout || (win ? win.setTimeout.bind(win) : setTimeout);
    const clearTimeoutFn = opts.clearTimeout || (win ? win.clearTimeout.bind(win) : clearTimeout);
    const nowFn = opts.now || (() => Date.now());
    const MutationObserverCtor = opts.MutationObserver || win?.MutationObserver || (typeof MutationObserver !== 'undefined' ? MutationObserver : null);
    return { win, doc, setTimeoutFn, clearTimeoutFn, nowFn, MutationObserverCtor };
  }

  function createToastManager(env) {
    const { doc, setTimeoutFn, clearTimeoutFn, nowFn, MutationObserverCtor } = resolveEnv(env);
    if (!doc) {
      return { show() { return false; }, dismiss() {}, flushQueued() {}, destroy() {} };
    }

    const stack = doc.createElement('div');
    stack.className = 'np-toast-stack';
    stack.setAttribute('role', 'region');
    stack.setAttribute('aria-label', 'Status notifications');
    stack.setAttribute('popover', 'manual');

    const politeLive = doc.createElement('div');
    politeLive.className = 'np-sr-only';
    politeLive.setAttribute('aria-live', 'polite');
    politeLive.setAttribute('aria-atomic', 'true');

    const assertiveLive = doc.createElement('div');
    assertiveLive.className = 'np-sr-only';
    assertiveRegionInit(assertiveLive);

    function assertMount() {
      const host = doc.body || doc.documentElement;
      if (!host) return;
      if (!stack.parentNode) host.append(stack);
      if (!politeLive.parentNode) host.append(politeLive);
      if (!assertiveLive.parentNode) host.append(assertiveLive);
    }

    function assertiveRegionInit(node) {
      node.setAttribute('aria-live', 'assertive');
      node.setAttribute('aria-atomic', 'true');
    }

    assertMount();

    const active = [];
    const queued = [];
    let destroyed = false;
    let popoverOpen = false;
    let priorFocus = null;

    function isModalOpen() {
      return !!(doc.querySelector?.('dialog[open]') || doc.body?.classList?.contains?.('np-modal-open'));
    }

    function hasId(id) {
      if (id === undefined || id === null || id === '') return false;
      const key = String(id);
      return active.some(item => item.id === key) || queued.some(item => item.id === key);
    }

    function announce(text, tone, hasAction) {
      if (!text && !hasAction) return;
      const announcement = hasAction ? (text ? text + '. Actions available' : 'Actions available') : text;
      const urgent = tone === 'error';
      if (typeof doc.ariaNotify === 'function') {
        try {
          doc.ariaNotify(announcement, { priority: urgent ? 'high' : 'normal' });
          return;
        } catch {
          // Use the live region if the browser rejects the announcement.
        }
      }
      const target = urgent ? assertiveLive : politeLive;
      target.textContent = '';
      target.textContent = announcement;
    }

    function clearTimer(entry) {
      if (entry.timer !== null) {
        clearTimeoutFn(entry.timer);
        entry.timer = null;
      }
    }

    function scheduleTimer(entry) {
      clearTimer(entry);
      if (destroyed || entry.dismissed || entry.tone === 'error' || entry.hovered || entry.focused) return;
      entry.startedAt = nowFn();
      entry.timer = setTimeoutFn(() => {
        entry.timer = null;
        dismissEntry(entry, { manual: false });
      }, entry.remaining);
    }

    function pauseTimer(entry) {
      if (entry.timer === null) return;
      clearTimer(entry);
      const elapsed = Math.max(0, nowFn() - entry.startedAt);
      entry.remaining = Math.max(0, entry.remaining - elapsed);
    }

    function resumeTimer(entry) {
      if (!entry.hovered && !entry.focused) scheduleTimer(entry);
    }

    function dismissEntry(entry, options = {}) {
      if (!entry || entry.dismissed) return;
      entry.dismissed = true;
      clearTimer(entry);
      const idx = active.indexOf(entry);
      if (idx >= 0) active.splice(idx, 1);

      const activeEl = doc.activeElement;
      const hadFocus = !!(activeEl && (activeEl === entry.el || entry.el.contains?.(activeEl)));
      entry.el.remove();

      if (active.length === 0 && typeof stack.hidePopover === 'function') {
        try { stack.hidePopover(); } catch (_) {}
        popoverOpen = false;
      }

      if (options.manual && hadFocus) {
        const next = active[idx] || active[idx - 1];
        if (next && typeof next.closeBtn.focus === 'function') {
          next.closeBtn.focus();
        } else if (options.restoreFocus !== false && priorFocus && priorFocus.isConnected && typeof priorFocus.focus === 'function') {
          priorFocus.focus();
        }
      }
      if (active.length === 0) priorFocus = null;
    }

    function renderToast(spec) {
      if (destroyed) return false;
      assertMount();
      const tone = spec.tone || 'info';
      const el = doc.createElement('article');
      el.className = 'np-toast np-toast-' + tone;
      el.dataset.npToastTone = tone;
      if (spec.id !== null) el.dataset.npToastId = spec.id;

      const content = doc.createElement('div');
      content.className = 'np-toast-content';
      if (spec.title) {
        const heading = doc.createElement('strong');
        heading.className = 'np-toast-title';
        heading.textContent = spec.title;
        content.append(heading);
      }
      if (spec.message) {
        const body = doc.createElement('p');
        body.className = 'np-toast-message';
        body.textContent = spec.message;
        content.append(body);
      }

      const actions = doc.createElement('div');
      actions.className = 'np-toast-actions';
      if (spec.actionLabel && typeof spec.onAction === 'function') {
        const actionBtn = doc.createElement('button');
        actionBtn.type = 'button';
        actionBtn.className = 'np-secondary-button np-toast-action';
        actionBtn.textContent = spec.actionLabel;
        actionBtn.addEventListener('click', () => {
          spec.onAction();
          dismissEntry(entry, { manual: false, restoreFocus: false });
        });
        actions.append(actionBtn);
      }

      const closeBtn = doc.createElement('button');
      closeBtn.type = 'button';
      closeBtn.className = 'np-toast-close';
      closeBtn.setAttribute('aria-label', 'Dismiss notification');
      closeBtn.textContent = '×';

      el.append(content, actions, closeBtn);

      const duration = spec.duration > 0 ? spec.duration : 6000;
      const entry = {
        id: spec.id,
        tone,
        el,
        closeBtn,
        timer: null,
        remaining: duration,
        startedAt: 0,
        hovered: false,
        focused: false,
        dismissed: false
      };

      closeBtn.addEventListener('click', () => dismissEntry(entry, { manual: true }));
      el.addEventListener('mouseenter', () => { entry.hovered = true; pauseTimer(entry); });
      el.addEventListener('mouseleave', () => { entry.hovered = false; resumeTimer(entry); });
      el.addEventListener('focusin', () => { entry.focused = true; pauseTimer(entry); });
      el.addEventListener('focusout', e => {
        if (e.relatedTarget && el.contains?.(e.relatedTarget)) return;
        entry.focused = false;
        resumeTimer(entry);
      });

      if (active.length === 0 && doc.activeElement && !stack.contains?.(doc.activeElement)) {
        priorFocus = doc.activeElement;
      }

      active.push(entry);
      stack.append(el);

      if (!popoverOpen && typeof stack.showPopover === 'function') {
        try { stack.showPopover(); } catch (_) {}
        popoverOpen = true;
      }

      const visibleText = [spec.title, spec.message].filter(Boolean).join('. ');
      announce(visibleText, tone, Boolean(spec.actionLabel && typeof spec.onAction === 'function'));
      scheduleTimer(entry);
      return true;
    }

    function flushQueued() {
      if (destroyed || isModalOpen() || queued.length === 0) return;
      const pending = queued.splice(0, queued.length);
      for (const spec of pending) renderToast(spec);
    }

    function onStackFocusIn(e) {
      if (e.relatedTarget && !stack.contains?.(e.relatedTarget)) {
        priorFocus = e.relatedTarget;
      }
    }

    function onCloseCapture() {
      if (destroyed) return;
      if (!isModalOpen()) {
        flushQueued();
        return;
      }
      Promise.resolve().then(() => {
        if (!destroyed && !isModalOpen()) flushQueued();
      });
    }

    stack.addEventListener('focusin', onStackFocusIn);
    doc.addEventListener('close', onCloseCapture, true);

    let observer = null;
    if (typeof MutationObserverCtor === 'function' && doc.body) {
      observer = new MutationObserverCtor(() => {
        if (!destroyed && !isModalOpen() && queued.length > 0) flushQueued();
      });
      observer.observe(doc.body, { attributes: true, attributeFilter: ['class', 'open'], subtree: true });
    }

    return {
      show(options = {}) {
        if (destroyed) return false;
        const id = options.id !== undefined && options.id !== null && options.id !== '' ? String(options.id) : null;
        if (id !== null && hasId(id)) return false;
        const spec = {
          id,
          title: options.title || '',
          message: options.message || '',
          tone: options.tone || 'info',
          actionLabel: options.actionLabel || '',
          onAction: options.onAction,
          duration: Number(options.duration) || 0
        };
        if (isModalOpen()) {
          queued.push(spec);
          return false;
        }
        return renderToast(spec);
      },
      dismiss(id) {
        const key = String(id);
        const queuedIndex = queued.findIndex(item => item.id === key);
        if (queuedIndex >= 0) queued.splice(queuedIndex, 1);
        const entry = active.find(item => item.id === key);
        if (entry) dismissEntry(entry, { manual: true });
      },
      flushQueued,
      destroy() {
        if (destroyed) return;
        destroyed = true;
        queued.length = 0;
        active.slice().forEach(entry => {
          entry.dismissed = true;
          clearTimer(entry);
          entry.el.remove();
        });
        active.length = 0;
        stack.removeEventListener('focusin', onStackFocusIn);
        doc.removeEventListener('close', onCloseCapture, true);
        observer?.disconnect();
        observer = null;
        if (popoverOpen && typeof stack.hidePopover === 'function') {
          try { stack.hidePopover(); } catch (_) {}
        }
        popoverOpen = false;
        stack.remove();
        politeLive.remove();
        assertiveLive.remove();
        priorFocus = null;
      }
    };
  }

  function stateLabel(state) {
    return ({
      queued: 'Queued',
      running: 'Running',
      waiting_retry: 'Waiting to retry'
    })[state] || state || '';
  }

  function createTaskDock(env) {
    const { doc } = resolveEnv(env);
    if (!doc) {
      return { render() {}, destroy() {} };
    }

    const dock = doc.createElement('aside');
    dock.className = 'np-task-dock';
    dock.setAttribute('aria-label', 'Background tasks');
    dock.hidden = true;

    const header = doc.createElement('div');
    header.className = 'np-task-dock-header';

    const countLabel = doc.createElement('strong');
    countLabel.className = 'np-task-dock-count';

    const toggleBtn = doc.createElement('button');
    toggleBtn.type = 'button';
    toggleBtn.className = 'np-task-dock-toggle';

    const list = doc.createElement('div');
    list.className = 'np-task-dock-list';

    header.append(countLabel, toggleBtn);
    dock.append(header, list);

    function assertMount() {
      const host = doc.body || doc.documentElement;
      if (host && !dock.parentNode) host.append(dock);
    }

    assertMount();

    let collapsed = false;
    let currentIdentity;
    let destroyed = false;

    function syncToastOffset() {
      const offset = dock.hidden ? '0px' : ((dock.offsetHeight || 128) + 12) + 'px';
      doc.documentElement?.style?.setProperty?.('--np-task-dock-offset', offset);
    }

    function syncCollapse() {
      list.hidden = collapsed;
      toggleBtn.setAttribute('aria-expanded', String(!collapsed));
      toggleBtn.textContent = collapsed ? 'Expand' : 'Collapse';
    }

    syncCollapse();
    syncToastOffset();

    toggleBtn.addEventListener('click', () => {
      collapsed = !collapsed;
      syncCollapse();
      syncToastOffset();
    });

    return {
      render(tasks, options = {}) {
        if (destroyed) return;
        assertMount();
        const nextIdentity = options.identity;
        if (currentIdentity !== undefined && nextIdentity !== currentIdentity) {
          list.replaceChildren();
          dock.hidden = true;
        }
        currentIdentity = nextIdentity;

        const activeTasks = (Array.isArray(tasks) ? tasks : []).filter(t => t && (t.state === 'queued' || t.state === 'running' || t.state === 'waiting_retry'));
        if (!activeTasks.length) {
          list.replaceChildren();
          dock.hidden = true;
          syncToastOffset();
          return;
        }

        countLabel.textContent = activeTasks.length === 1 ? '1 active task' : activeTasks.length + ' active tasks';
        list.replaceChildren();
        for (const task of activeTasks) {
          const row = doc.createElement('div');
          row.className = 'np-task-dock-row';
          row.dataset.npTaskDockId = String(task.id);

          const openBtn = doc.createElement('button');
          openBtn.type = 'button';
          openBtn.className = 'np-task-dock-open';
          openBtn.textContent = task.title || task.label || 'Background task';
          if (typeof options.onOpenTask === 'function') {
            openBtn.addEventListener('click', () => options.onOpenTask(task.id));
          }

          const meta = doc.createElement('div');
          meta.className = 'np-task-dock-meta';
          if (task.target) {
            const target = doc.createElement('span');
            target.className = 'np-task-dock-target';
            target.textContent = task.target;
            meta.append(target);
          }
          const stage = doc.createElement('span');
          stage.className = 'np-task-dock-stage';
          stage.textContent = task.stage || stateLabel(task.state);
          meta.append(stage);

          const progress = doc.createElement('progress');
          progress.className = 'np-task-dock-progress';
          progress.setAttribute('aria-label', (task.title || task.label || 'Background task') + ' progress');

          row.append(openBtn, meta, progress);
          list.append(row);
        }
        syncCollapse();
        dock.hidden = false;
        syncToastOffset();
      },
      destroy() {
        if (destroyed) return;
        destroyed = true;
        list.replaceChildren();
        dock.hidden = true;
        dock.remove();
        syncToastOffset();
      }
    };
  }

  let sharedToastManager = null;

  function getSharedToastManager(env) {
    if (sharedToastManager) return sharedToastManager;
    const manager = createToastManager(env);
    const baseDestroy = manager.destroy;
    sharedToastManager = {
      show: manager.show,
      dismiss: manager.dismiss,
      flushQueued: manager.flushQueued,
      destroy() {
        if (sharedToastManager === this) sharedToastManager = null;
        baseDestroy();
      }
    };
    return sharedToastManager;
  }

  function showSharedToast(optionsOrMessage, tone) {
    const manager = getSharedToastManager();
    if (!manager || typeof manager.show !== 'function') return false;
    if (typeof optionsOrMessage === 'string') {
      return manager.show({ message: optionsOrMessage, tone: tone || 'info' });
    }
    return manager.show(optionsOrMessage || {});
  }

  const api = { createToastManager, createTaskDock, getSharedToastManager, show: showSharedToast };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  if (typeof window !== 'undefined') window.NakpanelToasts = api;
})();
