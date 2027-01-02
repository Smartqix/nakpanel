/* Setup progress of a website, SSL status and the subdomain form. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var claim = kit.claim, each = kit.each, later = kit.later, lifetime = kit.lifetime, refusal = kit.refusal,
    setFormBusy = kit.setFormBusy, showFieldRefusal = kit.showFieldRefusal;

  function updateSubdomainGate(scope) {
    each("[data-np-create-subdomain-form]", scope || document, function (form) {
      if (form.dataset.npSubmitting === 'true') return;
      var input = form.querySelector('input[name="label"]');
      var label = input ? input.value.trim().toLowerCase().replace(/\.$/, "") : "";
      var parent = (form.dataset.npParentDomain || "").toLowerCase();
      var suffix = "." + parent;
      var fullName = label.endsWith(suffix);
      var shortName = fullName ? label.slice(0, -suffix.length) : label;
      var invalidName = label && (!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(shortName) || (label.includes(".") && !fullName));
      var preview = form.querySelector("[data-np-subdomain-preview]");
      if (preview) preview.textContent = invalidName ? "Name is not valid" : (shortName || "blog") + suffix;
      var max = parseInt(form.dataset.npMaxSubdomains || "-1", 10);
      var used = parseInt(form.dataset.npSubdomainsUsed || "0", 10);
      var overuse = form.dataset.npOverusePolicy === "normal" || form.dataset.npOverusePolicy === "notify";
      var blocked = !overuse && max >= 0 && used >= max;
      var message = form.querySelector("[data-np-subdomain-gate]");
      if (form.dataset.npPhpReady !== "true") {
        blocked = true;
        if (message) message.textContent = "The subscription default PHP version is unavailable on this server.";
      } else if (message) {
        message.textContent = blocked ? "This subscription has reached its subdomain limit." : "";
      }
      if (!blocked && invalidName) {
        blocked = true;
        if (message) message.textContent = "Enter 1–63 letters, numbers or hyphens, starting and ending with a letter or number.";
      }
      if (message) message.classList.toggle("np-notice-fail", blocked);
      var submit = form.querySelector("[data-np-create-submit]");
      if (submit) submit.disabled = blocked;
      form.dataset.npGateBlocked = blocked ? "true" : "false";
    });
  }

  function initTLSRefresh(root) {
    var panel = (root || document).querySelector('[data-np-tls-workspace]');
    if (!panel || panel.dataset.npTlsState !== 'pending' || !claim(panel, 'tls')) return;
    var signal = lifetime(panel);
    var statusURL = window.location.href;
    var attempts = 0;
    var submitting = false;
    // Progressive form handlers run first; only native navigation stops polling.
    document.addEventListener('submit', function (event) {
      if (!event.defaultPrevented && panel.contains(event.target) && event.target.method.toLowerCase() === 'post') submitting = true;
    }, {signal:signal});
    function busy() {
      return document.hidden || document.querySelector('dialog[open], [data-np-dirty-guard][data-np-dirty="true"]');
    }
    function current() {
      return !signal.aborted && !submitting && document.querySelector('[data-np-tls-workspace]') === panel && window.location.href === statusURL;
    }
    async function refresh() {
      if (!current()) return;
      if (++attempts > 60) {
        var feedback = panel.querySelector('[data-np-tls-feedback]');
        if (feedback) {
          feedback.hidden = false;
          feedback.textContent = 'Certificate request is still pending. Automatic status checks have stopped.';
        }
        return;
      }
      if (!busy()) {
        var controller = new AbortController();
        var cancelRequest = function () { controller.abort(); };
        signal.addEventListener('abort', cancelRequest, {once:true});
        var timeout = window.setTimeout(function () { controller.abort(); }, 10000);
        try {
          var response = await window.fetch(statusURL, {method: 'GET', credentials: 'same-origin', cache: 'no-store', headers: {Accept: 'text/html'}, signal: controller.signal});
          if (response.redirected || response.status === 401 || response.status === 403 || response.status === 404) return;
          if (!response.ok) throw new Error('TLS status is temporarily unavailable.');
          var page = new DOMParser().parseFromString(await response.text(), 'text/html');
          var next = page.querySelector('[data-np-tls-workspace]');
          if (!current() || !next || next.dataset.npTlsSiteId !== panel.dataset.npTlsSiteId) return;
          if (next.dataset.npTlsState !== 'pending' && !busy()) {
            window.location.replace(statusURL);
            return;
          }
        } catch (_) {
          if (!current()) return;
        } finally {
          window.clearTimeout(timeout);
          signal.removeEventListener('abort', cancelRequest);
        }
      }
      later(panel, refresh, 5000);
    }
    later(panel, refresh, 600);
  }

  function renderSiteSetupProgress(panel, data) {
	if (data.kind) panel.dataset.npSetupKind = data.kind;
    panel.dataset.npSetupState = data.state;
    panel.setAttribute('aria-busy', data.state === 'pending' ? 'true' : 'false');
    var message = panel.querySelector('[data-np-setup-message]');
    if (message) { message.textContent = data.message || 'Checking setup.'; message.setAttribute('role', data.state === 'failed' ? 'alert' : 'status'); }
    var domain = panel.querySelector('[data-np-setup-domain]');
    if (domain && data.domain) domain.textContent = data.domain;
    var spinner = panel.querySelector('[data-np-setup-spinner]');
    if (spinner) spinner.hidden = data.state !== 'pending';
    var background = panel.querySelector('[data-np-setup-background]');
    if (background) background.textContent = ['pending', 'timeout'].includes(data.state) ? 'Continue in background' : 'Close';
    var label = panel.dataset.npSetupKind === 'subdomain' ? 'Subdomain' : 'Website';
    var titles = {pending:label + ' setup',ready:label + ' ready',failed:'Setup needs attention',attention:'Setup needs attention',timeout:'Setup continues in background'};
    var title = panel.querySelector('[data-np-setup-title]');
    if (title) title.textContent = titles[data.state] || 'Subdomain setup';
    var dialog = panel.closest('dialog');
    var heading = dialog && dialog.querySelector('.np-dialog-head h2');
    if (heading) heading.textContent = titles[data.state] || 'Subdomain setup';
	var intro = dialog && dialog.querySelector('.np-dialog-head p');
	if (intro) intro.hidden = true;
    var check = panel.querySelector('[data-np-setup-check]');
    if (check) check.hidden = data.state === 'pending';
	var httpsRow = panel.querySelector('[data-np-setup-https]');
	if (httpsRow && typeof data.ssl_requested === 'boolean') httpsRow.hidden = !data.ssl_requested;
	var retry = panel.querySelector('[data-np-setup-retry]');
	if (retry) retry.hidden = !data.can_retry_ssl;
    var labels = {active:'Done', in_sync:'Done', failed:'Failed', external:'External DNS', missing:'Needs attention', not_requested:'Not requested', pending:'Waiting'};
    (data.steps || []).forEach(function (step) {
      if (['hosting','dns','tls','https'].indexOf(step.code) === -1) return;
      var control = panel.querySelector('[data-np-setup-step="' + step.code + '"]');
      if (control) { control.textContent = labels[step.state] || 'Waiting'; control.dataset.state = step.state; }
    });
  }

  var siteSetupRuns = new WeakMap();

  function trackSiteSetup(panel, data) {
    var previous = siteSetupRuns.get(panel);
    if (previous) previous();
    var siteID = Number(data.site_id), statusURL, base;
    try {
      statusURL = new URL(data.status_url, window.location.href);
      base = statusURL.pathname.slice(0, -'/setup/status'.length);
      if (!Number.isSafeInteger(siteID) || siteID <= 0 || statusURL.origin !== window.location.origin ||
          !/^\/(?:support\/customers\/[1-9][0-9]*\/)?sites\/[1-9][0-9]*\/setup\/status$/.test(statusURL.pathname) || !base.endsWith('/sites/' + siteID)) throw new Error('Invalid setup URL');
    } catch (_) {
      renderSiteSetupProgress(panel, {state:'failed', message:'Setup status is unavailable. Check Websites before trying again.'});
      return;
    }
    panel.dataset.npSetupSiteId = String(siteID);
	panel.dataset.npSetupKind = data.kind || panel.dataset.npSetupKind || 'website';
    panel.dataset.npSetupStatusUrl = statusURL.href;
    panel.dataset.npSetupRedirect = data.redirect || base + '?tab=overview&notice=subdomain-created';
    var token = String(Number(panel.dataset.npSetupRun || 0) + 1);
    panel.dataset.npSetupRun = token;
    var signal = lifetime(panel);
    var dialog = panel.closest('dialog'), cancelled = false, started = Date.now(), attempts = 0, pageURL = window.location.href, timer, requestController;
    function stop() {
      cancelled = true;
      window.clearTimeout(timer);
      if (requestController) requestController.abort();
      if (siteSetupRuns.get(panel) === stop) siteSetupRuns.delete(panel);
      if (dialog) dialog.removeEventListener('close', stop);
      signal.removeEventListener('abort', stop);
    }
    siteSetupRuns.set(panel, stop);
    signal.addEventListener('abort', stop, {once:true});
    if (dialog) dialog.addEventListener('close', stop, {once:true});
    var view = panel.querySelector('[data-np-setup-view]');
    if (view && !panel.hasAttribute('data-np-setup-page')) view.href = base + '?tab=overview';
    var check = panel.querySelector('[data-np-setup-check]');
    var nextTab = statusURL.searchParams.get('next');
    var nextQuery = nextTab ? '?next=' + encodeURIComponent(nextTab) : '';
    if (check) check.href = base + '/setup' + nextQuery;
    var retry = panel.querySelector('[data-np-setup-retry]');
    if (retry) retry.action = base + '/setup/retry-ssl' + nextQuery;
    renderSiteSetupProgress(panel, {state:'pending', message:'Setting up hosting and domain services. Setup continues in the background.'});
    function current() { return !signal.aborted && !cancelled && panel.isConnected !== false && panel.dataset.npSetupRun === token && window.location.href === pageURL && (!dialog || dialog.open); }
    async function poll() {
      try {
        if (!current()) return;
        if (Date.now() - started >= 300000 || ++attempts > 150) {
          renderSiteSetupProgress(panel, {state:'timeout', message:'Setup is taking longer than expected. It continues in the background. Check its status again when ready.'});
          return;
        }
        if (!document.hidden) {
          var controller = requestController = new AbortController();
          var cancelRequest = function () { controller.abort(); };
          signal.addEventListener('abort', cancelRequest, {once:true});
          var timeout = window.setTimeout(function () { controller.abort(); }, 10000);
          try {
            var response = await window.fetch(statusURL.href, {method:'GET', credentials:'same-origin', cache:'no-store', headers:{Accept:'application/json'}, signal:controller.signal});
            if (!current()) return;
            if (response.redirected || response.status === 401 || response.status === 403 || response.status === 404) {
              renderSiteSetupProgress(panel, {state:'attention',message:'Setup status is no longer accessible. Sign in or check Websites. Do not submit creation again.'});
              return;
            }
            if (!response.ok) throw new Error('Temporary status failure');
            var next = await response.json();
            if (!current()) return;
            if (!next.ok || Number(next.site_id) !== siteID || ['pending','ready','failed','attention'].indexOf(next.state) === -1) {
              renderSiteSetupProgress(panel, {state:'attention',message:'Setup status could not be confirmed. Check Websites before trying again.'});
              return;
            }
            renderSiteSetupProgress(panel, next);
            if (view && next.redirect) {
              var tool = new URL(next.redirect, window.location.href);
              if (tool.origin === window.location.origin && tool.pathname === base) view.href = tool.href;
            }
            if (next.state === 'ready') {
              var target = new URL(next.redirect || panel.dataset.npSetupRedirect, window.location.href);
              if (target.origin === window.location.origin && target.pathname === base && panel.dataset.npSetupHold !== 'true' && !document.querySelector('[data-np-dirty-guard][data-np-dirty="true"]')) {
                if (window.NakpanelUI && window.NakpanelUI.navigate) window.NakpanelUI.navigate(target.href);
                else window.location.assign(target.href);
              }
              return;
            }
            if (next.state !== 'pending') return;
          } catch (_) {
            if (!current()) return;
            renderSiteSetupProgress(panel, {state:'pending', message:'Setup is continuing. Reconnecting to check its status...'});
          } finally { window.clearTimeout(timeout);
            signal.removeEventListener('abort', cancelRequest); }
        }
        if (current()) timer = later(panel, poll, 2000);
      } finally {
        if (!current() || panel.dataset.npSetupState !== 'pending') stop();
      }
    }
    if (current()) timer = later(panel, poll, 400); else stop();
  }

  function initSiteSetupProgress(scope) {
    var panels = Array.prototype.slice.call((scope || document).querySelectorAll('[data-np-setup-tracker]'));
    if (scope && scope.matches && scope.matches('[data-np-setup-tracker]')) panels.unshift(scope);
    panels.forEach(function (panel) {
      if (!siteSetupRuns.has(panel) && panel.dataset.npSetupStatusUrl && panel.dataset.npSetupState === 'pending' && !panel.hasAttribute('data-np-setup-timed-out')) trackSiteSetup(panel, {site_id:panel.dataset.npSetupSiteId,status_url:panel.dataset.npSetupStatusUrl,redirect:panel.dataset.npSetupRedirect});
    });
  }

  function submitSubdomain(form) {
    var pageSignal = lifetime(form);
    if (form.dataset.npSubmitting === 'true') return;
    var confirmedRejection = false;
    form.dataset.npSubmitting = 'true';
    var submit = form.querySelector("[data-np-create-submit]");
    var gate = form.querySelector("[data-np-subdomain-gate]");
    var body = new URLSearchParams(new FormData(form));
    if (submit) submit.disabled = true;
    setFormBusy(form, true);
    return window.NakpanelUI.fetch(form.action, {
      method: "POST",
      body: body,
      headers: { "X-Nakpanel-SPA": "true" }
    }).then(function (response) {
      return response.text().then(function (body) {
        var data;
        try { data = JSON.parse(body); } catch (_) { data = null; }
        confirmedRejection = response.status === 401 || response.status === 403 || response.status === 404 || (response.status >= 400 && response.status < 500 && data && !data.ok);
        if (response.status === 401 || (response.redirected && response.url.indexOf("/login") !== -1)) throw new Error("Your session has expired. Sign in again and retry.");
        if (response.status === 404) throw new Error("This domain is no longer available to your account. Refresh the page.");
        if (!response.ok || !data || !data.ok) throw refusal(data, "Website setup could not start. Refresh the page and retry.");
        return data;
      });
    }).then(function (data) {
      if (form.isConnected === false || pageSignal.aborted) return;
      var dialog = form.closest('dialog');
      var panel = dialog && dialog.querySelector('[data-np-setup-tracker]');
      if (panel && data.status_url) {
        form.hidden = true;
        setFormBusy(form, false);
        if (submit) submit.disabled = true;
        panel.hidden = false;
        var heading = dialog.querySelector('.np-dialog-head h2');
        if (heading) heading.textContent = 'Website setup';
        trackSiteSetup(panel, data);
        var background = panel.querySelector('[data-np-setup-background]');
        if (background) background.focus({preventScroll:true});
        return;
      }
      if (gate) { gate.textContent = 'Creation was accepted, but setup status is unavailable. Check Websites before trying again.'; gate.classList.add('np-notice-fail'); }
      var existing = form.querySelector('[data-np-subdomain-check-existing]');
      if (existing) existing.hidden = false;
      setFormBusy(form, false);
      if (submit) submit.disabled = true;
    }).catch(function (error) {
      if (form.isConnected === false || pageSignal.aborted) return;
      if ([400,401,403,404,409,422,429].indexOf(error.status) !== -1) confirmedRejection = true;
      var uncertain = !confirmedRejection;
      if (gate) { gate.textContent = uncertain ? 'The creation result could not be confirmed. Check Websites before trying again; setup may already be running.' : showFieldRefusal(form, error) ? 'Correct the highlighted field to continue.' : error.message; gate.classList.add("np-notice-fail"); }
      var existing = form.querySelector('[data-np-subdomain-check-existing]');
      if (existing) existing.hidden = !uncertain;
      setFormBusy(form, false);
      if (submit) submit.disabled = uncertain;
      form.dataset.npSubmitting = uncertain ? "true" : "false";
    });
  }

  function trackPanel(panel) {
    trackSiteSetup(panel, {site_id: panel.dataset.npSetupSiteId, status_url: panel.dataset.npSetupStatusUrl, redirect: panel.dataset.npSetupRedirect, kind: panel.dataset.npSetupKind});
  }

  function retrySSL(form) {
    if (form.dataset.npSubmitting === "true") return;
    form.dataset.npSubmitting = "true";
    setFormBusy(form, true);
    var panel = form.closest("[data-np-setup-tracker]");
    fetch(form.action, {method: "POST", body: new URLSearchParams(new FormData(form)), headers: {"X-Nakpanel-SPA": "true"}}).then(function (response) {
      return response.json();
    }).then(function (data) {
      if (!data.ok) throw new Error(data.error || "SSL retry could not start.");
      trackSiteSetup(panel, data);
    }).catch(function (error) {
      renderSiteSetupProgress(panel, {state: "attention", message: error.message || "Check SSL status before retrying.", can_retry_ssl: false});
    }).finally(function () {
      setFormBusy(form, false);
      form.dataset.npSubmitting = "false";
    });
  }

  document.addEventListener("click", function (event) {
    var review = event.target.closest("[data-np-domain-ssl-review][data-np-dialog-open]");
    if (review) {
      var dialog = document.getElementById(review.getAttribute("data-np-dialog-open"));
      var dialogPanel = dialog && dialog.open && dialog.querySelector("[data-np-setup-tracker]");
      if (dialogPanel) trackPanel(dialogPanel);
    }
    var background = event.target.closest("[data-np-setup-background]");
    if (background) kit.closeDialog(background.closest("dialog"));
    var saved = event.target.closest("[data-np-setup-credentials-saved]");
    if (saved) {
      var result = saved.closest("[data-np-v2-live-result]");
      var panel = result && result.querySelector("[data-np-setup-tracker]");
      if (panel) {
        panel.dataset.npSetupHold = "false";
        saved.hidden = true;
        trackPanel(panel);
      }
    }
    var check = event.target.closest("[data-np-setup-check]");
    if (check) {
      event.preventDefault();
      trackPanel(check.closest("[data-np-setup-tracker]"));
    }
  });

  document.addEventListener("input", function (event) {
    var form = event.target.closest("[data-np-create-subdomain-form]");
    if (form) updateSubdomainGate(form.closest("dialog") || document);
  });

  document.addEventListener("submit", function (event) {
    var retry = event.target.closest("[data-np-setup-retry]");
    if (retry) {
      event.preventDefault();
      retrySSL(retry);
      return;
    }
    var form = event.target.closest("[data-np-create-subdomain-form]");
    if (!form) return;
    event.preventDefault();
    updateSubdomainGate(form.closest("dialog") || document);
    if (form.dataset.npGateBlocked !== "true") submitSubdomain(form);
  });

  kit.onDialog("prepare", updateSubdomainGate);
  kit.onDialog("open", initSiteSetupProgress);

  // A list can link straight to the subdomain form of a website.
  function openRequestedSubdomain(root) {
    if (new URLSearchParams(window.location.search).get("add") !== "subdomain") return;
    var dialog = root.querySelector(".np-subdomain-dialog");
    if (!dialog) return;
    kit.openDialog(dialog.id, null);
    var address = new URL(window.location.href);
    address.searchParams.delete("add");
    window.history.replaceState(window.history.state, "", address.pathname + address.search + address.hash);
  }

  ui.siteSetup = {track: trackSiteSetup};
  kit.start(function (root) {
    updateSubdomainGate(root);
    openRequestedSubdomain(root);
    initTLSRefresh(root);
    initSiteSetupProgress(root);
  });
})();
