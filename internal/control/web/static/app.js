/* What every page needs: forms, dialogs, menus, theme and passwords. Each area
   of the panel has its own script, which its pages load (see page_scripts.templ). */
(function () {
  "use strict";
  var ui = window.NakpanelUI, fetch = ui.fetch, lifecycle = ui.lifecycle;

  document.documentElement.classList.add("nakpanel-js");
  var confirmationResolver = null;
  function each(selector, scope, callback) {
    Array.prototype.forEach.call((scope || document).querySelectorAll(selector), callback);
  }

  var initialized = new WeakMap();
  function claim(element, key) {
    if (!element) return false;
    var keys = initialized.get(element);
    if (!keys) { keys = new Set(); initialized.set(element, keys); }
    if (keys.has(key)) return false;
    keys.add(key); return true;
  }
  function mountEach(selector, root, callback) {
    var elements = Array.prototype.slice.call((root || document).querySelectorAll(selector));
    if (root && root.matches && root.matches(selector)) elements.unshift(root);
    elements.forEach(function (element) { if (claim(element, selector)) callback(element); });
  }
  function lifetime(element) {
    // Shell dialogs survive a content swap; work started in them belongs to the
    // currently mounted page and must stop when that page is left.
    var dialog = element.closest && element.closest('dialog');
    var root = dialog && !dialog.closest('#main-content') ? document.querySelector('#main-content') : element;
    return lifecycle.signal(root || element);
  }
  function later(element, callback, delay) {
    if (element.isConnected === false) return;
    var signal = lifetime(element);
    if (signal.aborted) return;
    var timer = window.setTimeout(function () {
      signal.removeEventListener('abort', cancel);
      if (!signal.aborted) return callback();
    }, delay);
    function cancel() { window.clearTimeout(timer); }
    signal.addEventListener('abort', cancel, {once:true});
    return timer;
  }
  function refreshPage() {
    if (window.NakpanelUI.refresh) return window.NakpanelUI.refresh();
    window.location.reload();
  }

  function csrfToken() {
    var meta = document.querySelector('meta[name="nakpanel-csrf"]');
    return meta ? meta.content : "";
  }

  function prepareForms(root) {
    var token = csrfToken();
    if (!token) return;
    mountEach('form[method="post"], form[method="POST"]', root, function (form) {
      if (form.querySelector('input[name="csrf_token"]')) return;
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = "csrf_token";
      input.value = token;
      form.appendChild(input);
    });
  }

  var dirtySnapshots = new WeakMap();

  function readDirtyControlValue(control) {
    if (!control) return "";
    var type = String(control.type || "").toLowerCase();
    if (type === "checkbox" || type === "radio") return control.checked ? "1" : "0";
    if (control.multiple && control.options) {
      return Array.prototype.map.call(control.options, function (opt) { return opt.selected ? "1" : "0"; }).join(",");
    }
    return String(control.value == null ? "" : control.value);
  }

  function snapshotDirtyForm(form) {
    if (!form || !form.elements) return null;
    var entries = [];
    Array.prototype.forEach.call(form.elements, function (control) {
      if (!control) return;
      var type = String(control.type || "").toLowerCase();
      if (type === "hidden" || type === "submit" || type === "button" || type === "reset" || type === "image") return;
      entries.push([control, readDirtyControlValue(control)]);
    });
    dirtySnapshots.set(form, entries);
    return entries;
  }

  function setFormDirtyState(form, dirty) {
    if (!form) return;
    if (form.dataset) form.dataset.npDirty = dirty ? "true" : "false";
    var submits = form.querySelectorAll ? form.querySelectorAll("[data-np-dirty-submit]") : (form.querySelector && form.querySelector("[data-np-dirty-submit]") ? [form.querySelector("[data-np-dirty-submit]")] : []);
    Array.prototype.forEach.call(submits, function (submit) {
      if (submit) submit.disabled = !dirty;
    });
    var bar = form.querySelector ? form.querySelector("[data-np-dirty-bar]") : null;
    if (bar) {
      bar.hidden = !dirty;
      if (bar.classList) bar.classList.toggle("is-visible", Boolean(dirty));
    }
  }

  function initializeDirtyForms(root) {
    mountEach('[data-np-dirty-guard]', root, function (form) {
      if (form.hasAttribute("data-np-editor-form")) return;
      snapshotDirtyForm(form);
      setFormDirtyState(form, false);
      form.addEventListener("invalid", function (event) {
        var disclosure = event.target && event.target.closest ? event.target.closest(".np-php-advanced") : null;
        if (disclosure) disclosure.open = true;
      }, true);
      function markDirty() {
        var entries = dirtySnapshots.get(form);
        var isDirty = true;
        if (entries && entries.length) {
          isDirty = entries.some(function (entry) {
            return readDirtyControlValue(entry[0]) !== entry[1];
          });
        }
        setFormDirtyState(form, isDirty);
      }
      form.addEventListener("input", markDirty);
      form.addEventListener("change", markDirty);
    });
  }

  function initializeTabs(root) {
    mountEach(".np-tabs", root, function (nav) {
      var active = nav.querySelector('[aria-current="page"]');
      if (!active || nav.scrollWidth <= nav.clientWidth) return;
      var tab = active.getBoundingClientRect();
      var bounds = nav.getBoundingClientRect();
      if (tab.left < bounds.left || tab.right > bounds.right) {
        nav.scrollLeft += tab.left - bounds.left - (nav.clientWidth - tab.width) / 2;
      }
    });
  }

  function askConfirmation(message, trigger, returnFocus) {
    var dialog = document.getElementById("np-confirmation-dialog");
    if (!dialog || !dialog.showModal) return Promise.resolve(false);
    var copy = dialog.querySelector("[data-np-confirmation-copy]");
    if (copy) copy.textContent = message || "Continue with this action?";
    var label = trigger && trigger.textContent.trim();
    if (!label || label.length > 48) label = "Continue";
    var title = dialog.querySelector("#np-confirmation-title");
    if (title) title.textContent = label === "Continue" ? "Confirm action" : label + "?";
    var accept = dialog.querySelector("[data-np-confirmation-accept]");
    if (accept) {
      accept.textContent = label;
      accept.className = /delete|remove|restore|restart|reset|flush|revoke|purge|shutdown|reboot|suspend|overwrite|replace|rotate|disable/i.test(message || "") ? "np-btn np-btn-danger" : "np-btn np-btn-primary";
    }
    if (confirmationResolver) confirmationResolver(false);
    return new Promise(function (resolve) {
      confirmationResolver = resolve;
      openDialog(dialog.id, returnFocus || trigger);
    });
  }

  function resolveConfirmation(confirmed) {
    var resolve = confirmationResolver;
    confirmationResolver = null;
    if (resolve) resolve(confirmed);
    closeDialog(document.getElementById("np-confirmation-dialog"));
  }
  function isMenuOpen() {
    var cl = document.body && document.body.classList;
    return Boolean(cl && typeof cl.contains === "function" && cl.contains("np-sidebar-open"));
  }

  function setMenu(open, restoreFocus) {
    var body = document.body;
    var wasOpen = isMenuOpen();
    if (body && body.classList && typeof body.classList.toggle === "function") body.classList.toggle("np-sidebar-open", Boolean(open));
    var toggle = document.querySelector && document.querySelector("[data-np-menu]");
    if (toggle && toggle.setAttribute) toggle.setAttribute("aria-expanded", open ? "true" : "false");
    var scrim = document.querySelector && (document.querySelector(".np-mobile-scrim") || document.querySelector("[data-np-menu-close]"));
    if (scrim) scrim.hidden = !open;
    var routedMain = document.querySelector && document.querySelector(".np-routed-main");
    if (routedMain) routedMain.inert = Boolean(open);
    if (open) {
      var closeBtn = document.querySelector && (document.querySelector(".np-mobile-close") || document.querySelector(".np-routed-side .np-routed-nav-item"));
      if (closeBtn && typeof closeBtn.focus === "function") closeBtn.focus();
    } else if (wasOpen && restoreFocus !== false && toggle && typeof toggle.focus === "function") {
      toggle.focus();
    }
  }

  function securePassword(length) {
    var groups = ["ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!@#$%*-_+"];
    var alphabet = groups.join("");
    var bytes = new Uint32Array(length);
    window.crypto.getRandomValues(bytes);
    var password = groups.map(function (group, index) { return group[bytes[index] % group.length]; });
    for (var i = groups.length; i < length; i += 1) password.push(alphabet[bytes[i] % alphabet.length]);
    for (var j = password.length - 1; j > 0; j -= 1) {
      var swap = bytes[j] % (j + 1);
      var value = password[j];
      password[j] = password[swap];
      password[swap] = value;
    }
    return password.join("");
  }

  function passwordInput(trigger) {
    var field = trigger && trigger.closest(".np-password-field");
    return field && field.querySelector("[data-np-generated-password]");
  }

  function setFormBusy(form, busy) {
    if (window.NakpanelUI) { window.NakpanelUI.setBusy(form,busy); return; }
    each('button[type="submit"], input[type="submit"]', form, function (control) {
      control.disabled = busy;
    });
    form.setAttribute("aria-busy", busy ? "true" : "false");
  }

  function showPassword(input, button, visible) {
    if (input) input.type = visible ? "text" : "password";
    if (!button || typeof button.setAttribute !== "function") return;
    button.setAttribute("aria-pressed", visible ? "true" : "false");
    button.setAttribute("title", visible ? "Hide password" : "Show password");
    button.setAttribute("aria-label", visible ? "Hide password" : "Show password");
  }

  function resetPasswordToggle(scope) {
    if (scope) each("[data-np-toggle-password]", scope, function (button) { showPassword(null, button, false); });
  }

  function clearSensitiveInputs(form) {
    if (!form || !form.querySelectorAll) return;
    each('input[type="password"], input[data-np-generated-password], input[data-np-sensitive], input[name="password"]', form, function (input) {
      input.value = "";
      if ("type" in input) input.type = "password";
    });
    resetPasswordToggle(form);
  }

  function updateCustomerLogin(toggle) {
    var wrap = toggle.form.querySelector("[data-np-customer-password]");
    var password = wrap.querySelector('input[name="password"]');
    wrap.hidden = password.disabled = !toggle.checked;
    password.required = toggle.checked;
    if (!toggle.checked) clearSensitiveInputs(wrap);
  }

  function replaceTableWithMessage(target, columns, message) {
    if (!target) return;
    target.replaceChildren();
    var row = document.createElement("tr");
    var cell = document.createElement("td");
    cell.colSpan = columns;
    cell.textContent = message;
    row.appendChild(cell);
    target.appendChild(row);
  }

  // A refusal may name the field to correct; the message then belongs beside it.
  function refusal(payload, fallback) {
    var error = new Error((payload && (payload.error || payload.message)) || fallback);
    if (payload && payload.field) error.failure = {field: payload.field, message: error.message};
    return error;
  }

  function showFieldRefusal(form, error) {
    var forms = window.NakpanelUI && window.NakpanelUI.forms;
    return !!(error.failure && forms && forms.showField(form, error.failure));
  }

  function updateUnlimited(input) {
    var field = input && input.closest(".np-limit-field");
    var number = field && field.querySelector('input[type="number"]');
    if (!number) return;
    number.disabled = input.checked;
    number.setAttribute("aria-disabled", input.checked ? "true" : "false");
    var unit = field.querySelector("select");
    if (unit) unit.disabled = input.checked;
  }

  function showToastNotice(message, tone) {
    var api = window.NakpanelToasts;
    if (!api || !message) return;
    if (typeof api.show === "function") {
      api.show(message, tone || "info");
      return;
    }
    if (typeof api.getSharedToastManager === "function") {
      var manager = api.getSharedToastManager();
      if (manager && typeof manager.show === "function") {
        manager.show({ message: message, tone: tone || "info" });
      }
    }
  }

  function syncShellToggles(root) {
    var scope = root || document;
    var docEl = document.documentElement;
    var ds = docEl && docEl.dataset;
    var collapsed = Boolean(ds && ds.npSidebarCollapsed === "true");
    var theme = (ds && ds.npTheme === "dark") ? "dark" : "light";
    if (scope.querySelectorAll) {
      each("[data-np-sidebar-toggle]", scope, function (btn) {
        var sideLabel = collapsed ? "Expand sidebar" : "Collapse sidebar";
        btn.setAttribute("aria-expanded", collapsed ? "false" : "true");
        btn.setAttribute("aria-pressed", collapsed ? "true" : "false");
        btn.dataset.npSidebarCollapsed = collapsed ? "true" : "false";
        btn.setAttribute("aria-label", sideLabel);
        btn.setAttribute("title", sideLabel);
        btn.setAttribute("data-np-tooltip", sideLabel + " ([)");
      });
      each("[data-np-theme-toggle]", scope, function (btn) {
        btn.setAttribute("aria-pressed", theme === "dark" ? "true" : "false");
        btn.dataset.npThemeState = theme;
        var label = btn.querySelector && btn.querySelector("[data-np-theme-label]");
        if (label) label.textContent = theme === "dark" ? "Light mode" : "Dark mode";
        btn.setAttribute("title", theme === "dark" ? "Switch to light theme" : "Switch to dark theme");
        btn.setAttribute("aria-label", theme === "dark" ? "Switch to light theme" : "Switch to dark theme");
      });
    }
  }

  function toggleSidebar() {
    var docEl = document.documentElement;
    if (!docEl || !docEl.dataset) return;
    var next = docEl.dataset.npSidebarCollapsed !== "true";
    docEl.dataset.npSidebarCollapsed = next ? "true" : "false";
    try {
      if (window.localStorage) window.localStorage.setItem("np-sidebar-collapsed", next ? "true" : "false");
    } catch (_) {}
    syncShellToggles(document);
  }

  function applyTheme(stored) {
    var docEl = document.documentElement;
    if (!docEl || !docEl.dataset) return;
    var mode = stored || "system";
    var prefersDark = mode === "system" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-color-scheme: dark)").matches;
    docEl.dataset.npTheme = (mode === "dark" || prefersDark) ? "dark" : "light";
    var schemeMeta = document.querySelector && document.querySelector('meta[name="color-scheme"]');
    if (schemeMeta) {
      schemeMeta.content = (mode === "dark" || mode === "light") ? mode : "light dark";
    }
    syncShellToggles(document);
  }

  function toggleTheme() {
    var docEl = document.documentElement;
    if (!docEl || !docEl.dataset) return;
    var next = docEl.dataset.npTheme === "dark" ? "light" : "dark";
    try {
      if (window.localStorage) window.localStorage.setItem("np-theme", next);
    } catch (_) {}
    applyTheme(next);
  }
  if (typeof window.matchMedia === "function") {
    var colorQuery = window.matchMedia("(prefers-color-scheme: dark)");
    var onMediaChange = function () {
      try {
        var stored = window.localStorage && window.localStorage.getItem("np-theme");
        if (!stored || stored === "system") applyTheme("system");
      } catch (_) {
        applyTheme("system");
      }
    };
    if (typeof colorQuery.addEventListener === "function") colorQuery.addEventListener("change", onMediaChange);
    else if (typeof colorQuery.addListener === "function") colorQuery.addListener(onMediaChange);

    var desktopQuery = window.matchMedia("(min-width: 761px)");
    var onDesktopCross = function (event) {
      if (event && event.matches && isMenuOpen()) setMenu(false, false);
    };
    if (desktopQuery) {
      if (typeof desktopQuery.addEventListener === "function") desktopQuery.addEventListener("change", onDesktopCross);
      else if (typeof desktopQuery.addListener === "function") desktopQuery.addListener(onDesktopCross);
    }
  }

  if (typeof window.addEventListener === "function") {
    window.addEventListener("storage", function (event) {
      if (!event) return;
      if (event.key === "np-theme") {
        applyTheme(event.newValue || "system");
      } else if (event.key === "np-sidebar-collapsed") {
        var docEl = document.documentElement;
        if (docEl && docEl.dataset) {
          docEl.dataset.npSidebarCollapsed = event.newValue === "true" ? "true" : "false";
          syncShellToggles(document);
        }
      }
    });
  }

  function submitInlineToggle(inlineForm, checkbox, prevChecked) {
    if (!inlineForm || !checkbox || inlineForm.dataset.npInlineBusy === "true") return;
    var statusEl = inlineForm.querySelector("[data-np-inline-status]");
    var body = new URLSearchParams(new FormData(inlineForm));
    inlineForm.dataset.npInlineBusy = "true";
    checkbox.disabled = true;
    if (checkbox.classList) checkbox.classList.add("is-busy");
    if (inlineForm.classList) inlineForm.classList.add("is-busy");
    if (statusEl) { statusEl.textContent = "Saving…"; statusEl.classList.remove("is-error"); statusEl.hidden = false; }

    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    fetchFn(inlineForm.action, {
      method: "POST",
      body: body,
      credentials: "same-origin",
      headers: {
        Accept: "application/json",
        "X-Nakpanel-SPA": "true",
        "X-Nakpanel-CSRF": csrfToken()
      },
      signal: lifetime(inlineForm)
    })
      .then(function (response) { return response.json(); })
      .then(function (payload) {
        if (!payload || payload.ok === false) throw new Error((payload && payload.error) || "Could not save setting.");
        if (statusEl) {
          statusEl.textContent = "Saved";
          statusEl.classList.remove("is-error");
          statusEl.hidden = false;
        }
        if (checkbox.name === "tls_auto_renew") {
          var tlsScope = (inlineForm.closest && inlineForm.closest("[data-np-tls-workspace]")) || document;
          var factValue = tlsScope && tlsScope.querySelector ? tlsScope.querySelector("[data-np-tls-auto-renew-value]") : null;
          if (!factValue && document.querySelector) factValue = document.querySelector("[data-np-tls-auto-renew-value]");
          if (factValue) {
            var enabled = payload.tls_auto_renew !== undefined ? Boolean(payload.tls_auto_renew) : Boolean(checkbox.checked);
            factValue.textContent = enabled ? "Yes" : "No";
          }
        }
        showToastNotice(payload.notice || "Saved", "success");
      })
      .catch(function (error) {
        if (error && error.name === "AbortError") return;
        checkbox.checked = prevChecked;
        if (statusEl) {
          statusEl.textContent = (error && error.message) || "Could not save setting.";
          statusEl.classList.add("is-error");
          statusEl.hidden = false;
        }
        showToastNotice((error && error.message) || "Could not save setting.", "error");
      })
      .finally(function () {
        delete inlineForm.dataset.npInlineBusy;
        checkbox.disabled = false;
        if (checkbox.classList) checkbox.classList.remove("is-busy");
        if (inlineForm.classList) inlineForm.classList.remove("is-busy");
      });
  }

  // --- dialogs ----------------------------------------------------------------

  // Area scripts take part in a dialog's life: "reset" runs before its fields are
  // filled in, "prepare" before it shows, "open" once it shows, "close" after.
  var dialogSteps = {reset: [], prepare: [], open: [], close: []};
  var dialogGuards = [];
  function runDialogStep(step, dialog, trigger) {
    dialogSteps[step].forEach(function (fn) { fn(dialog, trigger); });
  }

  var dialogs = ui.dialogs = ui.createDialogController ? ui.createDialogController({document: document, onClose: function (dialog) {
    if (dialog.id === "np-confirmation-dialog" && confirmationResolver) {
      var resolve = confirmationResolver;
      confirmationResolver = null;
      resolve(false);
    }
    runDialogStep("close", dialog);
    // Clear values after feature-specific resets, including revealed passwords
    // and local files selected for certificate or archive uploads.
    clearSensitiveInputs(dialog);
    each('input[type="file"]', dialog, function (input) { input.value = ""; });
  }}) : { open: function () { return false; }, close: function () {}, mount: function () {}, unmount: function () {}, prepare: function () {}, prefill: function () {}, top: function () { return null; } };

  function openDialog(id, trigger) {
    var dialog = document.getElementById(id);
    if (!dialog || !dialog.showModal) return false;
    if (id === "issue-certificate" || id === "website-backup-create") {
      var form = dialog.querySelector("form");
      form.reset();
      if (id === "website-backup-create") form.elements.subscription_id.value = "";
    }
    runDialogStep("reset", dialog, trigger);
    dialogs.prefill(dialog, trigger);
    if (trigger && trigger.dataset && trigger.dataset.npSubscriptionId) {
      var subscription = dialog.querySelector('select[name="subscription_id"]');
      if (subscription) subscription.value = trigger.dataset.npSubscriptionId;
    }
    if (id === "customer-dialog") each("[data-np-customer-login]", dialog, updateCustomerLogin);
    runDialogStep("prepare", dialog, trigger);
    dialogs.open(dialog, trigger);
    runDialogStep("open", dialog, trigger);
    return true;
  }

  // A guard returns true to let the dialog close, or a promise when it asks first.
  function closeDialog(dialog) {
    if (!dialog) return;
    for (var i = 0; i < dialogGuards.length; i += 1) {
      var allowed = dialogGuards[i](dialog);
      if (allowed !== true) {
        allowed.then(function (confirmed) { if (confirmed) dialogs.close(dialog); });
        return;
      }
    }
    dialogs.close(dialog);
  }

  // The control that opened the menu an action sits in; focus returns there.
  function menuTrigger(target) {
    var menu = target.closest(".np-file-menu, .np-settings-service-menu");
    return menu && (menu.matches("details") ? menu.querySelector("summary") : menu.previousElementSibling);
  }

  function showRefusal(form, error) {
    var payload = error.payload || {};
    ui.forms.showError(form, {message: payload.error || payload.message || error.message, field: payload.field});
    form.dataset.npDirty = "true";
  }

  async function submitDialogForm(form, submitter) {
    if (form.getAttribute("aria-busy") === "true") return;
    var signal = lifetime(form);
    ui.forms.clearErrors(form);
    var body = new FormData(form);
    if (submitter && submitter.name) body.append(submitter.name, submitter.value);
    if (form.enctype !== "multipart/form-data") body = new URLSearchParams(body);
    ui.setBusy(form, true);
    try {
      var response = await fetch(form.action, {method: "POST", body: body, allowPageResponse: true,
        headers: {Accept: "application/json", "X-Nakpanel-SPA": "true"}});
      if (form.isConnected === false || signal.aborted) return;
      form.dataset.npDirty = "false";
      if (response.redirected && response.url) window.location.assign(response.url);
      else refreshPage();
    } catch (error) {
      if (form.isConnected === false || signal.aborted) return;
      showRefusal(form, error);
    } finally {
      ui.setBusy(form, false);
    }
  }

  // --- events -----------------------------------------------------------------

  function copyText(text, done, failed) {
    if (!text || !navigator.clipboard) { failed(); return; }
    navigator.clipboard.writeText(text).then(done, failed);
  }

  function resetDirtyForm(form) {
    if (typeof form.reset === "function") form.reset();
    Array.prototype.forEach.call(form.elements || [], function (control) {
      if (/^(hidden|submit|button|reset|image)$/i.test(control.type || "") || typeof control.dispatchEvent !== "function") return;
      control.dispatchEvent(new Event("change", {bubbles: true}));
    });
    setFormDirtyState(form, false);
  }

  document.addEventListener("click", function (event) {
    var target = event.target;
    if (!target || !target.closest) return;
    if (target.closest("[data-np-sidebar-toggle]")) { event.preventDefault(); toggleSidebar(); return; }
    if (target.closest("[data-np-theme-toggle]")) { event.preventDefault(); toggleTheme(); return; }
    var opener = target.closest("[data-np-dialog-open]");
    if (opener && !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0) && openDialog(opener.getAttribute("data-np-dialog-open"), opener)) event.preventDefault();
    var closer = target.closest("[data-np-dialog-close]");
    if (closer) closeDialog(closer.closest("dialog"));
    if (target.closest("[data-np-menu]")) setMenu(true);
    var menuClose = target.closest("[data-np-menu-close]");
    if (menuClose) setMenu(false, !(menuClose.matches && menuClose.matches("[data-np-palette-open]")));
    if (isMenuOpen() && target.closest(".np-routed-side a[href]")) setMenu(false, false);
    if (target.matches && target.matches("dialog[open]")) closeDialog(target);
    var popover = target.closest(".np-file-menu");
    if (popover && target.closest("a, button")) popover.hidePopover();
    var confirmButton = target.closest("[data-np-confirm]");
    if (confirmButton && confirmButton.dataset.npConfirmBypass !== "true") {
      event.preventDefault();
      askConfirmation(confirmButton.getAttribute("data-np-confirm"), confirmButton, menuTrigger(target)).then(function (confirmed) {
        if (!confirmed) return;
        confirmButton.dataset.npConfirmBypass = "true";
        confirmButton.click();
        delete confirmButton.dataset.npConfirmBypass;
      });
    }
    if (target.closest("[data-np-confirmation-accept]")) { event.preventDefault(); resolveConfirmation(true); }
    if (target.closest("[data-np-confirmation-cancel]")) { event.preventDefault(); resolveConfirmation(false); }
    var reset = target.closest("[data-np-dirty-reset]");
    var resetForm = reset && (reset.closest("[data-np-dirty-guard]") || reset.form);
    if (resetForm) { event.preventDefault(); resetDirtyForm(resetForm); }

    var generator = target.closest("[data-np-generate-password]");
    var generated = generator && passwordInput(generator);
    if (generated && window.crypto && window.crypto.getRandomValues) {
      generated.value = securePassword(24);
      showPassword(generated, generator.closest(".np-password-field").querySelector("[data-np-toggle-password]"), true);
      generated.dispatchEvent(new Event("input", {bubbles: true}));
    }
    var toggle = target.closest("[data-np-toggle-password]");
    var toggled = toggle && passwordInput(toggle);
    if (toggled) showPassword(toggled, toggle, toggled.type === "password");
    var copier = target.closest("[data-np-copy-password]");
    var copied = copier && passwordInput(copier);
    if (copied) {
      copyText(copied.value, function () {
        copier.setAttribute("title", "Copied");
        later(copier, function () { copier.setAttribute("title", "Copy password"); }, 1500);
      }, function () {});
    }
    var socket = target.closest("[data-np-copy-socket]");
    if (socket) {
      var said = function (text) {
        socket.textContent = text;
        later(socket, function () { socket.textContent = "Copy socket"; }, 3000);
      };
      copyText(socket.parentElement.querySelector("[data-np-socket]").textContent, function () { said("Copied"); }, function () { said("Select the path to copy"); });
    }
    var secret = target.closest("[data-np-copy-secret]");
    if (secret) copyText(secret.closest("[data-np-secret-panel]").querySelector("pre").textContent, function () { secret.textContent = "Copied"; }, function () { secret.textContent = "Select the secret to copy"; });
  });

  document.addEventListener("change", function (event) {
    var target = event.target;
    if (!target || !target.matches) return;
    if (target.matches("[data-np-backup-target]")) {
      target.form.elements.subscription_id.value = target.selectedOptions[0].dataset.subscriptionId || "";
    }
    if (target.matches("[data-np-subscription-nav]") && target.value) {
      if (ui.navigate) ui.navigate(target.value);
      else window.location.assign(target.value);
    }
    if (target.matches("[data-np-unlimited]")) updateUnlimited(target);
    if (target.matches("[data-np-customer-login]")) updateCustomerLogin(target);
    var inlineForm = target.matches('input[type="checkbox"]') && target.closest("form[data-np-inline-toggle]");
    if (inlineForm) submitInlineToggle(inlineForm, target, !target.checked);
  });

  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || !form.closest) return;
    var inlineForm = form.closest("form[data-np-inline-toggle]");
    if (inlineForm) {
      event.preventDefault();
      var checkbox = inlineForm.querySelector('input[type="checkbox"]');
      if (checkbox) submitInlineToggle(inlineForm, checkbox, checkbox.checked);
      return;
    }
    prepareForms(document);
    var dialogForm = form.closest('dialog form[method="post"]');
    if (!event.defaultPrevented && dialogForm &&
        !dialogForm.matches('[data-np-backup-create-form],[data-np-backup-remove-form]') &&
        /^(\/sites\/\d+\/(dns-records|dns-template\/reset|certificates\/custom)|\/backups|\/restores)$/.test(new URL(dialogForm.action, window.location.href).pathname)) {
      event.preventDefault();
      submitDialogForm(dialogForm, event.submitter);
    }
  });

  // Run after document delegates and the navigation controller claim submits.
  window.addEventListener("submit", function (event) {
    if (event.defaultPrevented) return;
    var form = event.target && event.target.closest && event.target.closest("[data-np-dirty-guard]");
    if (!form || form.hasAttribute("data-np-editor-form")) return;
    setFormDirtyState(form, false);
    each("[data-np-dirty-submit]", form, function (submit) { submit.disabled = false; });
  });

  window.addEventListener("beforeunload", function (event) {
    if (!document.querySelector('[data-np-dirty-guard][data-np-dirty="true"]')) return;
    event.preventDefault();
    event.returnValue = "";
  });

  function typing(target) {
    return target && (/^(input|textarea|select)$/i.test(target.tagName || "") || target.isContentEditable);
  }

  document.addEventListener("keydown", function (event) {
    var dialog = dialogs.top();
    if (event.key === "Tab" && (dialog || isMenuOpen())) {
      var scope = dialog || document.querySelector("[data-np-sidebar]");
      if (!scope) return;
      var focusable = dialogs.focusable(scope);
      if (!focusable.length) return;
      var first = focusable[0], last = focusable[focusable.length - 1];
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
      return;
    }
    if (event.key === "[" && !event.metaKey && !event.ctrlKey && !event.altKey) {
      if (dialog || typing(event.target) || document.querySelector("dialog[open]")) return;
      if (typeof window.matchMedia === "function" && window.matchMedia("(max-width: 760px)").matches) return;
      if (!document.querySelector("[data-np-sidebar-toggle]")) return;
      event.preventDefault();
      toggleSidebar();
      return;
    }
    if (event.key !== "Escape") return;
    if (dialog) { event.preventDefault(); closeDialog(dialog); return; }
    if (!document.querySelector("dialog[open]")) setMenu(false);
  });

  // --- page start -------------------------------------------------------------

  // The sidebar, Tools & Settings and the plan editor link to sections by address. Some of
  // the content above such a section arrives later and would push it away.
  function followSectionLink(section) {
    var hash = window.location.hash;
    if (!/^#(home-attention|rotation|firewall|ssh|malware|filter|incremental|postgresql|nodejs|python|waf|plan-(applications|wordpress|recovery|security|access|dnssec|filter|retention|check-[0-9]+))$/.test(hash)) return;
    var target = section.matches && section.matches(hash) ? section : section.querySelector(hash);
    if (target) window.requestAnimationFrame(function () {
      if (target.isConnected && window.location.hash === hash && !target.closest("[hidden]")) {
        if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
        target.focus({preventScroll:true});
        target.scrollIntoView({block:"start"});
        // Archive history and security tables expand above these links.
        // Follow the initial layout changes only while the link owns focus.
        if (!window.ResizeObserver || !/^#(rotation|incremental|malware|firewall|ssh)$/.test(hash)) return;
        var signal = lifetime(section);
        var stopped = false;
        var events = ["wheel", "touchstart", "pointerdown", "keydown"];
        var observer = new window.ResizeObserver(function () {
          if (stopped) return;
          if (!target.isConnected || document.activeElement !== target || window.location.hash !== hash) {
            stopTracking();
            return;
          }
          target.scrollIntoView({block:"start"});
        });
        function stopTracking() {
          if (stopped) return;
          stopped = true;
          observer.disconnect();
          events.forEach(function (event) { window.removeEventListener(event, stopTracking, true); });
          signal.removeEventListener("abort", stopTracking);
        }
        observer.observe(section);
        events.forEach(function (event) { window.addEventListener(event, stopTracking, {capture:true, passive:true}); });
        signal.addEventListener("abort", stopTracking, {once:true});
        later(section, stopTracking, 12000);
      }
    });
  }

  function mount(root) {
    prepareForms(root);
    syncShellToggles(root);
    var requestedDrawer = new URLSearchParams((window.location && window.location.search) || "").get("drawer");
    each("dialog[data-np-dialog]", root, function (dialog) {
      dialogs.prepare(dialog);
      if (dialog.open && dialog.id === requestedDrawer && claim(dialog, "drawer-fallback")) {
        // A server-open fallback is nonmodal. Close it before showModal so the
        // shared controller can own focus, the backdrop and closing behavior.
        dialog.close();
        openDialog(dialog.id, null);
      }
    });
    if (root && root.matches && root.matches("dialog[data-np-dialog]")) dialogs.prepare(root);
    mountEach("[data-np-unlimited]", root, updateUnlimited);
    initializeDirtyForms(root);
    initializeTabs(root);
    mountEach("#home-attention, .np-settings-focus, .np-plan-editor", root, followSectionLink);
  }

  ui.confirm = askConfirmation;
  ui.toggleSidebar = toggleSidebar;
  ui.toggleTheme = toggleTheme;
  // What the area scripts share. Pages load those scripts themselves.
  ui.kit = {
    dialogs: dialogs, onDialog: function (step, fn) { dialogSteps[step].push(fn); }, beforeDialogClose: function (fn) { dialogGuards.push(fn); },
    openDialog: openDialog, closeDialog: closeDialog, askConfirmation: askConfirmation, menuTrigger: menuTrigger,
    each: each, claim: claim, mountEach: mountEach, lifetime: lifetime, later: later,
    csrfToken: csrfToken, prepareForms: prepareForms, setFormBusy: setFormBusy, setFormDirtyState: setFormDirtyState,
    clearSensitiveInputs: clearSensitiveInputs, resetPasswordToggle: resetPasswordToggle,
    refusal: refusal, showFieldRefusal: showFieldRefusal, showRefusal: showRefusal,
    showToastNotice: showToastNotice, replaceTableWithMessage: replaceTableWithMessage, refreshPage: refreshPage,
    // A page may already be showing when its script arrives.
    start: function (fn) { lifecycle.onMount(fn); fn(document); }
  };
  lifecycle.onMount(mount);
  lifecycle.onUnmount(function (root) { dialogs.unmount(root); });
  mount(document);
})();
