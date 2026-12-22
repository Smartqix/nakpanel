(function () {
  "use strict";
  var fetch = window.NakpanelUI ? window.NakpanelUI.fetch : window.fetch.bind(window);

  document.documentElement.classList.add("nakpanel-js");
  var planSubmitBypass = false;
  var pendingPlanForm = null;
  var pendingPlanSignal = null;
  var planPreviewGenerations = new WeakMap();
  var customerSelectOptionCache = new WeakMap();
  var planSelectOptionCache = new WeakMap();
  var confirmationResolver = null;
  var serviceTracker = null, serviceTrackerRoot = null, serviceInventoryResult = "";
  var editorLoadSeq = 0;
  var editorLoadController = null;
  var dialogs = window.NakpanelUI && window.NakpanelUI.createDialogController ? window.NakpanelUI.createDialogController({document: document, onClose: function (dialog) {
    if (dialog.id === "db-edit-password" || dialog.id === "db-edit-role" || dialog.id === "host-power-dialog") clearSensitiveInputs(dialog);
    if (dialog.id === "np-confirmation-dialog" && confirmationResolver) {
      var resolve = confirmationResolver;
      confirmationResolver = null;
      resolve(false);
    }
    if (dialog.id === "np-file-editor-drawer") {
      editorLoadSeq++;
      if (editorLoadController) {
        editorLoadController.abort();
        editorLoadController = null;
      }
      var drawerBody = dialog.querySelector && (dialog.querySelector("[data-np-editor-drawer-body]") || dialog.querySelector("[data-np-file-editor-body]") || dialog.querySelector(".np-drawer-body"));
      if (drawerBody && window.NakpanelUI && window.NakpanelUI.lifecycle && typeof window.NakpanelUI.lifecycle.unmount === "function") {
        window.NakpanelUI.lifecycle.unmount(drawerBody);
      }
    }
  }}) : { open: function () { return false; }, close: function () {}, mount: function () {}, unmount: function () {} };
  if (window.NakpanelUI) window.NakpanelUI.dialogs = dialogs;

  function each(selector, scope, callback) {
    Array.prototype.forEach.call((scope || document).querySelectorAll(selector), callback);
  }

  // Standalone auth and error documents may load without a navigation controller.
  var lifecycle = (window.NakpanelUI && window.NakpanelUI.lifecycle) || {onMount:function () {}, signal:function () { return new AbortController().signal; }};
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

  function initializeSubscriptionTabs(root) {
    mountEach(".np-subscription-tabs", root, function (nav) {
      var active = nav.querySelector('[aria-current="page"]');
      if (!active || nav.scrollWidth <= nav.clientWidth) return;
      var tab = active.getBoundingClientRect();
      var bounds = nav.getBoundingClientRect();
      if (tab.left < bounds.left || tab.right > bounds.right) {
        nav.scrollLeft += tab.left - bounds.left - (nav.clientWidth - tab.width) / 2;
      }
    });
  }

  function initializePHPApplicationWorkspace(root) {
    mountEach(".np-php-app-tabs, .np-delivery-tabs", root, function (tabs) {
      var current = tabs.querySelector('[aria-current="page"]');
      if (!current || tabs.scrollWidth <= tabs.clientWidth) return;
      var box = current.getBoundingClientRect();
      var viewport = tabs.getBoundingClientRect();
      tabs.scrollLeft += box.left - viewport.left - (viewport.width - box.width) / 2;
    });
    mountEach("[data-np-php-environment-form]", root, function (form) {
      var toggle = form.querySelector("[data-np-php-secret-toggle]");
      var plain = form.querySelector("[data-np-php-plain-field]");
      var secret = form.querySelector("[data-np-php-secret-field]");
      if (!toggle || !plain || !secret) return;
      var plainControl = plain.querySelector("textarea, input");
      var secretControl = secret.querySelector("input");
      function update() {
        plain.hidden = toggle.checked;
        secret.hidden = !toggle.checked;
        if (plainControl) plainControl.disabled = toggle.checked;
        if (secretControl) {
          secretControl.disabled = !toggle.checked;
          secretControl.required = toggle.checked;
        }
      }
      toggle.addEventListener("change", update);
      update();
    });

    mountEach("[data-np-php-setup]", root, function (form) {
      var profile = form.querySelector("[data-np-php-profile]");
      var publicPath = form.querySelector("[data-np-php-public]");
      var healthPath = form.querySelector("[data-np-php-health]");
      var sharedPaths = form.querySelector("[data-np-php-shared]");
      var stepLinks = Array.prototype.slice.call(form.querySelectorAll("[data-np-php-step-target]"));
      var stepPanels = Array.prototype.slice.call(form.querySelectorAll("[data-np-php-step-panel]"));
      var currentStep = 0;
      var defaults = {
        plain: {publicPath: "", healthPath: "/", sharedPaths: ""},
        laravel: {publicPath: "public", healthPath: "/up", sharedPaths: "storage\nbootstrap/cache"},
        symfony: {publicPath: "public", healthPath: "/", sharedPaths: "var"},
        custom: {publicPath: "", healthPath: "/", sharedPaths: ""}
      };
      function isKnownValue(control, key) {
        if (!control || !control.value) return true;
        return Object.keys(defaults).some(function (name) { return defaults[name][key] === control.value; });
      }
      function applyProfile() {
        var selected = defaults[profile && profile.value] || defaults.custom;
        if (isKnownValue(publicPath, "publicPath")) publicPath.value = selected.publicPath;
        if (isKnownValue(healthPath, "healthPath")) healthPath.value = selected.healthPath;
        if (isKnownValue(sharedPaths, "sharedPaths")) sharedPaths.value = selected.sharedPaths;
      }
      if (profile) profile.addEventListener("change", applyProfile);
      if (profile && form.closest('[data-np-php-mode="classic"]') && form.closest("[data-np-site-scope]")?.querySelector('[data-np-guide-return="laravel"]') && profile.value === "plain") {
        profile.value = "laravel";
        applyProfile();
      }
      if (!stepPanels.length) return;

      function stepIsValid(index) {
        var panel = stepPanels[index];
        if (!panel) return false;
        var controls = Array.prototype.slice.call(panel.querySelectorAll("input, select, textarea"));
        var invalid = controls.find(function (control) { return !control.disabled && !control.checkValidity(); });
        if (!invalid) return true;
        invalid.reportValidity();
        invalid.focus();
        return false;
      }

      function selectedText(control) {
        if (!control || control.selectedIndex < 0) return "Not selected";
        return control.options[control.selectedIndex].text.trim();
      }

      var reviewTargets = {
        repository: form.querySelector("[data-np-php-review-repository]"),
        ref: form.querySelector("[data-np-php-review-ref]"),
        php: form.querySelector("[data-np-php-review-php]"),
        profile: form.querySelector("[data-np-php-review-profile]"),
        composer: form.querySelector("[data-np-php-review-composer]"),
        publicPath: form.querySelector("[data-np-php-review-public]"),
        health: form.querySelector("[data-np-php-review-health]"),
        shared: form.querySelector("[data-np-php-review-shared]"),
        retention: form.querySelector("[data-np-php-review-retention]")
      };

      function reviewValue(hook, text) {
        var target = reviewTargets[hook];
        if (target) target.textContent = text || "None";
      }

      function syncPHPReview() {
        var composer = [];
        if (form.elements.composer_install && form.elements.composer_install.checked) composer.push("install");
        if (form.elements.composer_allow_scripts && form.elements.composer_allow_scripts.checked) composer.push("scripts");
        if (form.elements.composer_allow_plugins && form.elements.composer_allow_plugins.checked) composer.push("plugins");
        reviewValue("repository", selectedText(form.elements.repository_id));
        reviewValue("ref", form.elements.repository_ref.value.trim());
        reviewValue("php", selectedText(form.elements.php_version));
        reviewValue("profile", selectedText(form.elements.framework_profile));
        reviewValue("composer", composer.length ? composer.join(", ") : "disabled");
        reviewValue("publicPath", form.elements.public_path.value.trim() || "Document root");
        reviewValue("health", form.elements.health_path.value.trim() || "/");
        reviewValue("shared", form.elements.shared_paths.value.split(/\r?\n/).map(function (item) { return item.trim(); }).filter(Boolean).join(", ") || "None");
        reviewValue("retention", form.elements.release_retention.value.trim());
      }

      function showStep(index, focusPanel) {
        currentStep = Math.max(0, Math.min(index, stepPanels.length - 1));
        if (currentStep === stepPanels.length - 1) syncPHPReview();
        stepPanels.forEach(function (panel, panelIndex) { panel.hidden = panelIndex !== currentStep; });
        stepLinks.forEach(function (link, linkIndex) {
          link.classList.toggle("is-active", linkIndex === currentStep);
          if (linkIndex === currentStep) link.setAttribute("aria-current", "step");
          else link.removeAttribute("aria-current");
        });
        if (focusPanel) stepPanels[currentStep].focus();
      }

      form.classList.add("is-enhanced");
      each("[data-np-php-step-next]", form, function (button) {
        button.addEventListener("click", function () {
          if (stepIsValid(currentStep)) showStep(currentStep + 1, true);
        });
      });
      each("[data-np-php-step-back]", form, function (button) {
        button.addEventListener("click", function () { showStep(currentStep - 1, true); });
      });
      stepLinks.forEach(function (link, index) {
        link.addEventListener("click", function (event) {
          event.preventDefault();
          if (index <= currentStep || stepIsValid(currentStep)) showStep(index, true);
        });
      });
      showStep(0, false);
    });

    mountEach("[data-np-php-app] form[method='post']", root, function (form) {
      form.addEventListener("submit", function (event) {
        if (event.defaultPrevented || !window.fetch || form.dataset.npNativeSubmit === "true") return;
        event.preventDefault();
        submitPHPApplication(form);
      });
    });
  }

  async function submitPHPApplication(form) {
    if (form.getAttribute("aria-busy") === "true") return;
    var workspace = form.closest("[data-np-php-app]");
    var signal = lifetime(workspace);
    var body = new URLSearchParams(new FormData(form));
    var error = form.querySelector("[data-np-php-form-error]");
    if (error) error.hidden = true;
    setFormBusy(form, true);
    try {
      var response = await fetch(form.action, {method:"POST", body:body, signal:signal, headers:{"X-Nakpanel-SPA":"true", Accept:"application/json"}});
      var result = (response.headers.get("Content-Type") || "").includes("application/json") && await response.json();
      if (signal.aborted) return;
      if (!response.ok || !result || result.ok !== true || typeof result.notice !== "string" || !result.notice) {
        throw new Error("The panel could not confirm the result. Check the application before submitting again.");
      }

      form.dataset.npDirty = "false";
      clearSensitiveInputs(form);
      var dialog = form.closest("dialog");
      if (dialog && dialog.open) closeDialog(dialog);
      var notice = workspace.querySelector("[data-np-php-feedback]") || document.createElement("p");
      notice.className = "np-notice";
      notice.setAttribute("data-np-php-feedback", "");
      notice.setAttribute("role", "status");
      notice.textContent = result.notice;
      workspace.prepend(notice);
      try {
        var page = await fetch(window.location.href, {headers:{Accept:"text/html", "X-Nakpanel-Fragment":"main"}, signal:signal});
        var next = new DOMParser().parseFromString(await page.text(), "text/html").querySelector("[data-np-php-app]");
        if (signal.aborted) return;
        if (!page.ok || page.redirected || !next) throw new Error();
        // Keep a newly opened editor or a second pending submission in place.
        if (workspace.querySelector('dialog[open], [data-np-dirty="true"]') ||
            Array.from(workspace.querySelectorAll('form[aria-busy="true"]')).some(function (other) { return other !== form; })) return;
        var restoreFocus = workspace.contains(document.activeElement);
        if (lifecycle.unmount) lifecycle.unmount(workspace);
        next.prepend(notice);
        workspace.replaceWith(next);
        if (lifecycle.mount) lifecycle.mount(next);
        else mount(next);
        if (restoreFocus) {
          notice.setAttribute("tabindex", "-1");
          notice.focus({preventScroll:true});
        }
      } catch (_) {
        if (!signal.aborted) notice.textContent = result.notice + " Refresh this tab to see the latest status.";
      }
    } catch (failure) {
      if (signal.aborted) return;
      if (!error) {
        error = document.createElement("p");
        error.className = "np-gate is-blocked";
        error.setAttribute("data-np-php-form-error", "");
        error.setAttribute("role", "alert");
        form.insertBefore(error, form.lastElementChild);
      }
      error.hidden = false;
      error.textContent = failure.message || "The panel could not confirm the result. Check the application before submitting again.";
    } finally {
      setFormBusy(form, false);
    }
  }

  function initializeWordPressUninstall(root) {
    mountEach("[data-np-wordpress-uninstall]", root, function (form) {
      var backup = form.querySelector("[data-np-uninstall-backup]");
      var database = form.querySelector("[data-np-uninstall-database]");
      if (!backup || !database) return;

      function syncDatabaseRemoval() {
        database.disabled = !backup.checked;
        if (!backup.checked) database.checked = false;
      }

      backup.addEventListener("change", syncDatabaseRemoval);
      syncDatabaseRemoval();
    });
  }

  function initializeDNSFilters(root) {
    mountEach("[data-np-dns-workspace]", root, function (workspace) {
      var search = workspace.querySelector("[data-np-dns-search]");
      var type = workspace.querySelector("[data-np-dns-type]");
      if (!search || !type) return;
      function filter() {
        var query = search.value.trim().toLowerCase();
        var selected = type.value.toUpperCase();
        var visible = 0;
        each("[data-np-dns-row]", workspace, function (row) {
          var matchesQuery = !query || (row.dataset.search || "").toLowerCase().indexOf(query) !== -1;
          var matchesType = !selected || (row.dataset.type || "").toUpperCase() === selected;
          row.hidden = !(matchesQuery && matchesType);
          if (!row.hidden) visible += 1;
        });
        each("[data-np-dns-group]", workspace, function (group) {
          group.hidden = !Array.prototype.some.call(group.querySelectorAll("[data-np-dns-row]"), function (row) { return !row.hidden; });
        });
        var count = workspace.querySelector("[data-np-dns-result-count]");
        var empty = workspace.querySelector("[data-np-dns-filter-empty]");
        if (count) count.textContent = visible + (visible === 1 ? " record" : " records");
        if (empty) empty.hidden = visible !== 0;
      }
      search.addEventListener("input", filter);
      type.addEventListener("change", filter);
      filter();
    });
  }

  function initializeDNSSettingsTabs(root) {
    mountEach("[data-np-dns-settings-workspace]", root, function (workspace) {
      var tabs = Array.prototype.slice.call(workspace.querySelectorAll("[data-np-dns-settings-tab]"));
      var panels = Array.prototype.slice.call(workspace.querySelectorAll("[data-np-dns-settings-panel]"));
      if (!tabs.length || !panels.length) return;

      function tabFromHash() {
        var hash = window.location.hash.replace(/^#/, "");
        if (!hash) return "";
        try {
          hash = decodeURIComponent(hash);
        } catch (_) {
          return "";
        }
        var target = document.getElementById(hash);
        if (!target || !workspace.contains(target)) return "";
        if (target.matches("details")) target.open = true;
        var panel = target.matches("[data-np-dns-settings-panel]") ? target : target.closest("[data-np-dns-settings-panel]");
        return panel ? panel.getAttribute("data-np-dns-settings-panel") : "";
      }

      function activate(name, moveFocus) {
        var active = tabs.some(function (tab) {
          return tab.getAttribute("data-np-dns-settings-tab") === name;
        }) ? name : (workspace.dataset.defaultTab || "records");
        tabs.forEach(function (tab) {
          var selected = tab.getAttribute("data-np-dns-settings-tab") === active;
          tab.setAttribute("aria-selected", selected ? "true" : "false");
          tab.setAttribute("tabindex", selected ? "0" : "-1");
          tab.classList.toggle("is-active", selected);
          if (selected) {
            if (moveFocus) tab.focus();
            // A deep link can open the last tab outside the mobile tab strip.
            var strip = tab.parentElement;
            if (strip.scrollWidth > strip.clientWidth) {
              var bounds = tab.getBoundingClientRect();
              var viewport = strip.getBoundingClientRect();
              if (bounds.right > viewport.right) strip.scrollLeft += bounds.right - viewport.right;
              if (bounds.left < viewport.left) strip.scrollLeft -= viewport.left - bounds.left;
            }
          }
        });
        panels.forEach(function (panel) {
          panel.hidden = panel.getAttribute("data-np-dns-settings-panel") !== active;
        });
      }

      tabs.forEach(function (tab, index) {
        tab.addEventListener("click", function (event) {
          event.preventDefault();
          var name = tab.getAttribute("data-np-dns-settings-tab");
          activate(name, false);
          window.history.replaceState(window.history.state, "", tab.getAttribute("href"));
        });
        tab.addEventListener("keydown", function (event) {
          if (event.key !== "ArrowRight" && event.key !== "ArrowLeft" && event.key !== "Home" && event.key !== "End") return;
          event.preventDefault();
          var next = index;
          if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
          if (event.key === "ArrowLeft") next = (index + tabs.length - 1) % tabs.length;
          if (event.key === "Home") next = 0;
          if (event.key === "End") next = tabs.length - 1;
          var nextTab = tabs[next];
          activate(nextTab.getAttribute("data-np-dns-settings-tab"), true);
          window.history.replaceState(window.history.state, "", nextTab.getAttribute("href"));
        });
      });
      each("[data-np-dns-settings-jump]", workspace, function (link) {
        link.addEventListener("click", function (event) {
          event.preventDefault();
          activate(link.getAttribute("data-np-dns-settings-jump"), false);
          window.history.replaceState(window.history.state, "", link.getAttribute("href"));
          var menu = link.closest("details");
          if (menu) menu.open = false;
        });
      });
      activate(tabFromHash() || workspace.dataset.defaultTab || "records", false);
      window.addEventListener("hashchange", function () {
        var name = tabFromHash();
        if (name) activate(name, false);
      }, {signal:lifetime(workspace)});
    });
  }

  function initializeDNSRecordForms(root) {
    mountEach("[data-np-dns-record-form]", root, function (form) {
      var type = form.querySelector('select[name="record_type"]');
      if (!type) return;
      function updateFields() {
        var selected = type.value.toUpperCase();
        each("[data-np-dns-field]", form, function (field) {
          var kind = field.getAttribute("data-np-dns-field");
          var visible = kind === "priority" ? (selected === "MX" || selected === "SRV") : selected === "SRV";
          field.hidden = !visible;
          each("input, select, textarea", field, function (input) {
            input.disabled = !visible;
          });
        });
      }
      type.addEventListener("change", updateFields);
      updateFields();
    });
  }

  function selectedSubscription(form) {
    var select = form && form.querySelector('select[name="subscription_id"]');
    return select && select.selectedOptions.length ? select.selectedOptions[0].dataset : null;
  }

  function gateMessage(data) {
    if (!data || data.hasQuota !== "true") return { blocked: true, text: "Select an active subscription." };
    var max = parseInt(data.maxSites || "-1", 10);
    var used = parseInt(data.sitesUsed || "0", 10);
    var overuse = data.overusePolicy === "normal" || data.overusePolicy === "notify";
    if (!overuse && max >= 0 && used >= max) return { blocked: true, text: (data.planName || "This plan") + " has reached its domain limit." };
    return { blocked: false, text: (data.planName || "This plan") + " can provision another domain." };
  }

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
      if (message) message.classList.toggle("is-blocked", blocked);
      var submit = form.querySelector("[data-np-create-submit]");
      if (submit) submit.disabled = blocked;
      form.dataset.npGateBlocked = blocked ? "true" : "false";
    });
  }

  function updateCreateGate(scope) {
    each('[data-np-create-site-form]', scope || document, updateCreationSSLChoice);
    each("[data-np-create-site-form]", scope || document, function (form) {
      var result = gateMessage(selectedSubscription(form));
      updateSitePHP(form);
      var php = form.querySelector("[data-np-site-php]");
      if (php && php.options.length === 0) {
        result = { blocked: true, text: "No installed PHP-FPM version is allowed by this subscription." };
      }
      var message = form.querySelector("[data-np-customer-gate]");
      var submit = form.querySelector("[data-np-create-submit]");
      if (message) {
        message.textContent = result.text;
        message.classList.toggle("is-blocked", result.blocked);
      }
      if (submit) submit.disabled = result.blocked;
      form.dataset.npGateBlocked = result.blocked ? "true" : "false";
    });
  }

  function updateSitePHP(form) {
    var data = selectedSubscription(form);
    var select = form && form.querySelector("[data-np-site-php]");
    if (!select || !data) return;
    var previous = select.value;
    var versions = (data.phpVersions || "").split(",").map(function (value) { return value.trim(); }).filter(Boolean);
    select.replaceChildren();
    versions.forEach(function (version) {
      var option = document.createElement("option");
      option.value = version;
      option.textContent = version;
      select.appendChild(option);
    });
    if (versions.indexOf(previous) !== -1) select.value = previous;
    else if (versions.indexOf(data.defaultPhp || "") !== -1) select.value = data.defaultPhp;
    select.disabled = versions.length === 0;
  }

  function openDialog(id, trigger) {
    var dialog = document.getElementById(id);
    if (!dialog || !dialog.showModal) return false;
    if (id === "subscription-onboarding-dialog" && dialog.querySelector) {
      var onboardingForm = dialog.querySelector("form[data-np-onboarding]");
      if (onboardingForm) {
        var custSelect = onboardingForm.querySelector && onboardingForm.querySelector("[data-np-customer-select]");
        if (custSelect && typeof custSelect.replaceChildren === "function") {
          var allCustomers = cachedSelectOptions(customerSelectOptionCache, custSelect);
          if (allCustomers.length) custSelect.replaceChildren.apply(custSelect, allCustomers);
        }
        var planSelect = onboardingForm.querySelector && onboardingForm.querySelector("[data-np-onboarding-plan]");
        if (planSelect && typeof planSelect.replaceChildren === "function") {
          var allPlans = cachedSelectOptions(planSelectOptionCache, planSelect);
          if (allPlans.length) planSelect.replaceChildren.apply(planSelect, allPlans);
        }
        if (typeof onboardingForm.reset === "function") onboardingForm.reset();
        if (window.NakpanelUI && typeof window.NakpanelUI.setBusy === "function") window.NakpanelUI.setBusy(onboardingForm, false);
        else setFormBusy(onboardingForm, false);
        var custFilter = onboardingForm.querySelector && onboardingForm.querySelector("[data-np-customer-filter]");
        if (custFilter) custFilter.value = "";
        var nameEl = onboardingForm.querySelector && onboardingForm.querySelector("[data-np-onboarding-name]");
        if (nameEl && nameEl.dataset) delete nameEl.dataset.npManualName;
        var sslEl = onboardingForm.querySelector && onboardingForm.querySelector("[data-np-onboarding-ssl]");
        if (sslEl && sslEl.dataset) delete sslEl.dataset.npSslManual;
        if (planSelect && planSelect.dataset) delete planSelect.dataset.npLastPlan;
        if (onboardingForm.querySelectorAll) {
          each("details", onboardingForm, function (details) { details.open = false; });
        }
        clearSensitiveInputs(onboardingForm);
      }
      var onboardingError = dialog.querySelector("[data-np-onboarding-error]");
      if (onboardingError) {
        onboardingError.hidden = true;
        onboardingError.textContent = "";
      }
    }
    dialogs.prefill(dialog, trigger);
    if (trigger && trigger.dataset && trigger.dataset.npSubscriptionId) {
      var subscription = dialog.querySelector('select[name="subscription_id"]');
      if (subscription) subscription.value = trigger.dataset.npSubscriptionId;
    }
    if (id === "subscription-onboarding-dialog" && dialog.querySelector) {
      if (trigger && trigger.getAttribute && trigger.getAttribute("data-np-dialog-prefill")) {
        var existingMode = dialog.querySelector('input[name="customer_mode"][value="existing"]');
        if (existingMode) existingMode.checked = true;
      }
    }
    updateCreateGate(dialog);
    updateSubdomainGate(dialog);
    updateOnboarding(dialog);
    dialogs.open(dialog, trigger);
    initSiteSetupProgress(dialog);
    return true;
  }

  function closeDialog(dialog) {
    if (dialog && dialog.id === "np-file-editor-drawer" && dialog.open && dialog.querySelector && dialog.querySelector('[data-np-editor-form][data-np-dirty="true"]')) {
      askConfirmation("Discard unsaved changes to this file?", { textContent: "Discard", isConnected: false }).then(function (confirmed) {
        if (!confirmed) {
          var closeBtn = dialog.querySelector && dialog.querySelector("[data-np-dialog-close]");
          if (closeBtn && typeof closeBtn.focus === "function" && dialog.open) closeBtn.focus();
          return;
        }
        var dirtyForm = dialog.querySelector("[data-np-editor-form]");
        if (dirtyForm && dirtyForm.dataset) dirtyForm.dataset.npDirty = "false";
        editorLoadSeq++;
        if (editorLoadController) {
          editorLoadController.abort();
          editorLoadController = null;
        }
        dialogs.close(dialog);
      });
      return;
    }
    if (dialog && dialog.id === "np-file-editor-drawer") {
      editorLoadSeq++;
      if (editorLoadController) {
        editorLoadController.abort();
        editorLoadController = null;
      }
    }
    dialogs.close(dialog);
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
      accept.className = /delete|remove|restore|restart|reset|flush|revoke|purge|shutdown|reboot|suspend|overwrite|replace|rotate/i.test(message || "") ? "np-danger-button" : "np-btn-primary";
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
  if (window.NakpanelUI) window.NakpanelUI.confirm = askConfirmation;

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

  function normalizeOnboardingDomain(raw) {
    return String(raw || "")
      .trim()
      .toLowerCase()
      .replace(/^https?:\/\//, "")
      .replace(/[/?#].*$/, "")
      .replace(/\.+$/, "")
      .trim();
  }

  function cachedSelectOptions(cache, select) {
    if (!select || !select.options) return [];
    var cached = cache.get(select);
    if (!cached) {
      cached = Array.prototype.slice.call(select.options);
      cache.set(select, cached);
    }
    return cached;
  }

  function selectedOption(select) {
    if (!select || !select.options) return null;
    if (select.value) {
      for (var i = 0; i < select.options.length; i++) {
        if (String(select.options[i].value) === String(select.value)) return select.options[i];
      }
    }
    if (typeof select.selectedIndex === "number" && select.selectedIndex >= 0 && select.options[select.selectedIndex]) {
      return select.options[select.selectedIndex];
    }
    return null;
  }

  function filterCustomerSelect(select, rawQuery) {
    if (!select || !select.options) return;
    var allOptions = cachedSelectOptions(customerSelectOptionCache, select);
    var filterQuery = String(rawQuery || "").trim().toLowerCase();
    var currentValue = String(select.value || "");
    var kept = allOptions.filter(function (option) {
      if (!option.value || option.selected || (currentValue && String(option.value) === currentValue)) {
        return true;
      }
      var haystack = ((option.dataset && option.dataset.search) || option.textContent || "").toLowerCase();
      return !filterQuery || haystack.indexOf(filterQuery) !== -1;
    });
    if (typeof select.replaceChildren === "function") {
      select.replaceChildren.apply(select, kept);
    }
    if (currentValue) select.value = currentValue;
  }

  function updateOnboardingSummary(form, state) {
    var layout = (form.closest && form.closest(".np-onboarding-layout")) || (form.querySelector && form.querySelector(".np-onboarding-layout")) || form;
    var summary = layout && layout.querySelector ? layout.querySelector("[data-np-onboarding-summary]") : null;
    if (!summary || !summary.querySelector) return;
    function setText(selector, value) {
      var target = summary.querySelector(selector);
      if (target) target.textContent = value;
    }
    var ds = state.planDataset || {};
    var domainText = state.createChecked ? (state.normalizedDomain || "Enter a domain") : "No website yet";
    var sslText = "No website yet";
    if (state.createChecked) {
      if (!state.hasPlan) sslText = "—";
      else if (!state.allowTLS) sslText = "Not included in plan";
      else if (!state.sslAvailable) sslText = "Free SSL unavailable";
      else sslText = state.sslChecked ? "Let's Encrypt SSL" : "HTTP only";
    }
    var ownerText = "Select a customer";
    if (state.mode === "new") {
      var nameEl = form.querySelector('input[name="customer_name"]');
      var companyEl = form.querySelector('input[name="company"]');
      var emailEl = form.querySelector('input[name="customer_email"]');
      var cname = nameEl ? nameEl.value.trim() : "";
      var ccomp = companyEl ? companyEl.value.trim() : "";
      var cemail = emailEl ? emailEl.value.trim() : "";
      ownerText = cname || ccomp || cemail || "New customer";
    } else {
      var custSelect = form.querySelector("[data-np-customer-select]");
      var custOption = selectedOption(custSelect);
      if (custOption && custOption.value) ownerText = (custOption.textContent || "").trim();
    }
    setText("[data-np-summary-domain]", domainText);
    setText("[data-np-summary-application]", state.createChecked ? hostingLabel(state.kind) : "Not applicable");
    setText("[data-np-summary-ssl]", sslText);
    setText("[data-np-summary-name]", state.subscriptionName || (state.createChecked && state.normalizedDomain) || "Auto-filled from domain");
    setText("[data-np-summary-owner]", ownerText);
    setText("[data-np-summary-plan]", ds.planName || state.planLabel || "Select a plan");
    setText("[data-np-summary-price]", ds.price || "—");
    setText("[data-np-summary-disk]", ds.disk || "—");
    setText("[data-np-summary-sites]", ds.sites || "—");
    setText("[data-np-summary-databases]", ds.databases || "—");
    setText("[data-np-summary-mailboxes]", ds.mailboxes || "—");
    setText("[data-np-summary-backups]", ds.backups || "—");
    setText("[data-np-summary-bandwidth]", ds.bandwidth || "—");
    setText("[data-np-summary-php]", state.createChecked ? (!state.hasPlan ? "Select a plan" : (state.phpValue || "Unavailable")) : "Not applicable");

    var caps = summary.querySelector("[data-np-summary-caps]");
    if (caps && caps.replaceChildren && document.createElement) {
      var items = [
        { label: "SSL/TLS", on: ds.allowTls === "true" },
        { label: "DNS", on: ds.allowDns === "true" },
        { label: "SSH", on: ds.allowSsh === "true" },
        { label: "Backups", on: ds.allowBackups === "true" }
      ];
      caps.replaceChildren.apply(caps, items.map(function (item) {
        var pill = document.createElement("span");
        pill.className = "np-pill " + (item.on ? "np-pill-ok" : "np-pill-susp");
        pill.textContent = item.label + ": " + (item.on ? "Included" : "Not included");
        return pill;
      }));
    }
  }

  function updateOnboarding(scope) {
    var root = scope || document;
    if (!root || !root.querySelectorAll) return;
    var forms = Array.prototype.slice.call(root.querySelectorAll("form[data-np-onboarding]"));
    if (root.matches && root.matches("form[data-np-onboarding]")) forms.unshift(root);
    forms.forEach(function (form) {
      var selected = form.querySelector('input[name="customer_mode"]:checked');
      var mode = selected ? selected.value : "existing";
      each("[data-np-customer-mode]", form, function (section) {
        var active = section.getAttribute("data-np-customer-mode") === mode;
        section.hidden = !active;
        each("input, select", section, function (input) {
          if (input.name === "password") return;
          if (!input.hasAttribute("data-np-customer-filter")) input.disabled = !active;
          if (input.name === "customer_id" || input.name === "customer_email") input.required = active;
        });
      });

      var loginToggle = form.querySelector("[data-np-onboarding-login-toggle]");
      var passwordWrap = form.querySelector("[data-np-onboarding-password-wrap]");
      var passwordField = passwordWrap && passwordWrap.querySelector('input[name="password"]');
      var loginActive = mode === "new" && Boolean(loginToggle && loginToggle.checked);
      if (passwordWrap) passwordWrap.hidden = !loginActive;
      if (passwordField) {
        passwordField.disabled = !loginActive;
        passwordField.required = loginActive;
        if (!loginActive) {
          passwordField.value = "";
          if ("type" in passwordField) passwordField.type = "password";
          resetPasswordToggle(passwordWrap);
          var fieldWrap = passwordField.closest && passwordField.closest(".np-password-field");
          resetPasswordToggle(fieldWrap);
          resetPasswordToggle(form);
        }
      }

      var createSite = form.querySelector("[data-np-create-first-site]");
      var createChecked = Boolean(createSite && createSite.checked);
      var site = form.querySelector("[data-np-first-site]");
      var domainInput = form.querySelector("[data-np-onboarding-domain]");
      var nameInput = form.querySelector("[data-np-onboarding-name]");
      var sslInput = form.querySelector("[data-np-onboarding-ssl]");
      var sslNote = form.querySelector("[data-np-onboarding-ssl-note]");
      var plan = form.querySelector("[data-np-onboarding-plan]");
      var planGate = form.querySelector("[data-np-onboarding-plan-gate]");
      var php = form.querySelector("[data-np-onboarding-php]");
      var gate = form.querySelector("[data-np-onboarding-php-gate]");
      var custSelect = form.querySelector("[data-np-customer-select]");

      if (site) site.hidden = !createChecked;
      if (domainInput) {
        domainInput.required = createChecked;
        domainInput.disabled = !createChecked;
      }
      if (nameInput) {
        nameInput.required = !createChecked;
      }

      var redirectWWW = form.querySelector('[name="include_www"]');
      if (redirectWWW) redirectWWW.disabled = !createChecked;
      var normalizedDomain = domainInput ? normalizeOnboardingDomain(domainInput.value) : "";
      if (nameInput && (!nameInput.dataset || nameInput.dataset.npManualName !== "true")) {
        if (createChecked) nameInput.value = normalizedDomain;
      }

      var bodyRole = (document.body && ((document.body.dataset && document.body.dataset.npRole) || (typeof document.body.getAttribute === "function" && document.body.getAttribute("data-np-role")))) || "";
      var activeResellerId = "";
      if (mode === "existing") {
        var custOption = selectedOption(custSelect);
        if (custOption && custOption.value) {
          activeResellerId = (custOption.dataset && custOption.dataset.resellerId) || "0";
        }
      } else if (bodyRole !== "reseller") {
        activeResellerId = "0";
      }

      if (plan && plan.options) {
        var allPlans = cachedSelectOptions(planSelectOptionCache, plan);
        var matchingPlans = activeResellerId
          ? allPlans.filter(function (opt) { return ((opt.dataset && opt.dataset.resellerId) || "0") === activeResellerId; })
          : allPlans.slice();
        var prevPlanVal = String(plan.value || "");
        if (typeof plan.replaceChildren === "function") {
          plan.replaceChildren.apply(plan, matchingPlans);
        }
        if (matchingPlans.length > 0) {
          var hasPrevPlan = prevPlanVal && matchingPlans.some(function (opt) { return String(opt.value) === prevPlanVal; });
          if (hasPrevPlan) {
            plan.value = prevPlanVal;
          } else {
            plan.value = String(matchingPlans[0].value || "");
            if (typeof plan.selectedIndex === "number") plan.selectedIndex = 0;
          }
        } else {
          plan.value = "";
          if (typeof plan.selectedIndex === "number") plan.selectedIndex = -1;
        }
        plan.disabled = matchingPlans.length === 0;
        if (planGate) planGate.hidden = !(allPlans.length > 0 && matchingPlans.length === 0);
      }

      var option = selectedOption(plan);
      var hasPlan = Boolean(option && option.value);
      var ds = (hasPlan && option && option.dataset) || {};
      var type = form.querySelector("[data-np-onboarding-type]");
      var kind = type ? type.value : "php";
      var needsPHP = ["php","laravel","git"].includes(kind);
      var usesPHP = needsPHP || kind === "wordpress";
      var block = "";
      if (type) {
        type.disabled = !createChecked;
        form.querySelectorAll("[data-np-kind]").forEach(function (group) {
          group.hidden = !createChecked || !group.dataset.npKind.split(" ").includes(kind);
          group.querySelectorAll("input, select").forEach(function (field) {
            field.disabled = group.hidden;
            if (field.name === "admin_email") field.required = !group.hidden;
          });
        });
        form.querySelector("[data-np-php-options]").hidden = !createChecked || !needsPHP;
        var source = form.querySelector('[name="source"]');
        var rule = kind === "php" && source.value === "git" ? "git" : kind;
        if (createChecked && hasPlan) block = JSON.parse(ds.websiteBlocks || "{}")[rule] || "";
        var reason = form.querySelector("[data-np-kind-block]");
        reason.hidden = !block;
        reason.textContent = block;
      }
      var versions = hasPlan && ds.phpVersions ? ds.phpVersions.split(",").map(function (value) { return value.trim(); }).filter(Boolean) : [];
      var defaultPHP = hasPlan ? (ds.defaultPhp || "").trim() : "";
      var planValue = plan ? String(plan.value || "") : "";
      var planChanged = Boolean(plan && plan.dataset && plan.dataset.npLastPlan !== planValue);
      if (plan && plan.dataset) plan.dataset.npLastPlan = planValue;

      if (php) {
        var previous = php.value;
        if (typeof php.replaceChildren === "function" && document.createElement) {
          php.replaceChildren();
          if (hasPlan && versions.length > 0) {
            var defaultOpt = document.createElement("option");
            defaultOpt.value = "";
            defaultOpt.textContent = "Plan default";
            php.appendChild(defaultOpt);
          }
          versions.forEach(function (version) {
            var item = document.createElement("option");
            item.value = version;
            item.textContent = version;
            php.appendChild(item);
          });
        }
        if (!hasPlan || versions.length === 0) php.value = "";
        else if (!planChanged && (previous === "" || versions.indexOf(previous) !== -1)) php.value = previous;
        else if (defaultPHP && versions.indexOf(defaultPHP) !== -1) php.value = defaultPHP;
        else php.value = versions[0];
        php.disabled = !needsPHP || !hasPlan || !createChecked || versions.length === 0;
      }

      var phpVersion = (needsPHP && php && php.value) || defaultPHP;
      updateHostingLinks(form, kind, planValue, phpVersion);
      var allowTLS = hasPlan && ds.allowTls === "true";
      var sslAvailable = !sslInput || !sslInput.dataset || sslInput.dataset.npSslAvailable !== "false";
      if (sslInput) {
        if (!hasPlan || !createChecked) {
          if (!hasPlan) sslInput.checked = false;
          sslInput.disabled = true;
        } else if (!allowTLS || !sslAvailable) {
          sslInput.checked = false;
          sslInput.disabled = true;
        } else {
          if (sslInput.disabled && (!sslInput.dataset || sslInput.dataset.npSslManual !== "true")) {
            sslInput.checked = true;
          }
          sslInput.disabled = false;
        }
      }
      if (sslNote) {
        sslNote.hidden = !hasPlan || !createChecked || (allowTLS && sslAvailable);
        sslNote.textContent = allowTLS ? "Free SSL is unavailable on this server." : "This service plan does not include SSL/TLS management.";
      }
      if (gate) gate.hidden = !(hasPlan && createChecked && usesPHP && versions.length === 0);

      var submit = form.querySelector('button[type="submit"]');
      if (submit) {
        submit.disabled = Boolean(block) || !hasPlan || (createChecked && usesPHP && versions.length === 0) || (typeof form.getAttribute === "function" && form.getAttribute("aria-busy") === "true");
      }

      updateOnboardingSummary(form, {
        hasPlan: hasPlan,
        mode: mode,
        kind: kind,
        sslAvailable: sslAvailable,
        createChecked: createChecked,
        normalizedDomain: normalizedDomain,
        allowTLS: allowTLS,
        sslChecked: Boolean(sslInput && sslInput.checked),
        subscriptionName: nameInput ? nameInput.value.trim() : "",
        planDataset: ds,
        planLabel: hasPlan && option ? (option.textContent || "").trim() : "",
        phpValue: usesPHP ? phpVersion : "Not applicable"
      });
    });
  }

  function hostingLabel(kind) {
    return {node:"Node.js",python:"Python",php:"PHP website",static:"Static HTML",wordpress:"WordPress",git:"Git",laravel:"Laravel",mail:"Mail only",dns:"DNS only",alias:"Alias",forward:"Forwarding"}[kind];
  }

  function reviewHosting(form, submit) {
    if (!form.elements || !form.elements.website_type) return submit(form);
    var button = form.querySelector('button[type="submit"]');
    if (!button || button.disabled || form.dataset.npReviewing) return;
    var fields = form.elements;
    var sub = fields.subscription_id;
    var owner = sub ? (selectedOption(sub) || sub).dataset.owner :
      (fields.customer_mode.value === "new" ? fields.customer_email.value : selectedOption(fields.customer_id).textContent.trim()) +
      " · " + selectedOption(fields.plan_id).textContent.trim();
    var kind = fields.website_type.value;
    var label = hostingLabel(kind);
    var details = [owner];
    if (fields.create_site && !fields.create_site.checked) {
      details.push("Create " + fields.subscription_name.value + " without a website.");
    } else {
      details.push(label + " · " + normalizeOnboardingDomain(fields.domain.value));
      if (["php", "wordpress", "git", "laravel"].includes(kind)) {
        var version = (fields.php_version && !fields.php_version.disabled && fields.php_version.value) ||
          (sub ? (selectedOption(sub) || sub).dataset.defaultVersion : selectedOption(fields.plan_id).dataset.defaultPhp);
        if (version) details.push("PHP " + version);
      }
      if (kind === "php" && fields.source) details.push("Source · " + selectedOption(fields.source).textContent.trim());
      if (kind === "static" && fields.spa && fields.spa.checked) details.push("Send unmatched routes to index.html.");
      if (fields.destination) details.push("Destination · " + fields.destination.value);
      if (fields.admin_email && kind === "wordpress") details.push("Administrator · " + fields.admin_email.value + ". Uses one WordPress slot and one database.");
      if (fields.secure_with_ssl) details.push("Publish the web records at your DNS provider. Existing external mail records stay unchanged.");
      if (fields.include_www && fields.include_www.checked) details.push("Redirect www.");
      if (fields.secure_with_ssl) details.push(fields.secure_with_ssl.checked ? "Request SSL once DNS points here." : "No SSL request.");
      if (kind === "node" || kind === "python") details.push("Upload and verify the application after hosting is ready.");
      if (sub) {
        var limits = (selectedOption(sub) || sub).dataset;
        details.push(limits.sitesUsed + " of " + (limits.maxSites === "-1" ? "unlimited" : limits.maxSites) + " domains used.");
      }
    }
    form.dataset.npReviewing = "true";
    askConfirmation(details.join(" • "), button, button).then(function (approved) {
      delete form.dataset.npReviewing;
      if (approved && form.isConnected && !button.disabled) submit(form);
    });
  }

  async function submitOnboardingForm(form) {
    if (!form || (form.getAttribute && form.getAttribute("aria-busy") === "true")) return;
    var domainInput = form.querySelector && form.querySelector("[data-np-onboarding-domain]");
    var createSite = form.querySelector && form.querySelector("[data-np-create-first-site]");
    if (domainInput && createSite && createSite.checked) {
      domainInput.value = normalizeOnboardingDomain(domainInput.value);
      updateOnboarding(form);
    }
    var errorEl = form.querySelector ? form.querySelector("[data-np-onboarding-error]") : null;
    if (errorEl) {
      errorEl.hidden = true;
      errorEl.textContent = "";
    }
    var body = new URLSearchParams(new FormData(form));
    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    if (window.NakpanelUI && typeof window.NakpanelUI.setBusy === "function") window.NakpanelUI.setBusy(form, true);
    else setFormBusy(form, true);
    var navigated = false;
    try {
      var response = await fetchFn(form.action, {
        method: "POST",
        body: body,
        headers: {
          Accept: "application/json",
          "X-Nakpanel-SPA": "true"
        },
        signal: lifetime(form)
      });
      var payload = response && typeof response.json === "function" ? await response.json() : null;
      if ((response && response.ok === false) || !payload || payload.ok === false) {
        throw new Error((payload && (payload.error || payload.message)) || "Could not create subscription.");
      }
      clearSensitiveInputs(form);
      if (payload.admin_password) {
        var section = document.createElement("section");
        section.className = "np-panel np-form";
        var title = document.createElement("h2");
        title.textContent = "Save your WordPress login";
        title.tabIndex = -1;
        var label = document.createElement("label");
        label.textContent = payload.admin_user + " · One-time password";
        var secret = document.createElement("input");
        secret.readOnly = true;
        secret.autocomplete = "off";
        secret.setAttribute("data-np-generated-password", "");
        secret.value = payload.admin_password;
        label.appendChild(secret);
        var link = document.createElement("a");
        link.className = "np-primary-link";
        link.href = payload.redirect;
        link.textContent = "I saved the login · View website setup";
        section.append(title, label, link);
        var drawer = form.closest("dialog");
        form.replaceWith(section);
        if (drawer) drawer.addEventListener("close", function () {
          secret.value = "";
          window.location.assign(payload.redirect);
        }, { once: true });
        navigated = true;
        title.focus();
        return;
      }
      var dialog = form.closest && form.closest("dialog");
      if (dialog && dialog.open) closeDialog(dialog);
      showToastNotice(payload.notice || "Subscription created.", payload.warning ? "warning" : "success");
      if (payload.redirect) {
        if (window.NakpanelUI && typeof window.NakpanelUI.navigate === "function") {
          navigated = true;
          window.NakpanelUI.navigate(payload.redirect);
        } else if (window.location && typeof window.location.assign === "function") {
          navigated = true;
          window.location.assign(payload.redirect);
        }
      }
    } catch (error) {
      if (error && error.name === "AbortError") return;
      var message = (error && error.message) || "Could not create subscription.";
      var openModal = form.closest && form.closest("dialog[open]");
      if (openModal) {
        var drawerBody = openModal.querySelector ? openModal.querySelector(".np-drawer-body") : null;
        if (!drawerBody && form.querySelector) drawerBody = form.querySelector(".np-drawer-body");
        if (drawerBody && "scrollTop" in drawerBody) drawerBody.scrollTop = 0;
      }
      if (errorEl) {
        errorEl.textContent = message;
        errorEl.hidden = false;
        if (typeof errorEl.focus === "function") {
          if (typeof errorEl.setAttribute === "function") errorEl.setAttribute("tabindex", "-1");
          errorEl.focus({ preventScroll: true });
        }
      }
      if (!openModal) {
        showToastNotice(message, "error");
      }
    } finally {
      if (!navigated) {
        if (window.NakpanelUI && typeof window.NakpanelUI.setBusy === "function") window.NakpanelUI.setBusy(form, false);
        else setFormBusy(form, false);
      }
    }
  }

  function updateBulkForm(form) {
    if (!form) return;
    var checks = form.querySelectorAll("[data-np-bulk-check]");
    var selected = form.querySelectorAll("[data-np-bulk-check]:checked").length;
    var all = form.querySelector("[data-np-bulk-all]");
    var count = form.querySelector("[data-np-bulk-count]");
    if (all) {
      all.checked = checks.length > 0 && selected === checks.length;
      all.indeterminate = selected > 0 && selected < checks.length;
    }
    if (count) count.textContent = selected + " selected";
    each('button[type="submit"]', form, function (button) {
      if (button.form === form) button.disabled = selected === 0;
    });
	if (form.matches("[data-np-subscription-bulk]")) {
	  var providers = {};
	  each("[data-np-bulk-check]:checked", form, function (input) {
	    var row = input.closest("[data-np-subscription-row]");
	    if (row) providers[row.getAttribute("data-provider-id") || "0"] = true;
	  });
	  var sameProvider = Object.keys(providers).length <= 1;
	  each('button[formaction="/subscriptions/bulk-plan"],button[formaction="/subscriptions/bulk-subscriber"]', form, function (button) {
	    button.disabled = selected === 0 || !sameProvider;
	  });
	  var warning = form.querySelector("[data-np-provider-warning]");
	  if (warning) warning.textContent = sameProvider ? "" : "Select subscriptions from one provider at a time.";
	  var bulkMenu = form.querySelector("[data-np-bulk-menu]");
	  if (bulkMenu) {
	    var enabled = selected > 0;
	    bulkMenu.dataset.enabled = enabled ? "true" : "false";
	    var bulkSummary = bulkMenu.querySelector("summary");
	    if (bulkSummary) bulkSummary.setAttribute("aria-disabled", enabled ? "false" : "true");
	    if (!enabled) bulkMenu.open = false;
	  }
	}
  }

  function searchKindLabel(kind) {
    var labels = {site: "Website", customer: "Customer", subscription: "Subscription", database: "Database", mail_domain: "Mail domain", mailbox: "Mailbox"};
    return Object.prototype.hasOwnProperty.call(labels, kind) ? labels[kind] : "Resource";
  }

  function renderSearch(results) {
    var panel = document.querySelector("[data-np-search-results]");
    if (!panel) return;
    panel.replaceChildren();
    if (!results.length) {
      var empty = document.createElement("p");
      empty.textContent = "No matching resources";
      panel.appendChild(empty);
    } else {
      results.forEach(function (result) {
        var link = document.createElement("a");
        link.href = result.url;
        var label = document.createElement("strong");
        label.textContent = result.label;
        var detail = document.createElement("span");
        detail.textContent = searchKindLabel(result.kind) + " · " + result.detail;
        link.append(label, detail);
        panel.appendChild(link);
      });
    }
    panel.hidden = false;
  }

  var searchTimer = 0;
  function runSearch(value) {
    window.clearTimeout(searchTimer);
    var panel = document.querySelector("[data-np-search-results]");
    if (!panel) return;
    if (!value.trim()) { if (panel) panel.hidden = true; return; }
    searchTimer = later(panel, function () {
      fetch("/search?q=" + encodeURIComponent(value.trim()), { credentials: "same-origin", signal:lifetime(panel) })
        .then(function (response) { return response.json(); })
        .then(function (data) { if (!lifetime(panel).aborted && panel.isConnected) renderSearch(data.results || []); })
        .catch(function () { if (panel.isConnected) renderSearch([]); });
    }, 180);
  }

  function filterSettings(value) {
    var page = document.querySelector(".np-settings-page");
    if (!page) return;
    var query = (value || "").trim().toLowerCase();
    var visible = 0;
    each("[data-np-settings-category]", page, function (category) {
      var categoryVisible = 0;
      each("[data-np-settings-tool]", category, function (tool) {
        var content = (tool.textContent + " " + (tool.getAttribute("data-np-settings-keywords") || "")).toLowerCase();
        var matches = query.split(/\s+/).every(function (term) { return content.indexOf(term) !== -1; });
        tool.hidden = !matches;
        if (matches) {
          visible += 1;
          categoryVisible += 1;
        }
      });
      category.hidden = categoryVisible === 0;
    });
    var count = page.querySelector("[data-np-settings-result-count]");
    var empty = page.querySelector("[data-np-settings-empty]");
    if (count) count.textContent = visible + (query ? (visible === 1 ? " match" : " matches") : (visible === 1 ? " tool" : " tools"));
    if (empty) empty.hidden = visible !== 0;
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

  function loadServerInventory() {
    var target = document.querySelector("[data-np-settings-inventory]");
    if (!target || !window.fetch || document.querySelector('#np-confirmation-dialog[open]')) return Promise.resolve(false);
    var pageSignal = lifetime(target);
    var setText = function (selector, value) {
      each(selector, document, function (element) { element.textContent = value; });
    };
    return fetch("/tools-settings/inventory", { credentials: "same-origin", signal: pageSignal, headers: { "Accept": "application/json" } })
      .then(function (response) {
        if (pageSignal.aborted) return;
        return response.json().then(function (data) {
          if (pageSignal.aborted) return;
          if (!response.ok || !data.ok || !data.inventory) throw new Error("inventory unavailable");
          return data;
        });
      })
      .then(function (payload) {
        if (pageSignal.aborted) return;
        // Keep the selected form and its focus target mounted until confirmation closes.
        if (document.querySelector('#np-confirmation-dialog[open]')) return false;
        var inventory = payload.inventory;
        var cached = payload.cached === true;
        target.dataset.host = cached ? "" : (inventory.hostname || "");
        function formatBytes(value) {
          var bytes = Number(value || 0);
          if (value === 0) return "0 B";
          if (!bytes) return "Unknown";
          var units = ["B", "KB", "MB", "GB", "TB"];
          var index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
          return (bytes / Math.pow(1024, index)).toFixed(index > 2 ? 1 : 0) + " " + units[index];
        }
        var status = cached ? "stale" : (inventory.status || "unknown").toLowerCase();
        var statusClass = status === "healthy" ? "np-pill-ok" : (status === "warning" || status === "pending" ? "np-pill-pend" : (status === "critical" ? "np-pill-fail" : "np-pill-susp"));
        var state = document.querySelector("[data-np-server-inventory-state]");
        var checked = inventory.checked_at ? new Date(inventory.checked_at).toLocaleString(undefined, {dateStyle: "medium", timeStyle: "short"}) : "time unknown";
        if (state) { state.textContent = status; state.className = "np-pill " + statusClass; }
        setText("[data-np-server-inventory-copy]", (cached ? "Cached · " : "") + (inventory.hostname || "Host") + " · checked " + checked + (inventory.last_error ? " · " + inventory.last_error : ""));
        var time = inventory.time || {};
        var services = inventory.services || [];
        var serviceCount = services.length;
        var serviceFailed = services.filter(function (service) { return service.available && (service.active_state === "failed" || (service.result && service.result !== "success")); }).length;
        var serviceRunning = services.filter(function (service) { return service.available && service.active_state === "active" && (!service.result || service.result === "success"); }).length;
        var serviceUnavailable = services.filter(function (service) { return !service.available; }).length;
        setText("[data-np-service-running]", String(serviceRunning));
        setText("[data-np-service-stopped]", String(serviceCount - serviceFailed - serviceRunning - serviceUnavailable));
        var failures = document.querySelector("[data-np-service-failed]");
        if (failures) {
          failures.textContent = String(serviceFailed);
          failures.classList.toggle("has-failures", serviceFailed > 0);
        }
        setText("[data-np-service-unavailable]", String(serviceUnavailable));
        setText("[data-np-service-checked]", inventory.checked_at ? new Date(inventory.checked_at).toLocaleTimeString(undefined, {timeStyle: "short"}) : "Unknown");
        setText("[data-np-service-host]", inventory.hostname || "Host");
        setText("[data-np-focus-hostname]", inventory.hostname || "Unknown");
        setText("[data-np-focus-os]", inventory.operating_system || "Unknown");
        setText("[data-np-focus-kernel]", inventory.kernel || "Unknown");
        setText("[data-np-focus-architecture]", inventory.architecture || "Unknown");
        setText("[data-np-focus-time]", time.available ? (time.synchronized ? "Synchronized" : (time.sync_enabled ? "Not synchronized" : "Disabled")) : "Unknown");
        setText("[data-np-focus-zone]", time.available && time.timezone || "Unknown");
        var local = time.available && time.local_time;
        setText("[data-np-focus-local-time]", local && !local.startsWith("0001-") ? local.slice(0, 19).replace("T", " ") : "Unknown");
        var minutes = Math.floor(inventory.uptime_seconds / 60);
        setText("[data-np-focus-uptime]", inventory.uptime_seconds > 0 ? Math.floor(minutes / 1440) + "d " + Math.floor(minutes / 60) % 24 + "h " + (minutes % 60) + "m" : "Unknown");
        var load = inventory.load_average;
        setText("[data-np-focus-load]", load && load.length === 3 ? load.join(" · ") : "Unknown");
        var disk = (inventory.filesystems || []).find(function (fs) { return fs.mountpoint === "/"; });
        setText("[data-np-focus-disk]", disk && disk.total_bytes ? formatBytes(disk.available_bytes) + " available / " + formatBytes(disk.total_bytes) : "Unknown");
        setText("[data-np-focus-cpu]", inventory.cpu_count ? (inventory.cpu_count + " logical CPUs") : "Unknown");
        setText("[data-np-focus-memory]", inventory.memory && inventory.memory.total_bytes ? (formatBytes(inventory.memory.available_bytes) + " available / " + formatBytes(inventory.memory.total_bytes)) : "Unknown");

        var serviceList = document.querySelector("[data-np-focus-services]");
        if (serviceList) {
          var controllable = {
            "web": true, "dns": true, "mail": true,
            "php-8.3": true,
            "php-8.4": true, "php-8.5": true, "php-8.6": true
          };
          var groupDefinitions = [
            {id: "control", name: "Control plane", description: "Nakpanel application and privileged host agent.", icon: "settings"},
            {id: "hosting", name: "Hosting services", description: "Tenant-facing web, DNS, and mail services.", icon: "globe"},
            {id: "data", name: "Data & platform", description: "Database and host support services.", icon: "database"},
            {id: "php", name: "PHP runtimes", description: "Installed and discoverable PHP-FPM handlers.", icon: "file-code"},
            {id: "other", name: "Other services", description: "Additional allowlisted system services.", icon: "activity"}
          ];
          var grouped = {};
          groupDefinitions.forEach(function (group) { grouped[group.id] = []; });
          services.forEach(function (service) {
            var group = "other";
            if (service.id === "panel" || service.id === "agent") group = "control";
            else if (service.id === "web" || service.id === "dns" || service.id === "mail") group = "hosting";
            else if (service.id.indexOf("php-") === 0) group = "php";
            else if (["mariadb", "postgresql", "time_sync"].indexOf(service.id) !== -1) group = "data";
            grouped[group].push(service);
          });
          function serviceIcon(name) {
            var svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
            var use = document.createElementNS("http://www.w3.org/2000/svg", "use");
            svg.setAttribute("class", "np-icon");
            svg.setAttribute("viewBox", "0 0 24 24");
            svg.setAttribute("fill", "none");
            svg.setAttribute("stroke", "currentColor");
            svg.setAttribute("stroke-width", "2");
            svg.setAttribute("stroke-linecap", "round");
            svg.setAttribute("stroke-linejoin", "round");
            svg.setAttribute("aria-hidden", "true");
            use.setAttribute("href", "/assets/icons.svg#" + name);
            svg.appendChild(use);
            return svg;
          }
          function serviceState(service) {
            if (!service.available) return {label: "Unavailable", className: "np-pill-susp", row: "unavailable"};
            if (service.active_state === "failed" || (service.result && service.result !== "success")) return {label: "Failed", className: "np-pill-fail", row: "failed"};
            if (service.active_state === "active") return {label: service.sub_state === "running" ? "Running" : "Active", className: "np-pill-ok", row: "running"};
            return {label: "Stopped", className: "np-pill-pend", row: "stopped"};
          }
          function serviceIconName(service) {
            if (service.id === "web") return "globe";
            if (service.id === "dns") return "network";
            if (service.id === "mail") return "mail";
            if (service.id === "mariadb" || service.id === "postgresql") return "database";
            if (service.id.indexOf("php-") === 0) return "file-code";
            if (service.id === "panel" || service.id === "agent") return "settings";
            return "activity";
          }
          var firstLoad = !serviceList.querySelector("[data-np-service-id]");
          function hasFailure(group) {
            return grouped[group.id].some(function (service) { return serviceState(service).row === "failed"; });
          }
          groupDefinitions.sort(function (a, b) { return Number(hasFailure(b)) - Number(hasFailure(a)); });
          serviceList.replaceChildren();
          groupDefinitions.forEach(function (definition) {
            if (!grouped[definition.id].length) return;
            var section = document.createElement("section");
            section.className = "np-settings-service-group";
            section.setAttribute("aria-labelledby", "np-service-group-" + definition.id);
            var header = document.createElement("header");
            var headerIcon = document.createElement("span");
            headerIcon.className = "np-settings-category-icon";
            headerIcon.appendChild(serviceIcon(definition.icon));
            var headerCopy = document.createElement("div");
            var heading = document.createElement("h2");
            heading.id = "np-service-group-" + definition.id;
            heading.textContent = definition.name;
            var description = document.createElement("p");
            description.textContent = definition.description;
            headerCopy.append(heading, description);
            var count = document.createElement("span");
            count.className = "np-service-group-count";
            count.textContent = grouped[definition.id].length + (grouped[definition.id].length === 1 ? " service" : " services");
            header.append(headerIcon, headerCopy, count);
            var rows = document.createElement("div");
            rows.className = "np-settings-service-list";
            grouped[definition.id].forEach(function (service) {
              var state = serviceState(service);
              var row = document.createElement("article");
              row.className = "np-settings-service is-" + state.row;
              var identity = document.createElement("div");
              identity.className = "np-service-identity";
              var identityIcon = document.createElement("span");
              identityIcon.className = "np-service-icon";
              identityIcon.appendChild(serviceIcon(serviceIconName(service)));
              var identityCopy = document.createElement("div");
              var title = document.createElement("strong");
              title.textContent = service.display_name || service.id;
              var detail = document.createElement("small");
              detail.textContent = service.id;
              identityCopy.append(title, detail);
              identity.append(identityIcon, identityCopy);

              var metadata = document.createElement("dl");
              metadata.className = "np-service-metadata";
              [
                ["Startup", service.unit_file_state || "not installed"],
                ["PID", service.main_pid ? String(service.main_pid) : "—"],
                ["Memory", service.memory_bytes ? formatBytes(service.memory_bytes) : "—"]
              ].forEach(function (item) {
                var fact = document.createElement("div");
                var term = document.createElement("dt");
                var value = document.createElement("dd");
                term.textContent = item[0];
                value.textContent = item[1];
                fact.append(term, value);
                metadata.appendChild(fact);
              });

              var stateBlock = document.createElement("div");
              stateBlock.className = "np-service-state";
              var statePill = document.createElement("span");
              statePill.className = "np-pill " + state.className;
              statePill.textContent = state.label;
              stateBlock.appendChild(statePill);
              var detailParts = [];
              var substate = service.sub_state || service.active_state;
              if (service.available && substate && substate.toLowerCase() !== state.label.toLowerCase()) detailParts.push(substate);
              if (service.restart_count) detailParts.push(service.restart_count + (service.restart_count === 1 ? " restart" : " restarts"));
              if (detailParts.length) {
                var stateDetail = document.createElement("small");
                stateDetail.textContent = detailParts.join(" · ");
                stateBlock.appendChild(stateDetail);
              }

              row.dataset.npServiceId = service.id;
              row.id = "service-" + service.id;
              statePill.dataset.npServiceBaseClass = statePill.className;
              statePill.dataset.npServiceBaseText = statePill.textContent;
              statePill.setAttribute("data-np-service-state", "");
              var allowed = cached ? [] : window.NakpanelServices.serviceActions(service);
              var actionControl;
              if (controllable[service.id] && service.available && allowed.length) {
                actionControl = document.createElement("details");
                actionControl.className = "np-settings-service-menu";
                var summary = document.createElement("summary");
                summary.setAttribute("aria-label", "Actions for " + (service.display_name || service.id));
                summary.setAttribute("role", "button");
                summary.setAttribute("aria-expanded", "false");
                actionControl.addEventListener("toggle", function () { summary.setAttribute("aria-expanded", String(actionControl.open)); });
                summary.append(serviceIcon("ellipsis"), document.createTextNode("Actions"));
                var actions = document.createElement("form");
                actions.className = "np-settings-service-actions";
                actions.method = "post";
                actions.action = "/tools-settings/services/action";
                actions.setAttribute("data-np-service-form", "");
                actions.setAttribute("data-np-full-nav", "");
                var idInput = document.createElement("input");
                idInput.type = "hidden";
                idInput.name = "service_id";
                idInput.value = service.id;
                actions.appendChild(idInput);
                allowed.forEach(function (action) {
                  var button = document.createElement("button");
                  button.type = "submit";
                  button.name = "action";
                  button.value = action;
                  button.className = action === "stop" ? "np-service-action-danger" : "";
                  button.textContent = action.charAt(0).toUpperCase() + action.slice(1);
                  if (action === "restart" || action === "stop") {
                    button.setAttribute("data-np-confirm", (action === "restart" ? "Restart " : "Stop ") + (service.display_name || service.id) + "? Hosted workloads may be interrupted.");
                  }
                  actions.appendChild(button);
                });
                actionControl.append(summary, actions);
              } else {
                actionControl = document.createElement("span");
                actionControl.className = "np-service-readonly";
                actionControl.textContent = cached ? "Refresh to verify" : service.available ? "Status only" : "Not installed";
                actionControl.title = service.available ? "Service controls are limited to the supported hosting services. Other maintenance uses its dedicated workflow." : "This service is not installed on this host.";
              }
              row.append(identity, metadata, stateBlock, actionControl);
              rows.appendChild(row);
            });
            section.append(header, rows);
            serviceList.appendChild(section);
          });
          if (!serviceList.children.length) {
            var serviceEmpty = document.createElement("p");
            serviceEmpty.className = "np-empty";
            serviceEmpty.textContent = "No managed services were discovered.";
            serviceList.appendChild(serviceEmpty);
          }
          if (firstLoad && window.location.hash.startsWith("#service-")) {
            var destination = document.getElementById(window.location.hash.slice(1));
            if (destination && serviceList.contains(destination)) {
              destination.tabIndex = -1;
              destination.focus({preventScroll:true});
              destination.scrollIntoView({block:"center"});
            }
          }
          loadServiceOperations();
        }
        return !cached;
      })
      .catch(function () {
        if (pageSignal.aborted) return;
        var state = document.querySelector("[data-np-server-inventory-state]");
        if (state) { state.textContent = "unavailable"; state.className = "np-pill np-pill-fail"; }
        delete target.dataset.host;
        setText("[data-np-server-inventory-copy]", "Inventory unavailable. Check the server connection and try again.");
        var serviceList = document.querySelector("[data-np-focus-services]");
        if (serviceList) {
          serviceList.textContent = "Service inventory is unavailable. Refresh to try again.";
          setText("[data-np-service-host]", "Host unavailable");
          setText("[data-np-service-checked]", "Unknown");
          ["running", "stopped", "failed", "unavailable"].forEach(function (key) { setText("[data-np-service-" + key + "]", "—"); });
        }
        return false;
      });
  }

  function formStatus(form) {
    if (form.matches("[data-np-reauth-form]")) {
      if (form.querySelector) {
        var inlineStatus = form.querySelector("[data-np-reauth-status]");
        if (inlineStatus) return inlineStatus;
      }
      var scope = form.closest && form.closest(".np-settings-focus, dialog");
      if (scope && scope.querySelector) {
        var scopedStatus = scope.querySelector("[data-np-reauth-status]");
        if (scopedStatus) return scopedStatus;
      }
      return null;
    }
    return (form.querySelector && form.querySelector("[data-np-extension-status]")) || document.querySelector("[data-np-service-operation]");
  }

  function getServiceTracker() {
    var root = document.querySelector("[data-np-focus-services]");
    if (!root || !window.NakpanelServices) return null;
    if (serviceTrackerRoot === root) return serviceTracker;
    if (serviceTracker) serviceTracker.destroy();
    serviceTrackerRoot = root;
    serviceInventoryResult = "";
    serviceTracker = window.NakpanelServices.createServiceTracker({
      isCurrent: function () { return root.isConnected && document.querySelector("[data-np-focus-services]") === root; },
      load: function (signal, watchedTasks) {
        var url = new URL("/tools-settings/services/operations", window.location.origin);
        watchedTasks.forEach(function (id) { url.searchParams.append("task_id", String(id)); });
        return fetch(url, {signal: signal, headers: {Accept: "application/json"}}).then(function (response) {
          return response.json().then(function (payload) {
            if (!response.ok || !payload.ok || !Array.isArray(payload.operations)) {
              throw new Error(payload.error || "Service progress is unavailable");
            }
            return payload.operations;
          });
        });
      },
      render: renderServiceOperations,
      error: function () { var notice=document.querySelector("[data-np-service-operation]");if(notice){notice.hidden=false;notice.setAttribute("role","alert");notice.textContent="Service progress is unavailable. Check Tasks and refresh before trying the action again.";} }
    });
    var tracker=serviceTracker;
    lifetime(root).addEventListener("abort",function(){tracker.destroy();},{once:true});
    return tracker;
  }

  function loadServiceOperations() {
    var tracker=getServiceTracker();
    return tracker ? tracker.refresh() : Promise.resolve(false);
  }

  function renderServiceOperations(items) {
    var finished=[];
    each("[data-np-service-id]",serviceTrackerRoot,function(row){
      var operation=items.get(row.dataset.npServiceId),summary=row.querySelector(".np-settings-service-menu > summary"),pill=row.querySelector("[data-np-service-state]");
      var progress=row.querySelector("[data-np-service-progress]");
      if(!progress){progress=document.createElement("p");progress.className="np-service-progress";progress.setAttribute("data-np-service-progress","");progress.setAttribute("aria-live","polite");row.appendChild(progress);}
      var presentation=operation ? window.NakpanelServices.serviceProgress(operation) : null,busy=!!(presentation&&presentation.busy);
      row.dataset.npServiceBusy=String(busy);
      if(summary)summary.setAttribute("aria-disabled",String(busy));
      each(".np-settings-service-actions button",row,function(button){button.disabled=busy || button.form.getAttribute("aria-busy")==="true";});
      if(pill){pill.className=busy?"np-pill np-pill-"+presentation.tone:pill.dataset.npServiceBaseClass;pill.textContent=busy?presentation.label:pill.dataset.npServiceBaseText;}
      progress.hidden=!operation;
      if(!operation){delete progress.dataset.renderKey;return;}
      if(operation.status==="succeeded"||operation.status==="failed")finished.push(operation.operation_id+":"+operation.status);
      var renderKey=[operation.operation_id,operation.status,operation.stage,operation.task_id,operation.error].join("|");
      if(progress.dataset.renderKey===renderKey)return;
      progress.dataset.renderKey=renderKey;
      progress.replaceChildren();progress.dataset.tone=presentation.tone;
      var copy=document.createElement("span");copy.textContent=presentation.label+(operation.status==="unknown"?". The request may have been accepted. Check current state before trying again.":operation.error?". "+operation.error:"");progress.appendChild(copy);
      if(Number.isSafeInteger(operation.task_id)&&operation.task_id>0){var link=document.createElement("a");link.href="/activity?tab=tasks&task="+operation.task_id;link.textContent="View task";progress.appendChild(link);}
    });
    var resultKey=finished.sort().join("|");
    if(resultKey && resultKey!==serviceInventoryResult){
      var resultRoot=serviceTrackerRoot;
      serviceInventoryResult=resultKey;
      loadServerInventory().then(function(fresh){if(!fresh && serviceTrackerRoot===resultRoot && serviceInventoryResult===resultKey)serviceInventoryResult="";});
    }
  }

  function closeServiceMenus(except, restoreFocus) {
    each(".np-settings-service-menu[open]", document, function (menu) {
      if (menu === except) return;
      menu.open = false;
      var summary = menu.querySelector("summary");
      if (summary) {
        summary.setAttribute("aria-expanded", "false");
        if (restoreFocus) summary.focus();
      }
    });
  }

  function setFormBusy(form, busy) {
    if (window.NakpanelUI) { window.NakpanelUI.setBusy(form,busy); return; }
    each('button[type="submit"], input[type="submit"]', form, function (control) {
      control.disabled = busy;
    });
    form.setAttribute("aria-busy", busy ? "true" : "false");
  }

  function resetPasswordToggle(scope) {
    if (!scope) return;
    if (scope.querySelectorAll) {
      each("[data-np-toggle-password]", scope, function (btn) {
        if (typeof btn.setAttribute === "function") {
          btn.setAttribute("aria-pressed", "false");
          btn.setAttribute("title", "Show password");
          btn.setAttribute("aria-label", "Show password");
        }
      });
    } else if (scope.querySelector) {
      var singleBtn = scope.querySelector("[data-np-toggle-password]");
      if (singleBtn && typeof singleBtn.setAttribute === "function") {
        singleBtn.setAttribute("aria-pressed", "false");
        singleBtn.setAttribute("title", "Show password");
        singleBtn.setAttribute("aria-label", "Show password");
      }
    }
  }

  function clearSensitiveInputs(form) {
    if (!form || !form.querySelectorAll) return;
    each('input[type="password"], input[data-np-generated-password], input[data-np-sensitive], input[name="password"]', form, function (input) {
      input.value = "";
      if ("type" in input) input.type = "password";
    });
    resetPasswordToggle(form);
  }

  function pollServerOperation(operationID, status, onSuccess) {
    if (!operationID || !status || !window.fetch) return;
    var signal = lifetime(status);
    var attempts = 0;
    var terminal = {succeeded: true, failed: true, rolled_back: true, cancelled: true};
    function poll() {
      if (signal.aborted || status.isConnected === false) return;
      attempts += 1;
      fetch("/tools-settings/operations/" + encodeURIComponent(operationID), {
        credentials: "same-origin",
        headers: {"Accept": "application/json"}, signal: signal
      }).then(function (response) {
        return response.json().then(function (payload) {
          if (!response.ok || !payload.ok || !payload.operation) throw new Error(payload.error || "Operation status is unavailable");
          return payload.operation;
        });
      }).then(function (operation) {
        if (signal.aborted) return;
        var state = operation.status || "pending";
        status.hidden = false;
        status.textContent = operationID + " · " + state.replace(/_/g, " ") + (operation.error ? " · " + operation.error : "");
        status.setAttribute("role", state === "failed" ? "alert" : "status");
        if (state === "succeeded" && onSuccess) onSuccess();
        if (!terminal[state] && attempts < 40) later(status, poll, 1500);
        else if (!terminal[state]) status.textContent += ' · Automatic checking paused. Refresh this view to check progress; do not submit the operation again.';
      }).catch(function () {
        if (attempts < 10) later(status, poll, 2000);
      });
    }
    later(status, poll, 600);
  }

  function submitServerAdminForm(form, submitter) {
    if (form.isConnected === false || form.getAttribute('aria-busy') === 'true') return;
    var origin = form.closest && form.closest("#main-content") || form;
    var pageSignal = lifetime(origin);
    function currentPage() { return !pageSignal.aborted && origin.isConnected !== false; }
    var isReauthentication = form.matches("[data-np-reauth-form]");
    var isService = form.matches("[data-np-service-form]");
    var status = formStatus(form);
    var data = new FormData(form);
    if (submitter && submitter.name) data.set(submitter.name, submitter.value);
    var serviceID = isService ? data.get("service_id") : null;
    var tracker = isService ? getServiceTracker() : null;
    if(tracker)tracker.pending(serviceID,data.get("action"));
    setFormBusy(form, true);
    if (status) {
      status.hidden = false;
      status.setAttribute("role", "status");
      status.textContent = "Submitting operation...";
    }
    var transport = isReauthentication
      ? (typeof window !== "undefined" && typeof window.fetch === "function" ? window.fetch.bind(window) : fetch)
      : fetch;
    var body = typeof URLSearchParams === "function" ? new URLSearchParams(data) : data;
    transport(form.getAttribute("action") || form.action, {
      method: "POST",
      body: body,
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/x-www-form-urlencoded; charset=UTF-8",
        "X-Nakpanel-CSRF": csrfToken()
      }
    }).then(async function (response) {
      var payload = null;
      try {
        payload = await response.json();
      } catch (_) {}
      if (!response.ok || !payload || !payload.ok) {
        var error = new Error((payload && payload.error) || (isReauthentication ? "Password verification failed" : "Operation failed"));
        error.status = response.status;
        throw error;
      }
      return payload;
    }).then(function (payload) {
      if (!currentPage()) {
        if (isService) document.dispatchEvent(new CustomEvent("np:operations-refresh"));
        return;
      }
      var operationID = payload.operation_id || (payload.result && payload.result.operation_id);
      var onTwoFactorPage = isReauthentication && typeof document !== "undefined" &&
        document.body && document.body.dataset && document.body.dataset.npRoute === "account-2fa";
      var message = operationID ? "Service action queued. Follow progress in Tasks or the service row." : "Authentication refreshed for 10 minutes.";
      if (status) status.textContent = message;
      if (status && status.hasAttribute && status.hasAttribute("data-np-extension-status") && operationID) {
        status.textContent = "APCu change queued. Refresh the inventory after completion. ";
        if (payload.result && Number.isSafeInteger(payload.result.task_id) && payload.result.task_id > 0) {
          var taskLink = document.createElement("a");
          taskLink.href = "/activity?tab=tasks&task=" + payload.result.task_id;
          taskLink.textContent = "View task";
          status.appendChild(taskLink);
        }
      }
      if (onTwoFactorPage) {
        if (typeof refreshPage === "function") refreshPage();
        else if (typeof window !== "undefined" && window.location && typeof window.location.reload === "function") window.location.reload();
      } else if (isReauthentication) {
        var serviceNotice = document.querySelector("[data-np-service-operation]");
        if (serviceNotice) {
          serviceNotice.textContent = message + " Choose the service action to continue.";
          serviceNotice.setAttribute("role", "status");
        }
      } else if (isService) {
        if (tracker) {
          tracker.accept(serviceID, payload.result);
          tracker.refresh();
        }
        document.dispatchEvent(new CustomEvent("np:operations-refresh"));
      }
    }).catch(function (error) {
      if (!currentPage()) return;
      if(tracker){tracker.reject(serviceID,[400,401,403,404,405,409,413,415,422,428,429].indexOf(error.status)!==-1);tracker.refresh();}
      if(isService && error.status===428){var authorization=document.querySelector(".np-service-auth-details");if(authorization){authorization.open=true;var password=authorization.querySelector('input[type="password"]');if(password)password.focus();}}
      if (status) {
        status.hidden = false;
        status.setAttribute("role", "alert");
        status.textContent = error.message;
      }
    }).then(function () {
      clearSensitiveInputs(form);
      setFormBusy(form, false);
      if(tracker)tracker.render();
      if (isReauthentication && status && status.getAttribute("role") !== "alert") status.setAttribute("role", "status");
    });
  }

  function loadServerJournal(form) {
    var target = document.querySelector("[data-np-journal-entries]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-journal-filter]");
    if (!form) return;
    var status = document.querySelector("[data-np-journal-state]");
    var params = new URLSearchParams(new FormData(form));
    var request = target.dataset.request = String(Number(target.dataset.request || 0) + 1);
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 4, "Loading entries…");
    fetch("/tools-settings/journal?" + params.toString(), {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted || target.dataset.request !== request) return;
        if (!response.ok || !payload.ok || !payload.result) throw new Error(payload.error || "Journal is unavailable");
        return payload.result;
      });
    }).then(function (result) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      target.replaceChildren();
      (result.entries || []).forEach(function (entry) {
        var row = document.createElement("tr");
        [
          entry.timestamp ? new Date(entry.timestamp).toLocaleString() : "Unknown",
          entry.source_id || "unknown",
          String(entry.priority),
          entry.message || ""
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Time", "Source", "Priority", "Message"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) {
        var source = form.elements.source.selectedOptions[0].textContent;
        var range = form.elements.hours.selectedOptions[0].textContent.toLowerCase();
        replaceTableWithMessage(target, 4, "No entries for " + source + " in the " + range + ". Try a wider time window or a different source.");
      }
      if (status) status.textContent = logCount(result);
    }).catch(function (error) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      replaceTableWithMessage(target, 4, error.message || "Journal entries could not be loaded.");
    });
  }

  function logCount(result) {
    var count = (result.entries || []).length;
    return count ? count + (count === 1 ? " entry" : " entries") + (result.truncated ? " · Results truncated" : "") : "";
  }

  function renderServerUpdates(state, dryRun, inventoryID) {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target) return;
    var badge = document.querySelector("[data-np-update-state]");
    var summary = document.querySelector("[data-np-update-summary]");
    var packages = state.packages || [];
    var identity = document.querySelector('[data-np-update-install-form] input[name="inventory_id"]');
    if (identity) identity.value = inventoryID || "";
    var typedConfirmation = document.querySelector('[data-np-update-install-form] input[name="confirmation"]');
    if (typedConfirmation) typedConfirmation.value = "";
    var phpNotice = document.querySelector("[data-np-update-php]");
    var runtimeCount = packages.filter(function (item) { return !!item.maintenance; }).length;
    if (phpNotice) phpNotice.hidden = !runtimeCount;
    var lastRefresh = state.last_refresh_at ? new Date(state.last_refresh_at) : null;
    var indexAge = lastRefresh ? Date.now() - lastRefresh.getTime() : NaN;
    var repositoryFresh = !state.last_error && indexAge >= 0 && indexAge <= 24 * 60 * 60 * 1000;
    if (badge) {
      badge.textContent = packages.length ? "updates available" : (repositoryFresh ? "up to date" : "inventory stale");
      badge.className = "np-pill " + (packages.length ? "np-pill-pend" : (repositoryFresh ? "np-pill-ok" : "np-pill-susp"));
    }
    var setUpdateText = function (selector, value) {
      var element = document.querySelector(selector);
      if (element) element.textContent = value;
    };
    setUpdateText("[data-np-php-update-count]", runtimeCount + (runtimeCount === 1 ? " PHP package requires review" : " PHP packages require review"));
    setUpdateText("[data-np-update-security]", String(Number(state.security_count || 0)));
    setUpdateText("[data-np-update-standard]", String(Number(state.normal_count || 0)));
    setUpdateText("[data-np-update-reboot]", state.reboot_required ? "Required" : "Not required");
    setUpdateText("[data-np-update-freshness]", repositoryFresh ? "Current" : "Stale");
    var checked = state.checked_at ? new Date(state.checked_at) : null;
    var times = [];
    if (checked && !isNaN(checked.getTime())) times.push("Inventory checked " + checked.toLocaleString());
    times.push(lastRefresh && lastRefresh.getFullYear() > 1 ? "Repository data from " + lastRefresh.toLocaleString() : "Repository date unavailable");
    setUpdateText("[data-np-update-checked]", times.join(" · "));
    each("[data-np-update-list]", document, function (node) { node.hidden = !packages.length; });
    var eligible = packages.filter(function (item) { return item.name && !item.held && !item.maintenance; });
    target.dataset.eligible = String(eligible.length);
    var approval = document.querySelector("[data-np-update-approval]");
    if (approval) approval.hidden = !eligible.length;
    if (summary) {
      summary.textContent = eligible.length
        ? eligible.length + " eligible · " + (packages.length - eligible.length) + " excluded. Simulation covers all eligible packages."
        : packages.length ? "No packages can be installed through this form." : repositoryFresh ? "No package updates available." : "Refresh the server’s repository data to check for updates.";
      if (state.automatic_policy && state.automatic_policy !== "unknown") summary.textContent += " Automatic policy " + state.automatic_policy + ".";
    }
    target.replaceChildren();
    packages.forEach(function (item) {
      var row = document.createElement("tr");
      var updateClass = item.maintenance ? "runtime" : item.held ? "held" : (item.security ? "security" : "standard");
      row.dataset.updateName = (item.name || "").toLowerCase();
      row.dataset.updateClass = updateClass;
      var selectCell = document.createElement("td");
      selectCell.dataset.label = "Select";
      var select = document.createElement("input");
      select.type = "checkbox";
      select.name = "package_names";
      select.value = item.name || "";
      select.setAttribute("form", "np-update-install-form");
      select.setAttribute("aria-label", "Select " + (item.name || "package"));
      select.disabled = !item.name || item.held || !!item.maintenance;
      selectCell.appendChild(select);
      row.appendChild(selectCell);
      var packageCell = document.createElement("td");
      packageCell.dataset.label = "Package";
      var packageName = document.createElement("strong");
      packageName.textContent = item.name || "Unknown";
      packageCell.appendChild(packageName);
      if (item.origin) {
        var origin = document.createElement("small");
        origin.textContent = item.origin;
        packageCell.appendChild(document.createElement("br"));
        packageCell.appendChild(origin);
      }
      row.appendChild(packageCell);
      [item.current || "Not reported", item.candidate || "Not reported"].forEach(function (value, index) {
        var cell = document.createElement("td");
        cell.dataset.label = index === 0 ? "Current" : "Candidate";
        var code = document.createElement("code");
        code.textContent = value;
        cell.appendChild(code);
        row.appendChild(cell);
      });
      var classCell = document.createElement("td");
      classCell.dataset.label = "Class";
      var classPill = document.createElement("span");
      classPill.className = "np-update-class is-" + updateClass;
      classPill.textContent = item.maintenance ? item.maintenance : item.held ? "Held" : (item.security ? "Security" : "Standard");
      classCell.appendChild(classPill);
      row.appendChild(classCell);
      target.appendChild(row);
    });
    var operation = document.querySelector("[data-np-update-operation]");
    if (dryRun && operation) {
      operation.hidden = false;
      operation.textContent = "Simulation completed. No packages were installed.";
    } else if (operation) {
      operation.hidden = true;
      operation.textContent = "";
    }
    var securityOnly = document.querySelector('[data-np-update-install-form] input[name="security_only"]');
    if (securityOnly) {
      securityOnly.checked = false;
      securityOnly.disabled = !eligible.some(function (item) { return item.security; });
    }
    filterServerUpdates();
    updateInstallSelection();
  }

  function updateUpdateSelectAll() {
    var selectAll = document.querySelector("[data-np-update-select-all]");
    if (!selectAll) return;
    var visible = Array.prototype.filter.call(
      document.querySelectorAll('[data-np-update-packages] input[name="package_names"]:not(:disabled)'),
      function (input) { return !input.closest("tr").hidden; }
    );
    var selected = visible.filter(function (input) { return input.checked; }).length;
    selectAll.checked = visible.length > 0 && selected === visible.length;
    selectAll.indeterminate = selected > 0 && selected < visible.length;
    selectAll.disabled = visible.length === 0;
  }

  function filterServerUpdates() {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target) return;
    var search = document.querySelector("[data-np-update-search]");
    var filter = document.querySelector("[data-np-update-filter]");
    var query = search ? search.value.trim().toLowerCase() : "";
    var selectedClass = filter ? filter.value : "all";
    var visible = 0;
    each("tr[data-update-name]", target, function (row) {
      var matchesQuery = !query || row.dataset.updateName.indexOf(query) !== -1;
      var matchesClass = selectedClass === "all" || row.dataset.updateClass === selectedClass;
      row.hidden = !(matchesQuery && matchesClass);
      if (!row.hidden) visible += 1;
    });
    var count = document.querySelector("[data-np-update-visible-count]");
    if (count) count.textContent = visible + (visible === 1 ? " package shown" : " packages shown");
    var empty = document.querySelector("[data-np-update-empty]");
    if (empty) empty.hidden = visible !== 0 || !target.querySelector("tr[data-update-name]");
    updateUpdateSelectAll();
  }

  function updateInstallSelection() {
    var form = document.querySelector("[data-np-update-install-form]");
    var button = form && form.querySelector("[data-np-update-install]");
    if (!form || !button || form.getAttribute("aria-busy") === "true") return;
    var selected = Array.from(document.querySelectorAll('input[name="package_names"][form="np-update-install-form"]:checked:not(:disabled)'));
    var count = selected.length;
    var names = selected.map(function (input) { return input.value; }).join(", ");
    button.disabled = !count;
    form.querySelector("[data-np-update-selected-count]").textContent = count + (count === 1 ? " package selected" : " packages selected");
    form.querySelector("[data-np-update-review]").textContent = names || "Select packages above to review them here.";
    button.textContent = count ? "Install " + count + (count === 1 ? " update" : " updates") : "Install updates";
    button.setAttribute("data-np-confirm", "Install " + count + (count === 1 ? " package" : " packages") + " from your review? Services may restart.");
    updateUpdateSelectAll();
  }

  function loadServerUpdates(dryRun) {
    var target = document.querySelector("[data-np-update-packages]");
    if (!target || !window.fetch) return Promise.resolve(false);
    var pageSignal = lifetime(target);
    var operation = document.querySelector("[data-np-update-operation]");
    var button = document.querySelector("[data-np-update-dry-run]");
    var refresh = document.querySelector("[data-np-update-refresh]");
    var request = {
      method: dryRun ? "POST" : "GET",
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    };
    if (dryRun) request.headers["X-Nakpanel-CSRF"] = csrfToken();
    if (button) button.disabled = true;
    if (refresh) refresh.disabled = true;
    if (operation) { operation.hidden = false; operation.textContent = dryRun ? "Running package simulation..." : "Loading update inventory..."; }
    return fetch(dryRun ? "/tools-settings/updates/dry-run" : "/tools-settings/updates/inventory", request)
      .then(function (response) {
        if (pageSignal.aborted) return;
        return response.json().then(function (payload) {
          if (pageSignal.aborted) return;
          if (!response.ok || !payload.ok || (!payload.updates && !payload.operation_id)) throw new Error(payload.error || "Update inventory is unavailable");
          return payload;
        });
      })
      .then(function (payload) {
        if (pageSignal.aborted) return;
        if (payload.operation_id) {
          if (operation) {
            operation.hidden = false;
            operation.textContent = payload.operation_id + " · simulation queued";
          }
          pollServerOperation(payload.operation_id, operation, function () { loadServerUpdates(false); });
          return true;
        }
        renderServerUpdates(payload.updates, dryRun, payload.inventory_id);
        return true;
      })
      .catch(function (error) {
        if (pageSignal.aborted) return;
        if (operation) { operation.hidden = false; operation.textContent = error.message; }
        if (!dryRun) {
          target.dataset.eligible = "0";
          target.replaceChildren();
          each("[data-np-update-php], [data-np-update-approval], [data-np-update-list]", document, function (node) { node.hidden = true; });
          each("[data-np-update-security], [data-np-update-standard], [data-np-update-reboot], [data-np-update-freshness]", document, function (node) { node.textContent = "—"; });
          each("[data-np-update-summary], [data-np-update-checked]", document, function (node) { node.textContent = "Refresh the inventory to try again."; });
          filterServerUpdates();
          var security = document.querySelector('[data-np-update-install-form] input[name="security_only"]');
          if (security) security.disabled = true;
          updateInstallSelection();
        }
        var badge = document.querySelector("[data-np-update-state]");
        if (badge) { badge.textContent = "unavailable"; badge.className = "np-pill np-pill-fail"; }
        return false;
      })
      .then(function (success) {
        if (pageSignal.aborted) return;
        if (button) button.disabled = !(Number(target.dataset.eligible) > 0);
        if (refresh) refresh.disabled = false;
        return success;
      });
  }

  function loadMailStatus() {
    var status = document.querySelector("[data-np-mail-status]");
    if (!status || !window.fetch) return;
    var signal = lifetime(status);
    fetch("/mail/status", { credentials: "same-origin", signal: signal })
      .then(function (response) { return response.json().then(function (data) { if (!response.ok || !data.ok) throw new Error("status unavailable"); return data.status; }); })
      .then(function (data) {
        if (signal.aborted) return;
        var state = document.querySelector("[data-np-mail-state]");
        var version = document.querySelector("[data-np-mail-version]");
        var listeners = document.querySelector("[data-np-mail-listeners]");
        var queue = document.querySelector("[data-np-mail-queue]");
        var healthCopy = document.querySelector("[data-np-mail-health-copy]");
		var error = document.querySelector("[data-np-mail-status-error]");
        if (state) { state.textContent = data.state || "unknown"; state.className = "np-pill " + (data.state === "active" ? "np-pill-ok" : "np-pill-fail"); }
        if (version) version.textContent = data.version || data.state || "Unknown";
        if (listeners) listeners.textContent = (data.listeners || []).join(", ") || "None detected";
        if (queue) queue.textContent = String(data.total_queued || 0);
        if (healthCopy) healthCopy.textContent = data.state === "active" ? ((data.version || "Stalwart") + " responding") : (data.last_error || "Agent reported " + (data.state || "unknown"));
		if (error) { error.textContent = data.last_error || ""; error.hidden = !data.last_error; }
      })
      .catch(function () {
        if (signal.aborted) return;
        var state = document.querySelector("[data-np-mail-state]");
        var version = document.querySelector("[data-np-mail-version]");
        var healthCopy = document.querySelector("[data-np-mail-health-copy]");
        if (state) { state.textContent = "unavailable"; state.className = "np-pill np-pill-fail"; }
        if (version) version.textContent = "Status unavailable";
        if (healthCopy) healthCopy.textContent = "Agent status unavailable";
		var error = document.querySelector("[data-np-mail-status-error]");
		if (error) { error.textContent = "Could not read Stalwart status from the agent."; error.hidden = false; }
      });
  }

  function loadServerSecurity() {
    var state = document.querySelector("[data-np-security-state]");
    if (!state || !window.fetch) return;
    var pageSignal = lifetime(state);
    fetch("/tools-settings/security/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok || !payload.policy) throw new Error(payload.error || "Security inspection is unavailable");
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      var policy = payload.policy;
      var capabilities = payload.capabilities || {};
      var firewall = policy.firewall || {};
      var ssh = policy.ssh || {};
      var fail2ban = policy.fail2ban || {};
      state.textContent = capabilities.firewall_mutation ? "managed" : "read only";
      state.className = "np-pill " + (capabilities.firewall_mutation ? "np-pill-ok" : "np-pill-susp");
      var controls = document.querySelector("[data-np-security-controls]");
      if (controls) controls.hidden = !capabilities.fail2ban_mutation;
      var smtpWarning = document.querySelector("[data-np-security-smtp-warning]");
      if (smtpWarning) smtpWarning.hidden = !!payload.smtp_configured;
      var firewallCopy = document.querySelector("[data-np-security-firewall]");
      var inboundCopy = document.querySelector("[data-np-security-inbound]");
      var fail2banCopy = document.querySelector("[data-np-security-fail2ban]");
      var sshCopy = document.querySelector("[data-np-security-ssh]");
      var tlsCopy = document.querySelector("[data-np-security-tls]");
      if (firewallCopy) firewallCopy.textContent = firewall.enabled ? ((firewall.rules || []).length + " managed rules") : "Not enabled";
      if (inboundCopy) inboundCopy.textContent = firewall.default_inbound || "Unknown";
      if (fail2banCopy) fail2banCopy.textContent = fail2ban.enabled ? "Fail2ban enabled" : "Fail2ban disabled";
      if (sshCopy) sshCopy.textContent = ssh.port || "Unknown";
      function sshState(name, enabled) {
        var element = document.querySelector("[data-np-security-" + name + "]");
        if (element) element.textContent = typeof enabled !== "boolean" ? "Unknown" : (enabled ? "Enabled" : "Disabled");
      }
      sshState("root", ssh.permit_root_login);
      sshState("password", ssh.password_authentication);
      sshState("key", ssh.public_key_authentication);
      if (tlsCopy) tlsCopy.textContent = policy.tls && policy.tls.profile ? policy.tls.profile : "Unknown";
      loadSecurityBans();
    }).catch(function () {
      if (pageSignal.aborted) return;
      var bans = document.querySelector("[data-np-security-bans]");
      if (bans) replaceTableWithMessage(bans, 3, "Jail status is unavailable.");
      var fail2ban = document.querySelector("[data-np-security-fail2ban]");
      if (fail2ban) fail2ban.textContent = "Unknown";
      state.textContent = "unavailable";
      state.className = "np-pill np-pill-fail";
    });
  }

  async function securityAction(url, body, successMessage, confirmMessage) {
    var pageSignal = lifetime(document.querySelector('#main-content'));
    if (confirmMessage && !await askConfirmation(confirmMessage, document.activeElement)) return;
    if (pageSignal.aborted) return;
    var status = document.querySelector("[data-np-security-action-state]");
    fetch(url, {
      method: "POST",
      signal: pageSignal,
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/json",
        "X-Nakpanel-CSRF": csrfToken()
      },
      body: JSON.stringify(body || {})
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (response.status === 428) throw Object.assign(new Error("Recent authentication required"), {status: 428});
        if (!response.ok || !payload.ok) throw new Error(payload.error || "The security action failed.");
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      if (status) { status.setAttribute("role", "status"); status.textContent = successMessage || "Done."; status.hidden = false; }
      if (payload.operation_id && url === "/tools-settings/security/fail2ban") {
        pollServerOperation(payload.operation_id, status, loadServerSecurity);
      } else if (payload.operation_id) {
        trackSecurityOperation(payload.operation_id);
      } else {
        if (body && body.operation_id) document.querySelector("[data-np-security-op-form]").hidden = true;
        loadSecurityBans();
      }
    }).catch(function (err) {
      if (pageSignal.aborted) return;
      if (err && err.status === 428) {
        var authorization = document.querySelector("[data-np-security-controls] details");
        if (authorization) {
          authorization.open = true;
          authorization.querySelector("input").focus();
          err.message = "Confirm your administrator password, then choose the action again.";
        }
      }
      if (status) { status.setAttribute("role", "alert"); status.textContent = err && err.message ? err.message : "The security action failed."; status.hidden = false; }
    });
  }

  function trackSecurityOperation(operationID) {
    var form = document.querySelector("[data-np-security-op-form]");
    var copy = document.querySelector("[data-np-security-op-copy]");
    if (!form) return;
    form.hidden = false;
    var input = form.querySelector('input[name="operation_id"]');
    if (input) input.value = operationID;
    if (copy) copy.textContent = "Staged firewall operation " + operationID + " is awaiting confirmation. Unconfirmed changes auto-revert at the agent's rollback deadline.";
  }

  function loadSecurityBans() {
    var target = document.querySelector("[data-np-security-bans]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    fetch("/tools-settings/security/bans", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok) throw new Error(payload.error || "Ban list unavailable");
        return payload.bans || {};
      });
    }).then(function (bans) {
      if (pageSignal.aborted) return;
      target.replaceChildren();
      if (!bans.running) {
        replaceTableWithMessage(target, 3, "Fail2ban is not running on this server.");
        return;
      }
      var jails = bans.jails || [];
      if (!jails.length) {
        replaceTableWithMessage(target, 3, "Fail2ban is running with no managed jails yet.");
        return;
      }
      jails.forEach(function (jail) {
        var row = document.createElement("tr");
        var name = document.createElement("td");
        name.dataset.label = "Jail";
        name.textContent = jail.jail;
        row.appendChild(name);
        var list = document.createElement("td");
        list.dataset.label = "Banned addresses";
        list.textContent = (jail.banned || []).join(", ") || "None";
        row.appendChild(list);
        var actions = document.createElement("td");
        actions.dataset.label = "Actions";
        var controls = document.querySelector("[data-np-security-controls]");
        var addresses = controls && !controls.hidden ? (jail.banned || []) : [];
        if (!addresses.length) actions.textContent = "—";
        addresses.forEach(function (address) {
          var unban = document.createElement("button");
          unban.type = "button";
          unban.className = "np-secondary-button";
          unban.textContent = "Unban " + address;
          unban.addEventListener("click", function () {
            securityAction("/tools-settings/security/bans/unban", {jail_id: jail.jail, address: address}, address + " unbanned.", "Unban " + address + " from " + jail.jail + "?");
          });
          actions.appendChild(unban);
        });
        row.appendChild(actions);
        target.appendChild(row);
      });
    }).catch(function () {
      if (pageSignal.aborted) return;
      replaceTableWithMessage(target, 3, "Jail status is unavailable.");
    });
  }

  function bindSecurityControls(root) {
    var fail2banButton = root.querySelector("[data-np-security-fail2ban-defaults]");
    if (fail2banButton && claim(fail2banButton, "bindSecurityControls")) {
      fail2banButton.addEventListener("click", function () {
        securityAction("/tools-settings/security/fail2ban", {
          policy: {
            enabled: true,
            jails: [
              {id: "sshd", enabled: true, ban_time_seconds: 3600, find_time_seconds: 600, max_retry: 5},
              {id: "nakpanel-login", enabled: true, ban_time_seconds: 3600, find_time_seconds: 600, max_retry: 5}
            ]
          }
        }, "Fail2ban policy queued.", "Apply the default Fail2ban policy? SSH and panel logins will trigger a one-hour ban after five failures in ten minutes.");
      });
    }
    var confirmButton = root.querySelector("[data-np-security-op-confirm]");
    if (confirmButton && claim(confirmButton, "bindSecurityControls")) {
      confirmButton.addEventListener("click", function () {
        var input = root.querySelector('[data-np-security-op-form] input[name="operation_id"]');
        if (input && input.value) securityAction("/tools-settings/security/firewall/confirm", {operation_id: input.value}, "Firewall change confirmed.", "Confirm this firewall change and cancel automatic rollback?");
      });
    }
    var revertButton = root.querySelector("[data-np-security-op-revert]");
    if (revertButton && claim(revertButton, "bindSecurityControls")) {
      revertButton.addEventListener("click", function () {
        var input = root.querySelector('[data-np-security-op-form] input[name="operation_id"]');
        if (input && input.value) securityAction("/tools-settings/security/firewall/revert", {operation_id: input.value}, "Firewall change reverted.", "Revert this firewall change now?");
      });
    }
  }

  function remoteBackupPayload(f) {
    var s3 = f.kind === 's3';
    return {create_only:true, name:f.name, kind:f.kind, schedule_cron:f.frequency && f.frequency !== "custom" ? f.frequency : f.schedule_cron, retention_count:Number(f.retention_count),
      retention_days:Number(f.retention_days), include_mail_data:!!f.include_mail_data,
      settings:s3 ? {endpoint:f.endpoint, bucket:f.bucket, region:f.region, prefix:f.prefix} :
        {host:f.host, port:Number(f.port), path:f.path, username:f.username, host_key:f.host_key},
      credential:s3 ? {access_key:f.access_key, secret_key:f.secret_key} : {password:f.password}};
  }

  function loadServerBackups() {
    var state = document.querySelector("[data-np-backup-state]");
    if (!state || !window.fetch) return;
    var pageSignal = lifetime(state);
    var request = String(Number(state.dataset.request || 0) + 1);
    state.dataset.request = request;
    function current() { return !pageSignal.aborted && state.dataset.request === request; }
    var refresh = document.querySelector("[data-np-backup-refresh]");
    var init = document.querySelector("[data-np-backup-key-init]");
    var guidance = document.querySelector("[data-np-recovery-guidance]");
    if (refresh) refresh.disabled = true;
    if (init) init.disabled = true;
    fetch("/tools-settings/backups/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok) throw new Error(payload.error || "Server backups are unavailable");
        return payload;
      });
    }).then(function (payload) {
      if (!current()) return;
      state.textContent = payload.recovery_status || "Verification needed";
      state.className = "np-pill " + (payload.recovery_status === "Remote copy verified" ? "np-pill-ok" : "np-pill-pend");
      if (guidance) guidance.textContent = payload.recovery_guidance || "";
      if (init) init.disabled = init.hidden = payload.key_present !== false;
      var keyCopy = document.querySelector("[data-np-backup-key]");
      if (keyCopy) keyCopy.textContent = payload.key_present ? ("Present (fingerprint " + payload.key_fingerprint + ")") : "Not generated yet";
      var smtpWarning = document.querySelector("[data-np-backup-smtp-warning]");
      if (smtpWarning) smtpWarning.hidden = !!payload.smtp_configured;
      var destinations = payload.destinations || [];
      var backups = payload.backups || [];
      function backupTime(timestamp) {
        var date = new Date(timestamp);
        return timestamp && Number.isFinite(date.getTime()) ? date.toISOString().slice(0, 16).replace("T", " ") : "Unknown";
      }
      renderIncrementalSchedules(payload.incremental, backupTime);
      var schedules = {"0 2 * * *":"Daily at 02:00", "0 */6 * * *":"Every 6 hours", "0 2 * * 0":"Sunday at 02:00"};
      var labels = {active:"Verified", pending:"Queued", running:"Creating archive", uploading:"Uploading", verifying:"Verifying", failed:"Failed", deleting:"Deleting", delete_failed:"Removal failed"};
      function backupLabel(item) {
        if (item.status === "active" && !item.verified_at) return "Unverified";
        return labels[item.status] || item.status;
      }
      var feedback = document.querySelector("[data-np-backup-error]");
      if (feedback && feedback.dataset.job) {
        var job = backups.find(function (item) { return String(item.id) === feedback.dataset.job; });
        if (!job || !["pending","running","uploading","verifying"].includes(job.status)) {
          delete feedback.dataset.job;
          feedback.hidden = !job;
          feedback.textContent = job ? job.destination_name + " · " + backupLabel(job) : "";
          feedback.setAttribute("role",job && job.status === "failed" ? "alert" : "status");
        }
      }
      var countCopy = document.querySelector("[data-np-backup-destination-count]");
      if (countCopy) countCopy.textContent = String(destinations.length);
      var destRows = document.querySelector("[data-np-backup-destinations]");
      if (destRows) {
        destRows.replaceChildren();
        if (!destinations.length) {
          replaceTableWithMessage(destRows, 6, "No destinations configured yet.");
        }
        destinations.forEach(function (dest) {
          var row = document.createElement("tr");
          var schedule = schedules[dest.schedule_cron] || dest.schedule_cron || "";
          if (schedule && !/^(CRON_)?TZ=/.test(schedule)) schedule += " (server time)";
          if (dest.next_scheduled_at) schedule += " · " + (Date.parse(dest.next_scheduled_at) <= Date.now() ? "Due " : "Next ") + backupTime(dest.next_scheduled_at) + " UTC";
          [dest.name, dest.kind.toUpperCase() + (dest.include_mail_data ? " · Mail included" : " · Mail excluded"), dest.enabled ? schedule : "Paused",
            dest.retention_count + (dest.retention_count === 1 ? " copy" : " copies") + (dest.retention_days ? " · " + dest.retention_days + " days" : " · No age limit"),
            (dest.last_succeeded_at ? backupTime(dest.last_succeeded_at) : "Awaiting first backup") +
              (dest.last_error ? " · " + dest.last_error : "")
          ].forEach(function (value, i) {
            var cell = document.createElement("td");
            cell.dataset.label = ["Name","Storage","Schedule","Retention","Last verification (UTC)"][i];
            cell.textContent = value;
            row.appendChild(cell);
          });
          var actions = document.createElement("td");
          actions.dataset.label = "Actions";
          var runButton = document.createElement("button");
          runButton.type = "button";
          runButton.className = "np-secondary-button np-backup-run";
          var busy = backups.some(function (item) {
            return item.destination_name === dest.name && ["pending","running","uploading","verifying"].includes(item.status);
          });
          runButton.textContent = busy ? "In progress" : "Run now";
          runButton.setAttribute("aria-label", runButton.textContent + " · " + dest.name);
          runButton.disabled = !payload.key_present || busy;
          runButton.addEventListener("click", function () { backupAction("/tools-settings/backups/run", {destination: dest.name}, "Backup queued for " + dest.name + ". Refresh status to follow progress.",runButton); });
          var testButton = document.createElement("button");
          testButton.type = "button";
          testButton.className = "np-secondary-button";
          testButton.textContent = "Test";
          testButton.setAttribute("aria-label","Test connection · " + dest.name);
          testButton.addEventListener("click", function () { backupAction("/tools-settings/backups/destinations/test", {name: dest.name}, "Connection verified for " + dest.name + ". Run a backup to verify the archive.",testButton); });
          var group = document.createElement("div");
          group.className = "np-destination-actions";
          group.append(testButton, runButton);
          actions.appendChild(group);
          row.appendChild(actions);
          destRows.appendChild(row);
        });
      }
      var latestCopy = document.querySelector("[data-np-backup-latest]");
      if (latestCopy) latestCopy.textContent = backups.length ? (backupLabel(backups[0]) + " · " + (backups[0].destination_name || "Server") + " · " + backupTime(backups[0].created_at) + " UTC") : "No archives yet";
      var rows = document.querySelector("[data-np-backup-rows]");
      if (rows) {
        rows.replaceChildren();
        if (!backups.length) {
          replaceTableWithMessage(rows, 6, "No server backups recorded yet.");
        }
        backups.forEach(function (item) {
          var row = document.createElement("tr");
          [String(item.id), item.destination_name || "—", backupLabel(item), item.archive_name || "—",
            item.size_bytes ? (Math.round(item.size_bytes / 1048576) + " MiB") : "-",
            item.verified_at ? backupTime(item.verified_at) + (item.manifest && item.manifest.mail_included ? " · Mail pause " + item.manifest.stalwart_paused_ms + " ms" : "") : (item.status === "failed" ? (item.last_error || "Verification failed") : "Pending")
          ].forEach(function (value, i) {
            var cell = document.createElement("td");
            cell.dataset.label = ["ID","Destination","Status","Archive","Size","Verification (UTC)"][i];
            cell.textContent = value;
            row.appendChild(cell);
          });
          rows.appendChild(row);
        });
      }
    }).catch(function (err) {
      if (!current()) return;
      state.textContent = "Status unavailable";
      state.className = "np-pill np-pill-fail";
      if (init) init.hidden = init.disabled = true;
      if (guidance) guidance.textContent = (err.message || "Could not load backups.") + " Refresh status to retry.";
      var smtp = document.querySelector("[data-np-backup-smtp-warning]");
      if (smtp) smtp.hidden = true;
      ["key", "destination-count", "latest"].forEach(function (name) {
        var field = document.querySelector("[data-np-backup-" + name + "]");
        if (field) field.textContent = "Unavailable";
      });
      replaceTableWithMessage(document.querySelector("[data-np-backup-destinations]"),6,"Destinations unavailable.");
      replaceTableWithMessage(document.querySelector("[data-np-backup-rows]"),6,"Archive history unavailable.");
      renderIncrementalSchedules(null);
    }).finally(function () {
      if (current() && refresh) refresh.disabled = false;
    });
  }

  function renderIncrementalSchedules(schedules, backupTime) {
    var rows = document.querySelector("[data-np-incremental-rows]");
    if (!rows) return;
    if (!Array.isArray(schedules) || !schedules.length) {
      replaceTableWithMessage(rows, 5, Array.isArray(schedules) ? "No repositories registered yet." : "Could not read incremental schedules.");
      return;
    }
    rows.replaceChildren();
    schedules.forEach(function (item) {
      var row = document.createElement("tr");
      var labels = {waiting:"Waiting", running:"Verifying", verified:"Verified", failed:"Check operator log", blocked:"Plan or site blocked", capacity:"Limit reached"};
      var active = item.status === "running" && Date.parse(item.started_at) > Date.now()-7200000;
      var due = item.enabled && Date.parse(item.next_at) <= Date.now();
      var full = item.used_snapshots >= item.max_snapshots;
      var state = item.status === "running" && !active ? "Check stalled run" : labels[item.status];
      var timing = item.enabled ? (due ? "Due since " : "") + backupTime(item.next_at) : "Paused";
      var periods = {6:"Every 6 hours",24:"Daily",168:"Weekly"};
      var cells = [item.domain, item.storage.toUpperCase()+" · "+item.used_snapshots+" of "+item.max_snapshots+" snapshots · "+item.max_source_mb+" MiB per run",
        timing + (item.enabled ? " · "+periods[item.frequency_hours] : ""),
        (state || "Unknown") + (item.verified_at ? " · Last verified "+backupTime(item.verified_at) : ""), ""];
      cells.forEach(function(value, index) {
        var cell = document.createElement("td");
        cell.dataset.label = ["Website","Storage limits","Next run (UTC)","Restore verification (UTC)","Actions"][index];
        cell.textContent = value;
        row.appendChild(cell);
      });
      var controls = document.createElement("div");
      controls.className = "np-row-actions";
      row.lastElementChild.appendChild(controls);
      var select = document.createElement("select");
      select.setAttribute("aria-label","Frequency for "+item.domain);
      Object.keys(periods).forEach(function (v) {
        var option = document.createElement("option");
        option.value = v;
        option.textContent = periods[v];
        select.appendChild(option);
      });
      select.value = String(item.frequency_hours);
      function action(verb, label, message) {
        var button = document.createElement("button");
        button.type = "button";
        button.className = "np-secondary-button";
        button.textContent = label;
        button.setAttribute("aria-label",label+" for "+item.domain);
        button.addEventListener("click",function () {
          backupAction("/tools-settings/backups/incremental",{action:verb,site_id:item.site_id,revision:item.revision,frequency_hours:Number(select.value)},message+" "+item.domain+".",button);
        });
        controls.appendChild(button);
      }
      if (item.enabled) {
        if (!active && !due && !full) action("run","Run now","Backup requested for");
        action("pause","Pause","Schedule paused for");
      } else if (active || full) {
        controls.textContent = full ? "Review storage" : "Finishing current run";
      } else {
        controls.appendChild(select);
        action("enable","Enable","Schedule enabled for");
      }
      rows.appendChild(row);
    });
  }

  function requestBackupAuthorization() {
    var details = document.querySelector("[data-np-backup-auth]");
    if (!details) return;
    details.open = true;
    var notice = details.querySelector("[data-np-reauth-status]");
    if (notice) {
      notice.hidden = false;
      notice.setAttribute("role","status");
      notice.textContent = "Your authorization expired. Confirm your password, then retry the action.";
    }
    details.querySelector("input[type=password]").focus();
  }

  function backupAction(url, body, successMessage, trigger) {
    if (trigger && trigger.disabled) return;
    if (trigger) trigger.disabled = true;
    var error = document.querySelector(body.site_id ? "[data-np-incremental-status]" : "[data-np-backup-error]");
    var signal = lifetime(error || document.querySelector('#main-content'));
    if (error) {
      if (error.dataset) delete error.dataset.job;
      if (error.setAttribute) error.setAttribute("role","status");
      error.hidden = false;
      error.textContent = body.site_id ? "Updating schedule…" : body.name ? "Testing " + body.name + "…" : body.destination ? "Queuing backup…" : "Generating key…";
    }
    return fetch(url, {
      method: "POST",
      signal: signal,
      credentials: "same-origin",
      headers: {
        "Accept": "application/json",
        "Content-Type": "application/json",
        "X-Nakpanel-CSRF": csrfToken()
      },
      body: JSON.stringify(body || {})
    }).then(function (response) {
      return response.json().then(function (payload) {
        if (signal.aborted) return;
        if (!response.ok || !payload.ok) throw Object.assign(new Error(payload.error || "The backup action failed."), {status:response.status});
        return payload;
      });
    }).then(function (payload) {
      if (signal.aborted) return;
      if (payload.key) {
        var output = document.querySelector("[data-np-backup-key-output]");
        if (output) {
          var reveal = document.querySelector("[data-np-key-reveal]");
          output.textContent = payload.key;
          output.hidden = false;
          if (reveal) { reveal.hidden = false; output.focus(); }
          if (trigger) trigger.hidden = true;
        }
      }
      if (error) {
        if (payload.backup_id) error.dataset.job = String(payload.backup_id);
        error.textContent = successMessage || "Done.";
        error.hidden = !!payload.key;
      }
      if (!body.name) loadServerBackups();
    }).catch(function (err) {
      if (signal.aborted) return;
      if (err.status === 428) requestBackupAuthorization();
      if (error) {
        error.setAttribute("role","alert");
        error.textContent = err.status === 428 ? "Confirm your administrator password here, then retry." : err.message || "The backup action failed.";
        error.hidden = false;
      }
    }).finally(function () {
      if (!signal.aborted && trigger && !trigger.hidden) trigger.disabled = false;
    });
  }

  function bindBackupControls(root) {
    var refresh = root.querySelector('[data-np-backup-refresh]');
    if (refresh && claim(refresh, "refreshBackups")) refresh.addEventListener("click", loadServerBackups);
    var form = root.querySelector('[data-np-remote-storage]');
    if (form && claim(form, "remoteStorage")) {
      var kind = form.elements.kind;
      var frequency = form.elements.frequency;
      var cron = form.elements.schedule_cron;
      var message = form.querySelector('[data-storage-status]');
      var signal = lifetime(form);
      function update() {
        form.querySelector('[data-custom-cron]').hidden = cron.disabled = frequency.value !== "custom";
        form.querySelectorAll('[data-storage]').forEach(function (group) {
          group.hidden = group.disabled = group.dataset.storage !== kind.value;
        });
      }
      update();
      kind.addEventListener('change', update);
      frequency.addEventListener('change', update);
      form.addEventListener('submit', async function (event) {
        event.preventDefault();
        event.stopPropagation();
        var submit = form.querySelector('button[type=submit]');
        if (submit.disabled) return;
        var fields = Object.fromEntries(new FormData(form));
        var data = remoteBackupPayload(fields);
        submit.disabled = true;
        message.setAttribute("role","status");
        message.textContent = 'Saving schedule…';
        try {
          var response = await fetch(form.action, {method:'POST', credentials:'same-origin', signal:signal,
            headers:{Accept:'application/json','Content-Type':'application/json','X-Nakpanel-CSRF':csrfToken()},
            body:JSON.stringify(data)});
          var result = await response.json();
          if (signal.aborted) return;
          if (!response.ok || !result.ok) throw Object.assign(new Error(result.error || 'Could not save the schedule.'), {status:response.status});
          form.reset();
          update();
          message.textContent = 'Schedule saved for ' + data.name + '. Test the connection, then run a backup.';
          loadServerBackups();
        } catch (err) {
          if (!signal.aborted) {
            if (err.status === 428) requestBackupAuthorization();
            message.setAttribute("role","alert");
            message.textContent = err.status === 428 ? "Confirm your administrator password, re-enter your storage credentials and save again." : err.message;
          }
        } finally {
          form.querySelectorAll('input[type=password],[name=access_key]').forEach(function (input) { input.value = ''; });
          submit.disabled = false;
        }
      });
    }
    var keyButton = root.querySelector("[data-np-backup-key-init]");
    if (keyButton && claim(keyButton, "bindBackupControls")) {
      keyButton.addEventListener("click", async function () {
        var signal = lifetime(keyButton);
        if (keyButton.disabled || keyButton.hidden) return;
        var approved = await askConfirmation("You’ll see the key only once. Save it offline. You’ll need it for server recovery.",keyButton);
        if (!approved || signal.aborted || keyButton.hidden || keyButton.disabled) return;
        backupAction("/tools-settings/backups/key/init", {}, "Archive key generated.", keyButton);
      });
    }
    var hide = root.querySelector("[data-np-key-hide]");
    if (hide && claim(hide,"hideBackupKey")) {
      hide.addEventListener("click",function () {
        var output = root.querySelector("[data-np-backup-key-output]");
        output.textContent = "";
        output.hidden = true;
        root.querySelector("[data-np-key-reveal]").hidden = true;
        refresh.focus();
      });
    }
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

  function loadMailQueue(form) {
    var target = document.querySelector("[data-np-mail-queue-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-mail-queue-filter]");
    var status = document.querySelector("[data-np-mail-queue-state]");
    var params = form ? new URLSearchParams(new FormData(form)) : new URLSearchParams("limit=50");
    if (pageSignal.aborted) return;
    if (target.npQueueRead) target.npQueueRead.abort();
    var read = target.npQueueRead = new AbortController();
    function cancel() { read.abort(); }
    pageSignal.addEventListener("abort", cancel, {once: true});
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 6, "Loading queue metadata…");
    fetch("/tools-settings/mail/queue?" + params.toString(), {
      credentials: "same-origin", signal: read.signal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (read.signal.aborted) return;
      if (!response.ok || response.redirected) throw {status: response.redirected ? 401 : response.status};
      return response.json();
    }).then(function (payload) {
      if (read.signal.aborted) return;
      if (!payload || !payload.ok || !payload.queue || !Array.isArray(payload.queue.messages)) throw new Error("Missing queue metadata");
      var queue = payload.queue;
      target.replaceChildren();
      queue.messages.forEach(function (message) {
        var recipients = 0;
        (message.domains || []).forEach(function (domain) { recipients += (domain.recipients || []).length; });
        var row = document.createElement("tr");
        [
          message.id || "Unknown",
          message.return_path || "Envelope sender unavailable",
          message.state || "unknown",
          String(recipients),
          message.created_at ? new Date(message.created_at).toLocaleString() : "Unknown",
          String(message.size_bytes || 0) + " B"
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["ID", "Sender", "State", "Recipients", "Created", "Size"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) {
        var filtered = params.get("state") || params.get("older_than_minutes");
        var empty = filtered ? "No queued messages match these filters." : "The mail queue is empty.";
        replaceTableWithMessage(target, 6, queue.truncated ? "No matches in the first results. Narrow the filters." : empty);
      } else if (status) {
        status.textContent = queueSummary(queue);
      }
    }).catch(function (error) {
      if (read.signal.aborted) return;
      var failure = "Queue unavailable. Refresh the queue or check Mail server settings.";
      if (error.status === 400) failure = "Check the filters and refresh the queue.";
      if (error.status === 401) failure = "Sign in again to view the queue.";
      if (error.status === 403) failure = "Only administrators can view the queue.";
      if (error.status === 503 || error.status === 504) failure = "Queue temporarily unavailable. Wait a moment and refresh the queue.";
      if (status) status.textContent = failure;
      replaceTableWithMessage(target, 6, status ? "Queue metadata not loaded." : failure);
    }).finally(function () {
      pageSignal.removeEventListener("abort", cancel);
      if (!pageSignal.aborted && target.npQueueRead === read) delete target.npQueueRead;
    });
  }

  function queueSummary(queue) {
    var deferred = 0, oldest = Infinity;
    queue.messages.forEach(function (message) {
      if (message.state === "deferred") deferred++;
      var time = Date.parse(message.created_at);
      if (time > 0) oldest = Math.min(oldest, time);
    });
    var count = queue.messages.length;
    var summary = count + (count === 1 ? " message shown" : " messages shown") + " · " + deferred + " deferred";
    if (Number.isFinite(oldest)) {
      var age = Math.max(0, Math.floor((Date.now() - oldest) / 60000));
      summary += " · Oldest " + (age >= 60 ? Math.floor(age / 60) + " h" : age + " min");
    }
    return summary + (queue.truncated ? " · Results truncated" : "");
  }

  function loadMailLogs(form) {
    var target = document.querySelector("[data-np-mail-log-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    form = form || document.querySelector("[data-np-mail-log-filter]");
    var params = form ? new URLSearchParams(new FormData(form)) : new URLSearchParams("since_minutes=60&limit=100");
    var request = target.dataset.request = String(Number(target.dataset.request || 0) + 1);
    var status = document.querySelector("[data-np-mail-log-state]");
    if (status) status.textContent = "";
    replaceTableWithMessage(target, 3, "Loading delivery logs…");
    fetch("/tools-settings/mail/logs?" + params.toString(), {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted || target.dataset.request !== request) return;
        if (!response.ok || !payload.ok || !payload.logs) throw new Error(payload.error || "Mail logs are unavailable");
        return payload.logs;
      });
    }).then(function (logs) {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      target.replaceChildren();
      (logs.entries || []).forEach(function (entry) {
        var row = document.createElement("tr");
        [
          entry.timestamp ? new Date(entry.timestamp).toLocaleString() : "Unknown",
          String(entry.priority),
          entry.message || ""
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Time", "Priority", "Message"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        target.appendChild(row);
      });
      if (!target.children.length) replaceTableWithMessage(target, 3, "No delivery events in this time window.");
      if (status) status.textContent = logCount(logs);
    }).catch(function () {
      if (pageSignal.aborted || target.dataset.request !== request) return;
      replaceTableWithMessage(target, 3, "Mail logs could not be loaded.");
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

  function databaseActionForm(database) {
    var actions = document.getElementById("database-actions").content.cloneNode(true);
    var base = "/tools-settings/databases/" + database.id + "/";
    var trigger = actions.querySelector("[data-np-db-trigger]");
    var menu = actions.querySelector("[popover]");
    menu.id = "db-actions-" + database.id;
    trigger.setAttribute("popovertarget", menu.id);
    trigger.setAttribute("aria-label", "Actions for " + database.name);
    actions.querySelector("form").action = base + "check";
    actions.querySelector("form button").setAttribute("aria-label", "Check " + database.name);
    each("[data-np-db-edit]", menu, function (button) {
      button.addEventListener("click", function () {
        menu.hidePopover();
        var action = button.dataset.npDbEdit;
        var dialog = document.getElementById("db-edit-" + action);
        var form = dialog.querySelector("[data-np-database-form]");
        if (form.getAttribute("aria-busy") === "true") return;
        form.reset();
        form.action = base + action;
        dialog.querySelector("[data-np-db-target]").textContent =
          "Database " + database.name + " · Principal " + database.principal;
        dialog.querySelector("[data-np-operation-error]").hidden = true;
        openDialog(dialog.id, trigger);
      });
    });
    return actions;
  }

  function initDatabaseRefresh(root) {
    var panel = root && root.matches && root.matches('[data-np-domain-databases]') ? root : (root || document).querySelector('[data-np-domain-databases]');
    if (!panel || !claim(panel, 'database')) return;
    var signal = lifetime(panel);
    var attempts = 0;
    async function refresh() {
      if (signal.aborted || document.querySelector('[data-np-domain-databases]') !== panel) return;
      if (++attempts > 150) {
        var feedback = panel.querySelector('[data-np-db-feedback]');
        if (feedback) { feedback.hidden = false; feedback.textContent = 'Still processing. Refresh this page to check again; do not create a duplicate database.'; }
        return;
      }
      var pending = false;
      if (!document.hidden && !panel.querySelector('dialog[open]')) {
        try {
          var response = await fetch(panel.dataset.npDbStatusUrl, {credentials: 'same-origin', cache: 'no-store', headers: {'Accept': 'application/json'}, signal:signal});
          if (response.redirected || response.status === 401 || response.status === 403 || response.status === 404) {
            var feedback = panel.querySelector('[data-np-db-feedback]');
            if (feedback) {feedback.hidden=false;feedback.textContent='Status checks stopped. Refresh this page to check your session and database access.';}
            return;
          }
          if (!response.ok) throw new Error('Database status is temporarily unavailable.');
          var payload = await response.json();
          if (signal.aborted || document.querySelector('[data-np-domain-databases]') !== panel) return;
          var changed = false;
          (payload.databases || []).forEach(function(database) {
            var row = panel.querySelector('[data-np-db-id="'+database.id+'"]');
            if (!row || row.dataset.npDbState !== database.status) changed = true;
            var updating = database.credential_state === 'updating' || database.credential_state === 'unknown';
            if (updating || database.status === 'pending' || database.status === 'provisioning') pending = true;
            if (row) {
              each('.np-domain-db-actions button',row,function(button){button.disabled=updating;});
              var state = row.querySelector('.np-domain-db-state small');
              if (state && database.status === 'active') state.textContent=updating?'Updating credentials...':database.credential_state==='failed'?'Password change failed. Contact your provider.':'Ready to connect';
            }
          });
          if (changed) {await reloadDatabasePanel();return;}
        } catch (_) {pending=true;}
      } else {pending=true;}
      if (pending) later(panel, refresh, 2000);
    }
    later(panel, refresh, 600);
  }

  async function reloadDatabasePanel() {
    var panel = document.querySelector('[data-np-domain-databases]');
    if (!panel || panel.querySelector('dialog[open]')) return;
    var signal = lifetime(panel);
    var response = await fetch(window.location.href, {credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'},signal:signal});
    if (!response.ok || response.redirected) throw new Error('Refresh this page to see the latest database status.');
    var next = new DOMParser().parseFromString(await response.text(),'text/html').querySelector('[data-np-domain-databases]');
    if (!next) throw new Error('Refresh this page to see the latest database status.');
    if (!panel.isConnected || signal.aborted) return;
    if (window.NakpanelUI.lifecycle) window.NakpanelUI.lifecycle.unmount(panel);
    panel.replaceWith(next);
    if (window.NakpanelUI.lifecycle) window.NakpanelUI.lifecycle.mount(next);
    else initDatabaseRefresh(document);
  }

  async function submitDomainDatabase(form) {
    if (form.dataset.npSubmitting === 'true') return;
    var pageSignal = lifetime(document.querySelector('#main-content') || form);
    var error = form.querySelector('[data-np-db-form-error]');
    if (new URL(form.action).pathname === '/databases' && !form.querySelector('[name="idempotency_key"]')) {
      var requestKey = document.createElement('input');
      requestKey.type = 'hidden'; requestKey.name = 'idempotency_key'; requestKey.value = window.crypto.randomUUID();
      form.appendChild(requestKey);
    }
    var body = new URLSearchParams(new FormData(form));
    form.dataset.npSubmitting = 'true';
    setFormBusy(form,true);
    if (error) error.hidden = true;
    try {
      var response = await fetch(form.action,{method:'POST',credentials:'same-origin',body:body,headers:{'X-Nakpanel-SPA':'true','X-Nakpanel-CSRF':csrfToken(),'Accept':'application/json'},signal:pageSignal});
      var payload = await response.json();
      if (pageSignal.aborted) return;
      if (!response.ok || !payload.ok) throw new Error(payload.error || 'The database operation could not be completed.');
      var dialog = form.closest('dialog');
      if (dialog) closeDialog(dialog);
      clearSensitiveInputs(form);
      var refreshFailed = false;
      try {await reloadDatabasePanel();} catch (_) {refreshFailed = true;}
      if (pageSignal.aborted) return;
      var feedback = document.querySelector('[data-np-db-feedback]');
      if (feedback) {
        feedback.hidden=false;
        feedback.textContent=(payload.notice || 'Operation queued. Database status will update automatically.') +
          (refreshFailed ? ' The operation was accepted, but the list could not refresh. Refresh this page to check progress; do not submit again.' : '');
      }
    } catch (failure) {
      if (pageSignal.aborted) return;
      if (error) {error.hidden=false;error.textContent=failure.message;}
    } finally {form.dataset.npSubmitting='false';setFormBusy(form,false);}
  }

  function generateDatabasePassword() {
    var bytes = new Uint8Array(24);
    window.crypto.getRandomValues(bytes);
    return Array.from(bytes,function(value){return 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'[value & 63];}).join('');
  }

  function loadDatabaseAdmin() {
    var target = document.querySelector("[data-np-database-rows]");
    if (!target || !window.fetch) return;
    var pageSignal = lifetime(target);
    var state = document.querySelector("[data-np-database-state]");
    var summary = document.querySelector("[data-np-database-summary]");
    fetch("/tools-settings/databases/status", {
      credentials: "same-origin", signal: pageSignal,
      headers: {"Accept": "application/json"}
    }).then(function (response) {
      if (pageSignal.aborted) return;
      return response.json().then(function (payload) {
        if (pageSignal.aborted) return;
        if (!response.ok || !payload.ok || !payload.database_admin) throw new Error(payload.error || "Database administration is unavailable");
        return payload.database_admin;
      });
    }).then(function (snapshot) {
      if (pageSignal.aborted) return;
      var server = snapshot.server || {};
      if (state) {
        state.textContent = server.available ? "available" : "unavailable";
        state.className = "np-pill " + (server.available ? "np-pill-ok" : "np-pill-fail");
      }
      if (summary) summary.textContent = (server.engine || "MariaDB") + " " + (server.version || "") + " · " + String(server.connections || 0) + " connections · " + String(server.threads || 0) + " threads.";
      target.replaceChildren();
      (snapshot.databases || []).forEach(function (database) {
        var row = document.createElement("tr");
        [
          database.name || "Unknown",
          database.principal || "Unknown",
          database.status || "unknown",
          database.inspection_error || (database.database_exists && database.principal_exists ? "Database and principal present" : "Review required")
        ].forEach(function (value, index) {
          var cell = document.createElement("td");
          cell.dataset.label = ["Database", "Principal", "Tracked state", "Live state"][index];
          cell.textContent = value;
          row.appendChild(cell);
        });
        var actions = document.createElement("td");
        actions.dataset.label = "Actions";
        actions.appendChild(databaseActionForm(database));
        row.appendChild(actions);
        target.appendChild(row);
      });
      if (!target.children.length) replaceTableWithMessage(target, 5, "No MariaDB databases are tracked.");
      prepareForms(document);
    }).catch(function (error) {
      if (pageSignal.aborted) return;
      if (state) { state.textContent = "unavailable"; state.className = "np-pill np-pill-fail"; }
      if (summary) summary.textContent = error.message;
      replaceTableWithMessage(target, 5, "Database administration could not be loaded.");
    });
  }

  function submitPhase26Form(form, statusSelector, submitter) {
    if (form.getAttribute('aria-busy') === 'true') return;
    var status = document.querySelector(statusSelector);
    var dialog = form.closest("dialog");
    var errorNotice = dialog && dialog.querySelector("[data-np-operation-error]");
    if (errorNotice) errorNotice.hidden = true;
    var pageSignal = lifetime(form);
    var data = new URLSearchParams(new FormData(form));
    setFormBusy(form, true);
    if (status) { status.hidden = false; status.setAttribute("role", "status"); status.textContent = "Submitting guarded operation..."; }
    // A named "action" field shadows HTMLFormElement.action on the power form.
    fetch(form.getAttribute("action"), {
      method: "POST",
      body: data,
      credentials: "same-origin",
      headers: {"Accept": "application/json", "X-Nakpanel-CSRF": csrfToken()}
    }).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok || !payload.ok) throw new Error(payload.error || "Operation failed");
        return payload;
      });
    }).then(function (payload) {
      if (pageSignal.aborted) return;
      var operationID = payload.operation_id || (payload.result && payload.result.operation_id);
      if (status) status.textContent = operationID ? ("Queued as " + operationID + ".") : "Operation completed.";
      if (operationID) {
        pollServerOperation(operationID, status, form.matches("[data-np-database-form]") ? loadDatabaseAdmin : (form.matches("[data-np-update-install-form]") ? function () { loadServerUpdates(false); } : null));
      } else if (form.matches("[data-np-database-form]")) {
        later(form, loadDatabaseAdmin, 500);
      }
      if (dialog && dialog.open) closeDialog(dialog);
    }).catch(function (error) {
      if (pageSignal.aborted) return;
      if (error.status === 428 && form.matches("[data-np-update-install-form]")) {
        var authorization = form.closest("section").querySelector(".np-service-auth-details");
        authorization.open = true;
        authorization.querySelector("input").focus();
      }
      if (errorNotice && dialog.open) {
        errorNotice.hidden = false;
        errorNotice.textContent = error.message;
      }
      if (status) {
        status.setAttribute("role", "alert");
        status.textContent = error.message;
      }
    }).then(function () {
      if (pageSignal.aborted) return;
      clearSensitiveInputs(form);
      setFormBusy(form, false);
      updateInstallSelection();
    });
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
    var label = panel.dataset.npSetupKind === 'subdomain' ? 'Subdomain' : 'Website';
    var titles = {pending:label + ' setup',ready:label + ' ready',failed:'Website created; setup needs attention',attention:'Setup needs attention',timeout:'Setup continues in background'};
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
    if (view) view.href = base + '?tab=overview';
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

  function submitSite(form) {
    var pageSignal = window.NakpanelUI && window.NakpanelUI.lifecycle ? lifetime(form) : null;
    if (form.dataset.npSubmitting === 'true') return;
    var subdomain = form.matches('[data-np-create-subdomain-form]'), confirmedRejection = false;
    form.dataset.npSubmitting = 'true';
    var submit = form.querySelector("[data-np-create-submit]");
    var gate = form.querySelector("[data-np-customer-gate], [data-np-subdomain-gate]");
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
        if (!response.ok || !data || !data.ok) throw new Error(data && data.error ? data.error : "Website setup could not start. Refresh the page and retry.");
        return data;
      });
    }).then(function (data) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      {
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
        if (gate) { gate.textContent = 'Creation was accepted, but setup status is unavailable. Check Websites before trying again.'; gate.classList.add('is-blocked'); }
        var existing = form.querySelector('[data-np-subdomain-check-existing]');
        if (existing) existing.hidden = false;
        setFormBusy(form, false);
        if (submit) submit.disabled = true;
        return;
      }
    }).catch(function (error) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      if ([400,401,403,404,409,422,429].indexOf(error.status) !== -1) confirmedRejection = true;
      var uncertain = !confirmedRejection;
      if (gate) { gate.textContent = uncertain ? 'The creation result could not be confirmed. Check Websites before trying again; setup may already be running.' : error.message; gate.classList.add("is-blocked"); }
      var existing = form.querySelector('[data-np-subdomain-check-existing]');
      if (existing) existing.hidden = !uncertain;
      setFormBusy(form, false);
      if (submit) submit.disabled = uncertain;
      form.dataset.npSubmitting = uncertain ? "true" : "false";
    });
  }

  // Keep only non-secret common fields for a single hosting-type navigation.
  // Scope the handoff to the destination so support sessions never cross over.
  var pendingHostingChoice;
  function mountHostingChoice(form) {
    var page = form.closest('.np-v2-create');
    var previous = pendingHostingChoice;
    pendingHostingChoice = null;
    if (previous && previous.href === window.location.href && previous.expires > Date.now()) {
      var subscription = form.elements.subscription_id;
      if (subscription && subscription.tagName === 'SELECT' && Array.from(subscription.options).some(function (option) { return option.value === previous.id; })) {
        subscription.value = previous.id;
      }
      if (subscription && subscription.value === previous.id) {
        form.elements.domain.value = previous.domain;
        if (form.elements.include_www) form.elements.include_www.checked = previous.www;
        if (form.elements.secure_with_ssl && previous.ssl !== undefined) {
          form.elements.secure_with_ssl.checked = previous.ssl;
          form.elements.secure_with_ssl.dataset.npSslPreference = String(previous.ssl);
        }
      }
    }
    updateV2CreateGate(form);
    if (!page) return;
    page.addEventListener('click', function (event) {
      var link = event.target.closest('a.np-v2-type');
      if (!link || event.defaultPrevented || event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      var fields = form.elements;
      pendingHostingChoice = {
        href: link.href, expires: Date.now() + 15000, id: fields.subscription_id.value,
        domain: fields.domain.value, www: !!(fields.include_www && fields.include_www.checked),
        ssl: fields.secure_with_ssl && !fields.secure_with_ssl.disabled ? fields.secure_with_ssl.checked : undefined
      };
    });
  }

  function updateV2CreateGate(form) {
    if (!form) return;
	if (form.dataset.npSubmitting === 'true') return;
	updateCreationSSLChoice(form);
    var control = form.querySelector("[data-np-v2-subscription]");
    var selected = control && control.tagName === "SELECT" ? control.selectedOptions[0] : control;
    var used = selected ? parseInt(selected.dataset.sitesUsed || "0", 10) : 0;
    var max = selected ? parseInt(selected.dataset.maxSites || "-1", 10) : 0;
    var blocked = !selected || (max >= 0 && used >= max);
    var gate = form.querySelector("[data-np-v2-create-gate]");
    var submit = form.querySelector("[data-np-v2-create-submit]");
    var message = blocked ? "This subscription cannot add another domain." : "";
    var kind = form.querySelector('[name="website_type"]');
    if (!blocked && kind && selected.dataset.websiteBlocks) {
      var source = form.querySelector('[name="source"]');
      var rule = kind.value === "php" && source && source.value === "git" ? "git" : kind.value;
      message = JSON.parse(selected.dataset.websiteBlocks)[rule] || "";
      blocked = Boolean(message);
    }
    if (!blocked && kind && kind.value === 'dns'  && selected.dataset.allowDns === 'false') {
      blocked = true;
      message = 'DNS management is disabled for this subscription.';
    }
    if (!blocked && kind && kind.value === 'mail' && selected.dataset.allowMail === 'false') {
      blocked = true;
      message = 'Mailboxes are unavailable for this subscription.';
    }
    var php = form.querySelector('[data-np-creation-php]');
    if (php && selected) {
      var allowed = (selected.dataset.phpVersions || '').split(',');
      var current = php.value;
      Array.from(php.options).forEach(function (option) {
        if (option.value) option.disabled = option.hidden = !allowed.includes(option.value);
      });
      var requested = php.dataset && php.dataset.npMigrationPhp;
      if (!allowed.includes(current)) php.value = '';
      if (requested && !php.value) {
        if (allowed.includes(requested)) php.value = requested;
        if (!php.value && !blocked) {
          blocked = true;
          message = 'PHP ' + requested + ' is unavailable here. Choose a compatible subscription or explicitly select another PHP version.';
        }
      }
      php.options[0].textContent = selected.dataset.defaultVersion ? 'Subscription default (' + selected.dataset.defaultVersion + ')' : 'Subscription default';
    }
    var alias = form.querySelector("[data-np-alias-target]");
    if (alias && selected) {
      var available = false;
      Array.from(alias.options).forEach(function (option) {
        if (!option.value) return;
        option.disabled = option.hidden = option.dataset.subscription !== selected.value;
        if (option.disabled && option.selected) alias.value = "";
        if (!option.disabled) available = true;
      });
      if (!blocked && selected.dataset.aliasFull === 'true') {
        blocked = true;
        message = 'This subscription has no domain alias slots left.';
      }
      if (!blocked && !available) {
        blocked = true;
        message = "Enable HTTPS on a website in this subscription before adding an alias.";
      }
    }
    var data = selected ? selected.dataset : {};
    if (!blocked && kind && ["php", "wordpress", "git", "laravel"].includes(kind.value) && !data.phpVersions) {
      blocked = true;
      message = "No installed PHP-FPM version is allowed by this subscription.";
    }
    updateHostingLinks(form, kind && kind.value, data.planId, (php && php.value) || data.defaultVersion);
    if (gate) gate.textContent = message;
    if (submit) submit.disabled = blocked;
  }

  function updateHostingLinks(form, kind, planID, version) {
    var links = form.querySelector("[data-np-setup-links]");
    if (!links) return;
    var plan = links.querySelector("[data-np-setup-plan]");
    var limits = links.querySelector("[data-np-setup-limits]");
    var components = links.querySelector("[data-np-setup-components]");
    var section = {wordpress:"wordpress", mail:"access", dns:"security", alias:"security", forward:"security"}[kind] || "applications";
    plan.hidden = limits.hidden = !/^[1-9][0-9]*$/.test(planID);
    if (!plan.hidden) {
      var base = "/service-plans/" + planID;
      plan.href = base + "?tab=services#plan-" + section;
      limits.href = base + "?tab=resources";
    } else {
      plan.removeAttribute("href");
      limits.removeAttribute("href");
    }
    var component = {node:"nodejs", python:"python", wordpress:"wp-cli", laravel:"composer"}[kind];
    if ((kind === "php" || kind === "git") && version) component = "runtime-" + version;
    components.href = "/tools-settings/components" + (component ? "#" + component : "");
  }

  function submitWebsiteV2(form) {
    var pageSignal = window.NakpanelUI && window.NakpanelUI.lifecycle ? lifetime(form) : null;
	if (form.dataset.npSubmitting === 'true') return;
	form.dataset.npSubmitting = 'true';
	var confirmedRejection = false;
    var submit = form.querySelector("[data-np-v2-create-submit]");
    var gate = form.querySelector("[data-np-v2-create-gate]");
    if (submit) submit.disabled = true;
    if (gate) { gate.textContent = "Creating website..."; gate.removeAttribute("role"); }
    return fetch(form.action, {
      method: "POST",
      body: new FormData(form),
      credentials: "same-origin",
      headers: { "X-Nakpanel-SPA": "true", "X-Nakpanel-CSRF": csrfToken() }
    }).then(function (response) {
		if (response.url && new URL(response.url).origin !== window.location.origin) throw new Error('The server returned a response outside this panel.');
		if (response.status === 401 || (response.redirected && response.url && new URL(response.url).pathname === '/login')) {
			confirmedRejection = true;
			throw new Error('Your session expired. Sign in again before creating this website.');
		}
		confirmedRejection = response.status >= 400 && response.status < 500;
      return response.json().then(function (data) {
        if (!response.ok || !data.ok) throw new Error(data.error || "Website setup could not start.");
        return data;
      });
    }).then(function (data) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      var page = form.closest(".np-v2-create");
      var result = page && page.querySelector("[data-np-v2-live-result]");
      if (!result) { window.location.assign(data.redirect || "/sites"); return; }
      var title = result.querySelector("[data-np-v2-live-title]");
      var message = result.querySelector("[data-np-v2-live-message]");
      var link = result.querySelector("[data-np-v2-live-redirect]");
      var credential = result.querySelector("[data-np-v2-live-credential]");
      var passwordBlock = result.querySelector("[data-np-v2-live-password]");
      if (title) {
        var titles = {wordpress: 'WordPress setup started', dns: 'DNS setup started', mail: 'Mail setup started', alias: 'Domain alias setup started', forward: 'Forwarding setup started'};
        title.textContent = data.partial ? 'WordPress setup needs attention' : (titles[data.website_type] || 'Website setup started');
      }
      if (message) message.textContent = data.notice || "Website setup is underway.";
      if (link) link.href = data.setup_url || data.redirect || "/sites";
      if (credential && data.admin_user) {
        credential.hidden = false;
        var user = credential.querySelector("[data-np-v2-live-user]");
        if (user) user.textContent = data.admin_user;
        if (passwordBlock && data.admin_password) {
          passwordBlock.hidden = false;
          var password = passwordBlock.querySelector("[data-np-generated-password]");
          if (password) password.value = data.admin_password;
        }
      }
      var submittedPassword = form.querySelector('[name="admin_password"]');
      if (submittedPassword) submittedPassword.value = "";
      form.hidden = true;
      var choices = page.querySelector(".np-v2-type-list");
      if (choices) choices.hidden = true;
      result.hidden = false;
	  var panel = result.querySelector('[data-np-setup-tracker]');
	  if (panel && data.status_url) {
		panel.hidden = false;
		panel.dataset.npSetupHold = data.admin_password || data.partial ? 'true' : 'false';
		trackSiteSetup(panel, data);
	  }
      if (title) title.focus && title.focus();
      result.scrollIntoView({ block: "start" });
    }).catch(function (error) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
	  if ([400,401,403,404,409,422,429].indexOf(error.status) !== -1) confirmedRejection = true;
	  form.dataset.npSubmitting = confirmedRejection ? 'false' : 'true';
      updateV2CreateGate(form);
      if (gate) { gate.textContent = confirmedRejection ? (error.message || "Website setup could not start.") : 'Creation could not be confirmed. Check Websites before trying again; setup may already be running.'; gate.setAttribute("role", "alert"); }
      if (submit && !submit.disabled) submit.focus();
    });
  }

  function updateCreationSSLChoice(form) {
	var choice = form.querySelector('[data-np-ssl-choice]');
	if (!choice) return;
	var input = choice.querySelector('[data-np-create-ssl]');
	var subscription = form.querySelector('[name="subscription_id"]');
	var selected = subscription && subscription.tagName === 'SELECT' ? subscription.selectedOptions[0] : subscription;
	var allowed = (!subscription || (selected && selected.dataset.allowTls === 'true')) && choice.dataset.npSslAvailable === 'true';
	if (!allowed) { if (!input.disabled) input.dataset.npSslPreference = input.checked ? 'true' : 'false'; input.checked = false; }
	else if (input.disabled) input.checked = input.dataset.npSslPreference !== 'false';
	input.disabled = !allowed;
	var help = choice.querySelector('[data-np-ssl-help]');
	if (help) help.textContent = choice.dataset.npSslAvailable !== 'true' ? 'Free SSL is unavailable on this server.' : !allowed ? 'SSL is not included in this subscription.' : 'Automatic renewal and HTTPS redirect are enabled after the certificate is installed.';
  }

  function selectPlanTab(tab, updateURL) {
    if (!tab) return;
    each("[data-np-plan-tab]", document, function (link) {
      var active = link.getAttribute("data-np-plan-tab") === tab;
      link.classList.toggle("is-active", active);
      link.setAttribute("aria-current", active ? "page" : "false");
    });
    each("[data-np-plan-panel]", document, function (panel) {
      panel.hidden = panel.getAttribute("data-np-plan-panel") !== tab;
    });
    if (updateURL && window.history && window.history.replaceState) {
      var url = new URL(window.location.href);
      url.searchParams.set("tab", tab);
      window.history.replaceState(window.history.state, "", url.pathname + url.search);
    }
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

  function revealInvalidPlanField(form) {
    if (!form) return false;
    var controls = form.querySelectorAll("input, select, textarea");
    var invalid = null;
    for (var i = 0; i < controls.length; i += 1) {
      if (typeof controls[i].checkValidity === "function" && !controls[i].checkValidity()) {
        invalid = controls[i];
        break;
      }
    }
    if (!invalid) return false;
    var panel = invalid.closest("[data-np-plan-panel]");
    if (panel) selectPlanTab(panel.getAttribute("data-np-plan-panel"), true);
    invalid.focus();
    if (typeof invalid.reportValidity === "function") invalid.reportValidity();
    return true;
  }

  function populatePlanPreview(preview) {
    var mapping = {
      "[data-np-preview-synced]": preview.synced_subscriptions,
      "[data-np-preview-locked]": preview.locked_subscriptions,
      "[data-np-preview-custom]": preview.custom_subscriptions,
      "[data-np-preview-disk]": preview.committed_disk_mb < 0 ? "Unlimited" : preview.committed_disk_mb + " MB"
    };
    Object.keys(mapping).forEach(function (selector) {
      var target = document.querySelector(selector);
      if (target) target.textContent = mapping[selector];
    });
    var resellerRow = document.querySelector("[data-np-preview-reseller-row]");
    var resellerValue = document.querySelector("[data-np-preview-reseller]");
    if (resellerRow && resellerValue) {
      var hasResellerAllocation = preview.has_reseller_capacity === true;
      resellerRow.hidden = !hasResellerAllocation;
      if (hasResellerAllocation) {
        resellerValue.textContent = (preview.reseller_committed_disk_mb < 0 ? "Unlimited" : preview.reseller_committed_disk_mb + " MB") + " / " + (preview.reseller_capacity_mb < 0 ? "Unlimited" : preview.reseller_capacity_mb + " MB");
      }
    }

    function renderPreviewList(selector, items, renderItem, emptyText) {
      var target = document.querySelector(selector);
      if (!target) return;
      target.replaceChildren();
      if (!items || !items.length) {
        var empty = document.createElement("p");
        empty.className = "np-empty";
        empty.textContent = emptyText;
        target.appendChild(empty);
        target.hidden = false;
        return;
      }
      items.forEach(function (item) { target.appendChild(renderItem(item)); });
      target.hidden = false;
    }

    function previewValue(value) {
      return value === null || value === undefined || value === "" ? "Not set" : String(value);
    }

    renderPreviewList("[data-np-preview-changes]", preview.changes, function (change) {
      var row = document.createElement("div");
      row.className = "np-preview-item";
      var copy = document.createElement("span");
      var title = document.createElement("strong");
      title.textContent = change.label || change.path;
      var values = document.createElement("small");
      values.textContent = previewValue(change.old_value) + " to " + previewValue(change.new_value);
      copy.append(title, values);
      var badge = document.createElement("span");
      badge.className = "np-contract-badge";
      badge.dataset.npEnforcement = change.enforcement || "stored_only";
      badge.textContent = String(change.enforcement || "stored only").replaceAll("_", " ");
      row.append(copy, badge);
      return row;
    }, "No entitlement changes.");

    renderPreviewList("[data-np-preview-impacts]", preview.subscription_impacts, function (impact) {
      var row = document.createElement("div");
      row.className = "np-preview-item is-impact";
      var copy = document.createElement("span");
      var title = document.createElement("strong");
      title.textContent = impact.subscription_name || "Subscription #" + impact.subscription_id;
      var detail = document.createElement("small");
      detail.textContent = [impact.customer_name, (impact.violations || []).join("; ")].filter(Boolean).join(" - ");
      copy.append(title, detail);
      row.appendChild(copy);
      return row;
    }, "No synchronized subscriptions are over the proposed limits.");

    renderPreviewList("[data-np-preview-capabilities]", preview.capability_issues, function (issue) {
      var row = document.createElement("div");
      row.className = "np-preview-item" + (issue.blocking ? " is-blocked" : "");
      var copy = document.createElement("span");
      var title = document.createElement("strong");
      title.textContent = issue.field || issue.code || "Runtime capability";
      var detail = document.createElement("small");
      detail.textContent = issue.message;
      copy.append(title, detail);
      row.appendChild(copy);
      return row;
    }, "Capability checks passed.");

    renderPreviewList("[data-np-preview-blockers]", preview.blocking_reasons, function (message) {
      var row = document.createElement("p");
      row.className = "np-gate is-blocked";
      row.textContent = message;
      return row;
    }, "");
    var blockers = document.querySelector("[data-np-preview-blockers]");
    if (blockers && (!preview.blocking_reasons || !preview.blocking_reasons.length)) blockers.hidden = true;

    renderPreviewList("[data-np-preview-warnings]", preview.warnings, function (message) {
      var row = document.createElement("p");
      row.className = "np-gate";
      row.textContent = message;
      return row;
    }, "");
    var warnings = document.querySelector("[data-np-preview-warnings]");
    if (warnings && (!preview.warnings || !preview.warnings.length)) warnings.hidden = true;

    var warning = document.querySelector("[data-np-preview-warning]");
    if (warning) {
      warning.textContent = preview.warning || "Capacity checks passed.";
      warning.classList.toggle("is-blocked", !preview.allowed);
    }
    var confirm = document.querySelector("[data-np-plan-confirm-submit]");
    if (confirm) confirm.disabled = !preview.allowed;
  }

  function clearPlanPreview() {
    each("[data-np-preview-changes], [data-np-preview-impacts], [data-np-preview-capabilities], [data-np-preview-blockers], [data-np-preview-warnings]", document, function (target) {
      target.replaceChildren();
      target.hidden = true;
    });
    var resellerRow = document.querySelector("[data-np-preview-reseller-row]");
    if (resellerRow) resellerRow.hidden = true;
    var confirm = document.querySelector("[data-np-plan-confirm-submit]");
    if (confirm) confirm.disabled = true;
  }

  function reviewPlan(form) {
    var signal = lifetime(form);
    if (signal.aborted || form.isConnected === false) return;
    var generation = (planPreviewGenerations.get(form) || 0) + 1;
    planPreviewGenerations.set(form, generation);
    pendingPlanForm = form;
    pendingPlanSignal = signal;
    function current() {
      return !signal.aborted && form.isConnected !== false && pendingPlanForm === form && planPreviewGenerations.get(form) === generation;
    }
    var submits = form.querySelectorAll ? Array.prototype.slice.call(form.querySelectorAll("[data-np-plan-submit]")) : (form.querySelector && form.querySelector("[data-np-plan-submit]") ? [form.querySelector("[data-np-plan-submit]")] : []);
    var submit = submits[0] || null;
    submits.forEach(function (btn) { if (btn) btn.disabled = true; });
    clearPlanPreview();
    fetch("/plans/preview", {
      method: "POST",
      body: new FormData(form),
      credentials: "same-origin",
      headers: { "X-Nakpanel-SPA": "true", "X-Nakpanel-CSRF": csrfToken() },
      signal: signal
    }).then(function (response) {
      return response.json().then(function (data) {
        if (!response.ok || !data.ok) throw new Error(data.error || "Plan preview failed");
        return data.preview;
      });
    }).then(function (preview) {
      if (!current()) return;
      populatePlanPreview(preview);
      openDialog("plan-preview-dialog", submit);
    }).catch(function (error) {
      if (!current() || error.name === "AbortError") return;
      var warning = document.querySelector("[data-np-preview-warning]");
      if (warning) { warning.textContent = error.message; warning.classList.add("is-blocked"); }
      var confirm = document.querySelector("[data-np-plan-confirm-submit]");
      if (confirm) confirm.disabled = true;
      openDialog("plan-preview-dialog", submit);
    }).finally(function () {
      if (current()) submits.forEach(function (btn) { if (btn) btn.disabled = false; });
    });
  }

  function selectedFilePaths(manager) {
    return Array.prototype.map.call(manager.querySelectorAll("[data-np-file-select]:checked"), function (input) { return input.value; });
  }

  function updateFileSelection(manager) {
    if (!manager) return;
    var selected = selectedFilePaths(manager);
    each("[data-np-file-dialog-open]", manager, function (button) { button.disabled = selected.length === 0; });
    var all = manager.querySelector("[data-np-file-select-all]");
    var items = manager.querySelectorAll("[data-np-file-select]");
    if (all) {
      all.checked = items.length > 0 && selected.length === items.length;
      all.indeterminate = selected.length > 0 && selected.length < items.length;
    }
  }

  function populateFileSelection(dialog, paths) {
    var container = dialog && dialog.querySelector("[data-np-file-selected-inputs]");
    if (!container) return;
    container.innerHTML = "";
    paths.forEach(function (value) {
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = "paths";
      input.value = value;
      container.appendChild(input);
    });
  }

  function openFileRowDialog(trigger, returnFocus) {
    var action = trigger.getAttribute("data-np-file-row-action");
    var dialog = document.getElementById("file-" + action + "-dialog");
    if (!dialog) return;
    var pathInput = dialog.querySelector("[data-np-row-path]");
    if (pathInput) pathInput.value = trigger.getAttribute("data-path") || "";
    var nameInput = dialog.querySelector("[data-np-row-name]");
    if (nameInput) nameInput.value = trigger.getAttribute("data-name") || "";
    var modeInput = dialog.querySelector("[data-np-row-mode]");
    if (modeInput) modeInput.value = trigger.getAttribute("data-mode") || "0644";
    openDialog(dialog.id, returnFocus || trigger);
  }

  function uploadFiles(manager, input) {
    if (!input.files || !input.files.length) return;
    var entries = Array.prototype.map.call(input.files, function (file) {
      return {file: file, relative: file.webkitRelativePath || file.name};
    });
    uploadFileQueue(manager, entries, input);
  }

  function uploadFileQueue(manager, entries, input) {
    var form = manager && manager.querySelector("[data-np-file-upload-form]");
    if (!form || !entries.length || manager.dataset.npUploading === "true") return;
    manager.dataset.npUploading = "true";
    var progress = manager.querySelector("[data-np-file-upload-progress]");
    var bar = progress && progress.querySelector("[data-np-file-upload-bar]");
    var label = manager.querySelector("[data-np-file-upload-label]");
    var items = manager.querySelector("[data-np-file-upload-items]");
    var rows = [];
    var redirect = "";
    if (items) items.textContent = "";
    entries.forEach(function (entry) {
      var row = document.createElement("div");
      row.className = "np-file-upload-item";
      var name = document.createElement("span");
      var status = document.createElement("span");
      name.textContent = entry.relative;
      status.textContent = "Waiting";
      row.appendChild(name);
      row.appendChild(status);
      if (items) items.appendChild(row);
      rows.push(status);
    });
    if (progress) progress.hidden = false;

    function finish(error) {
      if (manager.isConnected === false) return;
      manager.dataset.npUploading = "false";
      if (input) input.value = "";
      if (error) {
        if (label) { label.textContent = "Upload stopped: " + error; label.setAttribute("role", "alert"); }
        return;
      }
      if (label) label.textContent = entries.length + " of " + entries.length;
      if (bar) bar.style.width = "100%";
      if (redirect) {
        if (window.NakpanelUI && window.NakpanelUI.navigate) window.NakpanelUI.navigate(redirect, { replace: true });
        else refreshPage();
      } else refreshPage();
    }

    function send(index, overwrite) {
      if (manager.isConnected === false) return;
      if (index >= entries.length) {
        finish("");
        return;
      }
      var entry = entries[index];
      var data = new FormData();
      data.append("file:" + encodeURIComponent(entry.relative), entry.file, entry.file.name);
      var xhr = new XMLHttpRequest();
      var separator = form.action.indexOf("?") === -1 ? "?" : "&";
      xhr.open("POST", form.action + separator + "overwrite=" + (overwrite ? "true" : "false"));
      var token = document.querySelector('meta[name="nakpanel-csrf"]');
      if (token) xhr.setRequestHeader("X-Nakpanel-CSRF", token.content);
      rows[index].textContent = "Starting";
      if (label) label.textContent = (index + 1) + " of " + entries.length;
      xhr.upload.onprogress = function (event) {
        if (!event.lengthComputable) return;
        var filePercent = Math.round((event.loaded / event.total) * 100);
        var totalPercent = Math.round(((index + event.loaded / event.total) / entries.length) * 100);
        rows[index].textContent = filePercent + "%";
        if (bar) bar.style.width = totalPercent + "%";
      };
      xhr.onload = function () {
        if (xhr.status >= 200 && xhr.status < 300) {
          rows[index].textContent = "Done";
          try { redirect = JSON.parse(xhr.responseText).redirect || redirect; } catch (_) {}
          send(index + 1, false);
          return;
        }
        if (xhr.status === 409 && !overwrite) {
          askConfirmation(entry.relative + " already exists. Replace it?", input).then(function (confirmed) {
            if (confirmed) send(index, true);
            else {
              rows[index].textContent = "Skipped";
              send(index + 1, false);
            }
          });
          return;
        }
        rows[index].textContent = "Failed";
        finish((xhr.responseText || "Upload failed").trim());
      };
      xhr.onerror = function () {
        rows[index].textContent = "Failed";
        finish("Upload failed. Check the server connection and try again.");
      };
      xhr.send(data);
    }

    send(0, false);
  }

  var aceLoadPromise = null;
  var editorInstances = new WeakMap();

  function loadAce() {
    if (window.ace) return Promise.resolve(window.ace);
    if (aceLoadPromise) return aceLoadPromise;
    if (!document.createElement || !document.head) return Promise.resolve(null);
    var existing = document.querySelector && document.querySelector('script[src*="/assets/ace/ace.js"]');
    aceLoadPromise = new Promise(function (resolve) {
      var script = existing || document.createElement("script");
      function done() { resolve(window.ace || null); }
      function fail() { aceLoadPromise = null; resolve(null); }
      script.addEventListener("load", done, { once: true });
      script.addEventListener("error", fail, { once: true });
      if (!existing) {
        script.src = "/assets/ace/ace.js";
        script.async = true;
        document.head.appendChild(script);
      }
    });
    return aceLoadPromise;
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

  function ajaxSaveEditorForm(form) {
    if (!form || form.dataset.npReadOnly === "true" || form.dataset.npSaving === "true") return Promise.resolve();
    var textarea = form.querySelector("[data-np-code-editor]");
    var editor = textarea && editorInstances.get(textarea);
    if (editor && textarea) textarea.value = editor.getValue();
    var submit = form.querySelector('button[type="submit"]');
    if (submit && submit.disabled && !form.dataset.npSaving) return Promise.resolve();

    var savedSeq = String(form.dataset.npEditSeq || "0");
    var status = form.querySelector("[data-np-editor-status]");
    form.dataset.npSaving = "true";
    if (submit) submit.disabled = true;
    if (status) { status.textContent = "Saving…"; status.classList.remove("is-error"); }

    var body = new URLSearchParams(new FormData(form));
    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    return fetchFn(form.action, {
      method: "POST",
      body: body,
      credentials: "same-origin",
      headers: {
        Accept: "application/json",
        "X-Nakpanel-SPA": "true",
        "X-Nakpanel-CSRF": csrfToken()
      },
      signal: lifetime(form)
    })
      .then(function (response) { return response.json(); })
      .then(function (payload) {
        if (!payload || payload.ok === false) throw new Error((payload && payload.error) || "Could not save file.");
        var shaInput = form.querySelector('input[name="sha256"]');
        if (shaInput && payload.sha256) shaInput.value = payload.sha256;
        if (String(form.dataset.npEditSeq || "0") === savedSeq) {
          form.dataset.npDirty = "false";
          if (status) status.textContent = "Saved";
        } else if (status) {
          status.textContent = "Saved prior version; unsaved edits remain";
        }
        showToastNotice(payload.notice || "File saved.", "success");
      })
      .catch(function (error) {
        if (error && error.name === "AbortError") return;
        if (status) {
          status.textContent = (error && error.message) || "Could not save file.";
          status.classList.add("is-error");
        }
        showToastNotice((error && error.message) || "Could not save file.", "error");
      })
      .finally(function () {
        delete form.dataset.npSaving;
        if (submit) submit.disabled = form.dataset.npReadOnly === "true";
      });
  }

  function initializeCodeEditor(root) {
    var textarea = root && root.querySelector ? root.querySelector("[data-np-code-editor]") : null;
    var form = textarea && textarea.closest ? textarea.closest("[data-np-editor-form]") : null;
    if (!textarea || !form || !claim(textarea, "code-editor")) return;
    form.setAttribute("data-np-dirty-guard", "");
    form.dataset.npDirty = "false";
    form.dataset.npEditSeq = "0";
    function markEditorDirty() {
      form.dataset.npEditSeq = String((parseInt(form.dataset.npEditSeq || "0", 10) || 0) + 1);
      form.dataset.npDirty = "true";
    }
    textarea.addEventListener("input", markEditorDirty);
    form.addEventListener("submit", function (event) {
      if (textarea.readOnly) { event.preventDefault(); return; }
      var editor = editorInstances.get(textarea);
      if (editor) textarea.value = editor.getValue();
      if (form.hasAttribute("data-np-ajax-editor")) {
        event.preventDefault();
        ajaxSaveEditorForm(form);
        return;
      }
      form.dataset.npDirty = "false";
    });
    loadAce().then(function (ace) {
      if (!ace || textarea.isConnected === false || lifetime(textarea).aborted || !claim(textarea, "ace-mounted")) return;
      var host = document.createElement("div");
      host.className = "np-ace-editor";
      textarea.hidden = true;
      textarea.parentNode.insertBefore(host, textarea);
      ace.config.set("basePath", "/assets/ace");
      var editor = ace.edit(host);
      editorInstances.set(textarea, editor);
      lifetime(textarea).addEventListener("abort", function () { editor.destroy(); editorInstances.delete(textarea); }, { once: true });
      editor.setValue(textarea.value, -1);
      editor.setOptions({ fontSize: "14px", showPrintMargin: false, useWorker: false, tabSize: 2, readOnly: Boolean(textarea.readOnly) });
      var pathField = form.querySelector('input[name="path"]');
      var extension = ((pathField && pathField.value ? pathField.value : "").split(".").pop() || "text").toLowerCase();
      var modes = { php: "php", js: "javascript", json: "json", css: "css", html: "html", htm: "html", xml: "xml", sh: "sh", sql: "sql", yml: "yaml", yaml: "yaml" };
      editor.session.setMode("ace/mode/" + (modes[extension] || "text"));
      editor.session.on("change", function () {
        textarea.value = editor.getValue();
        markEditorDirty();
      });
      editor.commands.addCommand({
        name: "saveFile",
        bindKey: { win: "Ctrl-S", mac: "Command-S" },
        exec: function () {
          if (textarea.readOnly) return;
          textarea.value = editor.getValue();
          if (form.hasAttribute("data-np-ajax-editor")) ajaxSaveEditorForm(form);
          else if (typeof form.requestSubmit === "function") form.requestSubmit();
        }
      });
    });
  }

  function supportCustomerIDFromPath() {
    var match = String((window.location && window.location.pathname) || "").match(/^\/support\/customers\/(\d+)(?=\/|$)/);
    return match ? match[1] : "";
  }

  function openFileEditorDrawer(editURL, trigger) {
    var drawer = document.getElementById("np-file-editor-drawer");
    if (!drawer || !editURL) return false;
    var existingDirty = drawer.open && drawer.querySelector('[data-np-editor-form][data-np-dirty="true"]');
    if (existingDirty) {
      askConfirmation("Discard unsaved changes to this file?", { textContent: "Discard", isConnected: false }).then(function (confirmed) {
        if (!confirmed) return;
        existingDirty.dataset.npDirty = "false";
        openFileEditorDrawer(editURL, trigger);
      });
      return true;
    }

    var body = drawer.querySelector("[data-np-editor-drawer-body]") || drawer.querySelector("[data-np-file-editor-body]") || drawer.querySelector(".np-drawer-body");
    if (!body) {
      body = document.createElement("div");
      body.className = "np-drawer-body np-editor-drawer-body";
      body.setAttribute("data-np-editor-drawer-body", "");
      drawer.appendChild(body);
    }
    var titleEl = drawer.querySelector("[data-np-editor-title]") || drawer.querySelector("[data-np-file-editor-title]") || drawer.querySelector(".np-dialog-head h2");
    var pathEl = drawer.querySelector("[data-np-editor-path]") || drawer.querySelector("[data-np-file-editor-path]") || drawer.querySelector(".np-dialog-head p");
    if (editorLoadController) {
      editorLoadController.abort();
      editorLoadController = null;
    }
    var seq = ++editorLoadSeq;
    var loadController = typeof AbortController === "function" ? new AbortController() : null;
    editorLoadController = loadController;
    var pageSignal = lifetime(drawer);
    if (loadController && pageSignal) {
      if (pageSignal.aborted) loadController.abort();
      else pageSignal.addEventListener("abort", function () { loadController.abort(); }, { once: true });
    }
    var signal = loadController ? loadController.signal : pageSignal;
    if (window.NakpanelUI && window.NakpanelUI.lifecycle && typeof window.NakpanelUI.lifecycle.unmount === "function") {
      window.NakpanelUI.lifecycle.unmount(body);
    }
    if (titleEl) titleEl.textContent = "Edit file";
    if (pathEl) pathEl.textContent = "Loading…";
    var loadingMsg = document.createElement("p");
    loadingMsg.textContent = "Loading file…";
    body.replaceChildren(loadingMsg);
    openDialog(drawer.id, trigger);

    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    fetchFn(editURL, {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: signal
    })
      .then(function (response) { return response.json(); })
      .then(function (data) {
        if (seq !== editorLoadSeq || (signal && signal.aborted) || !drawer.open) return;
        if (!data || data.ok === false) throw new Error((data && data.error) || "Could not load file.");
        var filePath = data.path || "";
        var fileName = filePath.split("/").pop() || filePath || "File";
        if (titleEl) titleEl.textContent = fileName;
        if (pathEl) pathEl.textContent = "public_html/" + filePath;

        var form = document.createElement("form");
        form.className = "np-code-editor";
        form.method = "post";
        form.action = data.save_url || editURL.replace("/files/edit", "/files/save");
        form.setAttribute("data-np-editor-form", "");
        form.setAttribute("data-np-ajax-editor", "");
        if (data.read_only) form.dataset.npReadOnly = "true";

        function hiddenInput(name, value) {
          var input = document.createElement("input");
          input.type = "hidden";
          input.name = name;
          input.value = value || "";
          return input;
        }
        var token = csrfToken();
        if (token) form.appendChild(hiddenInput("csrf_token", token));
        var supportID = supportCustomerIDFromPath();
        if (supportID) form.appendChild(hiddenInput("support_customer_id", supportID));
        form.appendChild(hiddenInput("path", filePath));
        form.appendChild(hiddenInput("sha256", data.sha256 || ""));

        var toolbar = document.createElement("div");
        toolbar.className = "np-editor-toolbar";
        var left = document.createElement("div");
        var strong = document.createElement("strong");
        strong.textContent = fileName;
        var status = document.createElement("span");
        status.className = "np-editor-status";
        status.setAttribute("data-np-editor-status", "");
        status.setAttribute("aria-live", "polite");
        if (data.read_only) status.textContent = "Read-only";
        left.append(strong, status);

        var right = document.createElement("div");
        var downloadLink = document.createElement("a");
        downloadLink.className = "np-secondary-link";
        downloadLink.href = editURL.replace("/files/edit", "/files/download");
        downloadLink.textContent = "Download";
        var saveBtn = document.createElement("button");
        saveBtn.type = "submit";
        saveBtn.textContent = "Save";
        saveBtn.disabled = Boolean(data.read_only);
        right.append(downloadLink, saveBtn);
        toolbar.append(left, right);

        var textarea = document.createElement("textarea");
        textarea.name = "content";
        textarea.spellcheck = false;
        textarea.setAttribute("data-np-code-editor", "");
        textarea.value = data.content || "";
        if (data.read_only) textarea.readOnly = true;

        form.append(toolbar, textarea);
        if (window.NakpanelUI && window.NakpanelUI.lifecycle && typeof window.NakpanelUI.lifecycle.unmount === "function") {
          window.NakpanelUI.lifecycle.unmount(body);
        }
        body.replaceChildren(form);
        initializeCodeEditor(body);
      })
      .catch(function (error) {
        if (seq !== editorLoadSeq || (error && error.name === "AbortError") || (signal && signal.aborted) || !drawer.open) return;
        if (window.NakpanelUI && window.NakpanelUI.lifecycle && typeof window.NakpanelUI.lifecycle.unmount === "function") {
          window.NakpanelUI.lifecycle.unmount(body);
        }
        var err = document.createElement("p");
        err.className = "np-error";
        err.textContent = (error && error.message) || "Could not load file.";
        body.replaceChildren(err);
      });
    return true;
  }

  function dismissFileContextMenu() {
    var existing = document.querySelector && document.querySelector(".np-file-context-menu");
    if (existing) existing.remove();
  }

  function openFileContextMenu(row, clientX, clientY) {
    dismissFileContextMenu();
    var menuSource = row && row.querySelector ? row.querySelector(".np-file-menu") : null;
    if (!menuSource || !document.body) return;
    var items = [];
    var folderLink = row.querySelector('td[data-label="Name"] a[href]');
    if (folderLink) {
      items.push({ label: "Open", danger: false, run: function () { folderLink.click(); } });
    }
    Array.prototype.forEach.call(menuSource.querySelectorAll("a[href], button"), function (control) {
      var text = (control.textContent || "").trim();
      if (!text) return;
      items.push({
        label: text,
        danger: control.classList && control.classList.contains("is-danger"),
        run: function () { control.click(); }
      });
    });
    if (!items.length) return;

    var menu = document.createElement("div");
    menu.className = "np-file-context-menu";
    menu.setAttribute("role", "menu");
    menu.style.position = "fixed";
    menu.style.zIndex = "90";
    menu.style.left = clientX + "px";
    menu.style.top = clientY + "px";

    items.forEach(function (entry) {
      var btn = document.createElement("button");
      btn.type = "button";
      btn.setAttribute("role", "menuitem");
      if (entry.danger) btn.className = "is-danger";
      btn.textContent = entry.label;
      btn.addEventListener("click", function () {
        dismissFileContextMenu();
        entry.run();
      });
      menu.appendChild(btn);
    });

    document.body.appendChild(menu);
    var rect = menu.getBoundingClientRect ? menu.getBoundingClientRect() : { width: 180, height: 180 };
    var maxLeft = Math.max(8, (window.innerWidth || 1024) - rect.width - 8);
    var maxTop = Math.max(8, (window.innerHeight || 768) - rect.height - 8);
    menu.style.left = Math.min(Math.max(8, clientX), maxLeft) + "px";
    menu.style.top = Math.min(Math.max(8, clientY), maxTop) + "px";
    var firstItem = menu.querySelector('[role="menuitem"]');
    if (firstItem && typeof firstItem.focus === "function") firstItem.focus();
  }

  function buildHostingPolicyPatch(form) {
    function number(name) {
      var input = form.elements[name];
      var value = input ? parseInt(input.value, 10) : 0;
      return isNaN(value) ? 0 : value;
    }
    function checked(name) {
      var input = form.querySelector('input[type="checkbox"][name="' + name + '"]');
      return !!(input && input.checked);
    }
    var sftp = checked("policy_sftp");
    var mail = checked("policy_mail");
    var patch = {
      resources: {
        cpu_percent: number("policy_cpu_percent"), memory_mb: number("policy_memory_mb"),
        io_read_mbps: number("policy_io_read_mbps"), io_write_mbps: number("policy_io_write_mbps"),
        max_tasks: number("policy_max_tasks"), max_scheduled_tasks: number("policy_max_scheduled_tasks")
      },
      permissions: {
        sftp: sftp, scheduled_tasks: checked("policy_scheduled_tasks"), mail: mail
      },
      access: {shell_mode: sftp ? "sftp" : "disabled", sftp_only: true},
      mail: {enabled: mail}
    };
    form.querySelector("[data-np-policy-patch]").value = JSON.stringify(patch);
  }

  function buildSitePolicyPatch(form) {
    function number(name) {
      var input = form.elements[name];
      var value = input ? parseInt(input.value, 10) : 0;
      return isNaN(value) ? 0 : value;
    }
    function checked(name) {
      var input = form.querySelector('input[type="checkbox"][name="' + name + '"]');
      return !!(input && input.checked);
    }
    function value(name) {
      var input = form.elements[name];
      return input ? input.value.trim() : "";
    }
    function csv(name) {
      return value(name).split(",").map(function (item) { return item.trim(); }).filter(Boolean);
    }
    var patch = {};
    if (form.elements.site_cgi) patch.permissions = {cgi: checked("site_cgi")};
    if (form.elements.site_request_rate || form.elements.site_preferred_domain) {
      patch.web = {
        preferred_domain: value("site_preferred_domain"), index_files: value("site_index_files"),
        request_body_limit_mb: number("site_body_limit"), compression: checked("site_compression"),
        cache_ttl_seconds: number("site_cache_ttl"), request_rate_per_second: number("site_request_rate"),
        request_burst: number("site_request_burst"), max_connections: number("site_max_connections"),
        connect_timeout_seconds: number("site_connect_timeout"), read_timeout_seconds: number("site_read_timeout"),
        security_header_preset: value("site_security_headers"), request_filter: value("site_request_filter"), allowed_cidrs: csv("site_allowed_cidrs"),
        error_document_404: value("site_error_document_404"), error_document_50x: value("site_error_document_50x"),
        static_cache: checked("site_static_cache"),
        fastcgi_microcache: checked("site_fastcgi_microcache")
      };
    }
    if (form.elements.site_fpm_children || form.elements.site_php_memory) {
      patch.php = {
        fpm_mode: value("site_fpm_mode"), fpm_max_children: number("site_fpm_children"),
        fpm_max_requests: number("site_fpm_requests"), fpm_idle_timeout_seconds: number("site_fpm_idle"),
        request_terminate_timeout_seconds: number("site_fpm_terminate"), memory_limit_mb: number("site_php_memory"),
        max_execution_seconds: number("site_php_execution"), max_input_seconds: number("site_php_input"),
        post_max_mb: number("site_php_post"), upload_max_mb: number("site_php_upload"),
        log_errors: checked("site_php_log_errors"), display_errors: checked("site_php_display_errors"),
        allow_url_fopen: checked("site_php_url_fopen"), opcache_enabled: checked("site_php_opcache"),
        opcache_memory_mb: number("site_php_opcache_memory"),
        exec_enabled: checked("site_php_exec")
      };
    }
    form.querySelector("[data-np-policy-patch]").value = JSON.stringify(patch);
  }

  function clearSitePolicyError(form) {
    var error = form.querySelector("[data-np-form-error]");
    if (error) error.remove();
	each("[data-np-field-error]", form, function (fieldError) { fieldError.remove(); });
    each('[aria-invalid="true"]', form, function (field) {
      field.removeAttribute("aria-invalid");
      if (field.dataset.npErrorDescribedby !== undefined) {
        if (field.dataset.npErrorDescribedby) field.setAttribute("aria-describedby", field.dataset.npErrorDescribedby);
        else field.removeAttribute("aria-describedby");
        delete field.dataset.npErrorDescribedby;
      }
    });
  }

  function showSitePolicyError(form, payload) {
    clearSitePolicyError(form);
    var error = document.createElement("p");
    error.className = "np-gate is-blocked np-form-error-summary";
    error.id = "np-site-policy-error";
    error.setAttribute("role", "alert");
    error.setAttribute("tabindex", "-1");
    error.setAttribute("data-np-form-error", "");
    error.textContent = payload.error || "Nakpanel could not save these settings. Review the form and try again.";
    var firstSection = form.querySelector(".np-settings-section");
    form.insertBefore(error, firstSection || form.firstChild);
    var field = payload.field && form.elements[payload.field];
    if (field && typeof field.setAttribute !== "function" && field.length) {
      field = Array.prototype.find.call(field, function (candidate) { return candidate.type !== "hidden"; }) || field[0];
    }
    if (field) {
      var fieldError = document.createElement("small");
      fieldError.className = "np-field-error";
      fieldError.id = "np-site-policy-field-error";
      fieldError.setAttribute("data-np-field-error", "");
      fieldError.textContent = payload.error || "Review this value.";
      var label = field.closest("label");
      if (label) label.appendChild(fieldError);
      field.dataset.npErrorDescribedby = field.getAttribute("aria-describedby") || "";
      field.setAttribute("aria-describedby", [field.dataset.npErrorDescribedby, error.id, label && fieldError.id].filter(Boolean).join(" "));
      field.setAttribute("aria-invalid", "true");
      var disclosure = field.closest(".np-php-advanced");
      if (disclosure) disclosure.open = true;
      field.focus();
      field.scrollIntoView({block: "center", behavior: "smooth"});
    } else {
      error.focus();
      error.scrollIntoView({block: "center", behavior: "smooth"});
    }
    form.dataset.npDirty = "true";
  }

  function submitSitePolicyForm(form, submitter) {
    var pageSignal = window.NakpanelUI && window.NakpanelUI.lifecycle ? lifetime(form) : null;
    if (form.getAttribute("aria-busy") === "true") return;
    clearSitePolicyError(form);
    var body = new URLSearchParams(new window.FormData(form));
    var advanced = form.querySelector(".np-php-advanced");
    if (advanced) {
      // Hidden checkbox fallbacks share the visible control's name. Remove
      // both values together so unchanged options keep inheriting the plan.
      advanced.querySelectorAll('input[name]:not([type="hidden"]), select[name]').forEach(function (field) {
        var changed = field.type === "checkbox" ? field.checked !== field.defaultChecked :
          field.tagName === "SELECT" ? !field.selectedOptions[0].defaultSelected : field.value !== field.defaultValue;
        if (!changed) body.delete(field.name);
      });
    }
    if (submitter && submitter.name) body.append(submitter.name, submitter.value);
    var action = submitter && submitter.hasAttribute("formaction") ? submitter.formAction : form.action;
    var submitLabel = submitter && submitter.textContent;
    if (submitter) submitter.textContent = submitter.name === "reset_scope" ? "Resetting…" : "Saving…";
    window.NakpanelUI.setBusy(form, true);
    form.inert = true;
    return fetch(action, {method: "POST", body: body, signal: pageSignal}).then(function (response) {
      return response.json();
    }).then(function (result) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      if (!result || result.ok !== true || !result.location) throw new Error("Check the settings status before submitting again.");
      if (typeof setFormDirtyState === "function") setFormDirtyState(form, false);
      else if (form.dataset) form.dataset.npDirty = "false";
      if (window.NakpanelUI.navigate) return window.NakpanelUI.navigate(result.location, {replace: true, refresh: true});
      window.location.assign(result.location);
    }).catch(function (error) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      form.inert = false;
      showSitePolicyError(form, error.payload || {error: error.message || "The panel could not be reached. Check status before trying again."});
    }).finally(function () {
      form.inert = false;
      if (submitter) submitter.textContent = submitLabel;
      window.NakpanelUI.setBusy(form, false);
      var dirtySubmits = form.querySelectorAll ? form.querySelectorAll("[data-np-dirty-submit]") : (form.querySelector && form.querySelector("[data-np-dirty-submit]") ? [form.querySelector("[data-np-dirty-submit]")] : []);
      Array.prototype.forEach.call(dirtySubmits, function (dirtySubmit) {
        if (dirtySubmit) dirtySubmit.disabled = form.dataset.npDirty !== "true";
      });
    });
  }

  async function submitDialogForm(form, submitter) {
    var pageSignal = window.NakpanelUI && window.NakpanelUI.lifecycle ? lifetime(form) : null;
    if (form.getAttribute("aria-busy") === "true") return;
    clearSitePolicyError(form);
    var body = new FormData(form);
    if (submitter && submitter.name) body.append(submitter.name, submitter.value);
    if (form.enctype !== "multipart/form-data") body = new URLSearchParams(body);
    window.NakpanelUI.setBusy(form, true);
    try {
      var response = await fetch(form.action, {method: "POST", body: body, allowPageResponse: true,
        headers: {Accept: "application/json", "X-Nakpanel-SPA": "true"}});
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      form.dataset.npDirty = "false";
      if (response.redirected && response.url) window.location.assign(response.url);
      else refreshPage();
    } catch (error) {
      if (form.isConnected === false || pageSignal && pageSignal.aborted) return;
      showSitePolicyError(form, error.payload || {error: error.message});
    } finally {
      window.NakpanelUI.setBusy(form, false);
    }
  }

  function initSiteLogs(root) {
    var allowedSiteLogSources = ["nginx_access", "nginx_error", "php_fpm", "php_deployment", "php_worker", "task"];
    mountEach("[data-np-site-logs]", root, function (workspace) {
      var form = workspace.querySelector("[data-np-site-log-filter]");
      var sourceSelect = form && form.elements.source;
      var requestedLogSource = new URLSearchParams(window.location.search).get("source");
      if (sourceSelect && allowedSiteLogSources.indexOf(requestedLogSource) !== -1) sourceSelect.value = requestedLogSource;
      var output = workspace.querySelector("[data-np-site-log-output]");
      var more = workspace.querySelector("[data-np-site-log-more]");
      var download = workspace.querySelector("[data-np-site-log-download]");
      var help = workspace.querySelector("[data-np-log-help]");
      var guidance = workspace.querySelector("[data-np-log-guidance]");
      var explanationScope;
      lifetime(workspace).addEventListener("abort", function () {
        if (explanationScope) explanationScope.abort();
      }, {once: true});
      var requestNumber = 0;
      var cursor = 0;
      function load(reset) {
        if (reset) cursor = 0;
        var params = new URLSearchParams(new FormData(form));
        params.set("cursor", String(cursor));
        params.set("limit", "250");
        params.set("bytes", String(512 * 1024));
        var ticket = ++requestNumber;
        more.hidden = true;
        download.hidden = true;
        if (explanationScope) explanationScope.abort();
        if (help) { help.hidden = true; help.open = false; guidance.replaceChildren(); }
        output.textContent = "Loading…";
        fetch("/sites/" + workspace.dataset.siteId + "/logs/data?" + params.toString(), {headers: {"Accept": "application/json"}})
          .then(function (response) { if (!response.ok) throw new Error("Log source is unavailable"); return response.json(); })
          .then(function (result) {
            if (ticket !== requestNumber || !workspace.isConnected) return;
            if (help && window.NakpanelExplainLog) {
              var findings = window.NakpanelExplainLog(result.lines || [], params.get("source"));
              findings.forEach(function (finding) {
                var title = document.createElement("strong");
                var text = document.createElement("p");
                title.textContent = finding.title + " · " + (finding.lines.length === 1 ? "Line " : "Lines ") + finding.lines.slice(0, 6).join(", ") + (finding.lines.length > 6 ? "…" : "");
                text.textContent = finding.detail;
                guidance.append(title, text);
              });
              help.hidden = !findings.length;
              if (findings.length && window.NakpanelLocalHelp) {
                explanationScope = new AbortController();
                window.NakpanelLocalHelp(guidance, findings.map(function (finding) { return finding.title; }), explanationScope.signal);
              }
            }
            download.hidden = false;
            output.textContent = (result.lines || []).join("\n") || "No matching log entries.";
            cursor = result.next_cursor || 0;
            more.hidden = !result.truncated;
            params.delete("cursor");
            download.href = "/sites/" + workspace.dataset.siteId + "/logs/data?" + params.toString() + "&download=1";
          })
          .catch(function (error) { if (ticket === requestNumber) { output.textContent = error.message; more.hidden = true; } });
      }
      form.addEventListener("submit", function (event) { event.preventDefault(); load(true); });
      more.addEventListener("click", function () { load(false); });
      load(true);
    });
  }

  document.addEventListener("click", function (event) {
    var serviceMenu = event.target.closest(".np-settings-service-menu");
    var serviceSummary = event.target.closest(".np-settings-service-menu > summary");
    var serviceReturnFocus = serviceMenu && serviceMenu.querySelector("summary");
    if(serviceSummary && serviceSummary.getAttribute("aria-disabled")==="true"){event.preventDefault();return;}
    closeServiceMenus(serviceSummary ? serviceMenu : null, false);
    var planSubmit = event.target.closest("[data-np-plan-submit]");
    if (planSubmit) {
      var planEditor = planSubmit.closest("[data-np-plan-editor]");
      if (revealInvalidPlanField(planEditor)) {
        event.preventDefault();
        return;
      }
    }
    var disabledBulkSummary = event.target.closest('[data-np-bulk-menu][data-enabled="false"] > summary');
    if (disabledBulkSummary) {
      event.preventDefault();
      return;
    }
    var dnsMenuSummary = event.target.closest(".np-dns-action-menu > summary");
    each(".np-dns-action-menu[open]", document, function (menu) {
      if (!dnsMenuSummary || dnsMenuSummary.parentElement !== menu) menu.open = false;
    });
    var opener = event.target.closest("[data-np-dialog-open]");
    if (opener && !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0) && openDialog(opener.getAttribute("data-np-dialog-open"), opener)) {
      event.preventDefault();
      if (opener.hasAttribute('data-np-domain-ssl-review')) {
        var sslDialog = document.getElementById(opener.getAttribute('data-np-dialog-open'));
        var sslTracker = sslDialog && sslDialog.querySelector('[data-np-setup-tracker]');
        if (sslTracker) trackSiteSetup(sslTracker, {site_id:sslTracker.dataset.npSetupSiteId,status_url:sslTracker.dataset.npSetupStatusUrl});
      }
      var openerMenu = opener.closest(".np-dns-action-menu");
      if (openerMenu) openerMenu.open = false;
    }
    var advancedDNSLink = event.target.closest('a[href="#dns-zone-advanced"]');
    if (advancedDNSLink) {
      var advancedDNS = document.getElementById("dns-zone-advanced");
      if (advancedDNS) advancedDNS.open = true;
    }
    var closer = event.target.closest("[data-np-dialog-close]");
    if (closer) closeDialog(closer.closest("dialog"));
    var setupBackground = event.target.closest('[data-np-setup-background]');
    if (setupBackground) closeDialog(setupBackground.closest('dialog'));
	var savedCredentials = event.target.closest('[data-np-setup-credentials-saved]');
	if (savedCredentials) {
		var result = savedCredentials.closest('[data-np-v2-live-result]');
		var tracker = result && result.querySelector('[data-np-setup-tracker]');
		if (tracker) { tracker.dataset.npSetupHold = 'false'; savedCredentials.hidden = true; trackSiteSetup(tracker,{site_id:tracker.dataset.npSetupSiteId,status_url:tracker.dataset.npSetupStatusUrl,kind:tracker.dataset.npSetupKind}); }
	}
    var setupCheck = event.target.closest('[data-np-setup-check]');
    if (setupCheck) {
      event.preventDefault();
      var setupPanel = setupCheck.closest('[data-np-setup-tracker]');
      trackSiteSetup(setupPanel, {site_id:setupPanel.dataset.npSetupSiteId,status_url:setupPanel.dataset.npSetupStatusUrl,redirect:setupPanel.dataset.npSetupRedirect});
    }
    if (event.target.closest("[data-np-menu]")) setMenu(true);
    var menuCloseTrigger = event.target.closest("[data-np-menu-close]");
    if (menuCloseTrigger) setMenu(false, !(menuCloseTrigger.matches && menuCloseTrigger.matches("[data-np-palette-open]")));
    if (isMenuOpen() && event.target.closest(".np-routed-side a[href]")) {
      setMenu(false, false);
    }
    if (event.target.matches("dialog[open]")) closeDialog(event.target);
    var fileMenu = event.target.closest(".np-file-menu");
    var fileReturnFocus = fileMenu && fileMenu.previousElementSibling;
    if (fileMenu && event.target.closest("a, button")) fileMenu.hidePopover();
    var confirmButton = event.target.closest("[data-np-confirm]");
    if (confirmButton && confirmButton.dataset.npConfirmBypass !== "true") {
      event.preventDefault();
      askConfirmation(confirmButton.getAttribute("data-np-confirm"), confirmButton, fileReturnFocus || serviceReturnFocus).then(function (confirmed) {
        if (!confirmed) return;
        confirmButton.dataset.npConfirmBypass = "true";
        confirmButton.click();
        delete confirmButton.dataset.npConfirmBypass;
      });
    }
    if (event.target.closest("[data-np-confirmation-accept]")) {
      event.preventDefault();
      resolveConfirmation(true);
    }
    if (event.target.closest("[data-np-confirmation-cancel]")) {
      event.preventDefault();
      resolveConfirmation(false);
    }
    if (event.target.closest("[data-np-update-dry-run]")) {
      event.preventDefault();
      loadServerUpdates(true);
    }
    var powerAction = event.target.closest("[data-np-power-action]");
    if (powerAction) {
      event.preventDefault();
      var action = powerAction.getAttribute("data-np-power-action");
      var serverInventoryHostname = powerAction.closest("[data-np-settings-inventory]").dataset.host;
      if (action === "shutdown" && !serverInventoryHostname) {
        var powerStatus = document.querySelector("[data-np-power-operation]");
        if (powerStatus) {
          powerStatus.hidden = false;
          powerStatus.textContent = "Current hostname inventory is required before shutdown can be confirmed.";
        }
        return;
      }
      var dialog = document.getElementById("host-power-dialog");
      var form = dialog && dialog.querySelector("[data-np-power-form]");
      if (form) {
        form.querySelector('input[name="action"]').value = action;
        var title = dialog.querySelector("[data-np-power-title]");
        var copy = dialog.querySelector("[data-np-power-copy]");
        var error = dialog.querySelector("[data-np-operation-error]");
        if (error) error.hidden = true;
        var confirmation = form.querySelector("[data-np-power-confirmation]");
        var oob = form.querySelector("[data-np-power-oob]");
        var expected = action === "shutdown" ? (serverInventoryHostname || "current hostname") : "REBOOT";
        var verb = action === "shutdown" ? "Shut down" : "Reboot";
        if (title) title.textContent = verb + " " + (serverInventoryHostname || "this host") + "?";
        if (copy) copy.textContent = (action === "shutdown" ? "All services will stay offline until powered on externally." : "All services will be interrupted.") + " After authorization, type " + expected + " to confirm.";
        form.querySelector('button[type="submit"]').textContent = verb + " host";
        if (confirmation) { confirmation.value = ""; confirmation.placeholder = expected; }
        if (oob) oob.hidden = action !== "shutdown";
        var oobInput = oob && oob.querySelector("input");
        if (oobInput) { oobInput.checked = false; oobInput.required = action === "shutdown"; }
        openDialog("host-power-dialog", powerAction);
      }
    }
    var generator = event.target.closest("[data-np-generate-password]");
    if (generator) {
      var generatedInput = passwordInput(generator);
      if (generatedInput && window.crypto && window.crypto.getRandomValues) {
        generatedInput.value = securePassword(24);
        generatedInput.type = "text";
        var fieldWrap = generator.closest(".np-password-field");
        var toggleBtn = fieldWrap && fieldWrap.querySelector("[data-np-toggle-password]");
        if (toggleBtn) {
          toggleBtn.setAttribute("aria-pressed", "true");
          toggleBtn.setAttribute("title", "Hide password");
          toggleBtn.setAttribute("aria-label", "Hide password");
        }
        generatedInput.dispatchEvent(new Event("input", { bubbles: true }));
      }
    }
    var passwordToggle = event.target.closest && event.target.closest("[data-np-toggle-password]");
    if (passwordToggle) {
      var toggleInput = passwordInput(passwordToggle);
      if (toggleInput) {
        var reveal = toggleInput.type === "password";
        toggleInput.type = reveal ? "text" : "password";
        passwordToggle.setAttribute("aria-pressed", reveal ? "true" : "false");
        passwordToggle.setAttribute("title", reveal ? "Hide password" : "Show password");
        passwordToggle.setAttribute("aria-label", reveal ? "Hide password" : "Show password");
      }
    }
    var socketCopy = event.target.closest("[data-np-copy-socket]");
    if (socketCopy) {
      var socket = socketCopy.parentElement.querySelector("[data-np-socket]");
      var feedback = function (text) {
        socketCopy.textContent = text;
        later(socketCopy, function () { socketCopy.textContent = "Copy socket"; }, 3000);
      };
      if (socket && navigator.clipboard) {
        navigator.clipboard.writeText(socket.textContent).then(function () { feedback("Copied"); }, function () { feedback("Select the path to copy"); });
      } else feedback("Select the path to copy");
    }
    var secretCopy = event.target.closest("[data-np-copy-secret]");
    if (secretCopy) {
      var secret = secretCopy.closest("[data-np-secret-panel]").querySelector("pre");
      if (secret && navigator.clipboard) navigator.clipboard.writeText(secret.textContent).then(function () { secretCopy.textContent = "Copied"; }).catch(function () { secretCopy.textContent = "Select the secret to copy"; });
      else secretCopy.textContent = "Select the secret to copy";
    }
    var copier = event.target.closest("[data-np-copy-password]");
    if (copier) {
      var copyInput = passwordInput(copier);
      if (copyInput && copyInput.value && navigator.clipboard) {
        navigator.clipboard.writeText(copyInput.value).then(function () {
          copier.setAttribute("title", "Copied");
          later(copier, function () { copier.setAttribute("title", "Copy password"); }, 1500);
        });
      }
    }
    var planTab = event.target.closest("[data-np-plan-tab]");
    if (planTab && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
      event.preventDefault();
      selectPlanTab(planTab.getAttribute("data-np-plan-tab"), true);
    }
    var manager = event.target.closest("[data-np-file-manager]");
    var uploadTrigger = event.target.closest("[data-np-file-upload-trigger]");
    if (manager && uploadTrigger) {
      var fileInput = manager.querySelector('[data-np-file-input="' + uploadTrigger.getAttribute("data-np-file-upload-trigger") + '"]');
      if (fileInput) fileInput.click();
    }
    var fileDialogTrigger = event.target.closest("[data-np-file-dialog-open]");
    if (manager && fileDialogTrigger) {
      var paths = selectedFilePaths(manager);
      if (paths.length) {
        var fileDialog = document.getElementById(fileDialogTrigger.getAttribute("data-np-file-dialog-open"));
        populateFileSelection(fileDialog, paths);
        openDialog(fileDialog.id, fileDialogTrigger);
      }
    }
    var rowAction = event.target.closest("[data-np-file-row-action]");
    if (rowAction) openFileRowDialog(rowAction, fileReturnFocus);
    var editLink = event.target.closest('.np-file-menu a[href*="/files/edit"]');
    if (editLink && !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0) && document.getElementById("np-file-editor-drawer")) {
      event.preventDefault();
      openFileEditorDrawer(editLink.href, fileReturnFocus || editLink);
    }
    if (event.target.closest("[data-np-file-tree-open]")) document.body.classList.add("np-file-tree-open");
    if (event.target.closest("[data-np-file-tree-close]")) document.body.classList.remove("np-file-tree-open");
    if (event.target.closest("[data-np-plan-confirm-submit]") && pendingPlanForm && pendingPlanForm.isConnected !== false && !pendingPlanSignal.aborted) {
      planSubmitBypass = true;
      pendingPlanForm.dataset.npDirty = "false";
      closeDialog(document.getElementById("plan-preview-dialog"));
      pendingPlanForm.requestSubmit();
    }
  });

  document.addEventListener("change", function (event) {
    if (event.target.matches('[data-np-create-site-form] select[name="subscription_id"]')) updateCreateGate(event.target.closest("form"));
    if (event.target.matches('[data-np-creation-php]')) updateV2CreateGate(event.target.closest("form"));
    if (event.target.matches('[data-np-v2-create-site-form] select[name="subscription_id"], [data-np-v2-create-site-form] select[name="source"]')) updateV2CreateGate(event.target.closest("form"));
    if (event.target.matches('input[name="customer_mode"], [data-np-create-first-site], [data-np-onboarding-type], [data-np-onboarding] select[name="source"], [data-np-onboarding-plan], [data-np-onboarding-login-toggle], [data-np-onboarding-ssl], [data-np-onboarding-php], [data-np-customer-select]')) {
      if (event.target.matches("[data-np-onboarding-ssl]") && event.target.dataset) {
        event.target.dataset.npSslManual = event.target.checked ? "false" : "true";
      }
      updateOnboarding((event.target.closest && event.target.closest("form[data-np-onboarding]")) || document);
    }
    if (event.target.matches("[data-np-subscription-nav]") && event.target.value) {
      if (window.NakpanelUI.navigate) window.NakpanelUI.navigate(event.target.value);
      else window.location.assign(event.target.value);
    }
    if (event.target.matches("[data-np-bulk-all]")) {
      var bulkForm = event.target.closest("[data-np-bulk-form]");
      each("[data-np-bulk-check]", bulkForm, function (input) { input.checked = event.target.checked; });
      updateBulkForm(bulkForm);
    } else if (event.target.matches("[data-np-bulk-check]")) {
      updateBulkForm(event.target.closest("[data-np-bulk-form]"));
    }
	    if (event.target.matches("[data-np-unlimited]")) updateUnlimited(event.target);
    if (event.target.matches('[data-np-update-install-form] input[name="security_only"]')) {
      each('[data-np-update-packages] input[name="package_names"]:not(:disabled)', document, function (input) {
        input.checked = event.target.checked && input.closest("tr").dataset.updateClass === "security";
      });
      updateInstallSelection();
    }
    if (event.target.matches('input[name="package_names"][form="np-update-install-form"], [data-np-update-select-all]')) {
      document.querySelector('[data-np-update-install-form] input[name="security_only"]').checked = false;
      if (event.target.matches("[data-np-update-select-all]")) {
        each('[data-np-update-packages] input[name="package_names"]:not(:disabled)', document, function (input) {
          if (!input.closest("tr").hidden) input.checked = event.target.checked;
        });
      }
      updateInstallSelection();
    }
    if (event.target.matches("[data-np-update-filter]")) filterServerUpdates();
	if (event.target.matches("[data-np-file-select-all]")) {
	  var fileManager = event.target.closest("[data-np-file-manager]");
	  each("[data-np-file-select]", fileManager, function (input) { input.checked = event.target.checked; });
	  updateFileSelection(fileManager);
	} else if (event.target.matches("[data-np-file-select]")) {
	  updateFileSelection(event.target.closest("[data-np-file-manager]"));
	}
	if (event.target.matches("[data-np-file-input]")) uploadFiles(event.target.closest("[data-np-file-manager]"), event.target);
	var editor = event.target.closest("[data-np-plan-editor]");
	if (editor && !editor.hasAttribute("data-np-dirty-guard")) editor.dataset.npDirty = "true";
  });

  document.addEventListener("input", function (event) {
    if (event.target.matches("[data-np-search-input]")) runSearch(event.target.value);
    if (event.target.matches("[data-np-update-search]")) filterServerUpdates();
    if (event.target.matches("[data-np-subscription-filter]")) {
      var query = event.target.value.toLowerCase();
      each("[data-np-subscription-row]", document, function (row) { row.hidden = query && row.textContent.toLowerCase().indexOf(query) === -1; });
    }
    if (event.target.matches("[data-np-onboarding-domain]")) {
      updateOnboarding((event.target.closest && event.target.closest("form[data-np-onboarding]")) || document);
    }
    if (event.target.matches("[data-np-onboarding-name]")) {
      if (event.target.dataset) event.target.dataset.npManualName = event.target.value.trim() ? "true" : "false";
      updateOnboarding((event.target.closest && event.target.closest("form[data-np-onboarding]")) || document);
    }
    if (event.target.matches("[data-np-customer-filter]")) {
      var filterForm = event.target.closest && event.target.closest("form[data-np-onboarding]");
      var select = filterForm && filterForm.querySelector ? filterForm.querySelector("[data-np-customer-select]") : null;
      filterCustomerSelect(select, event.target.value);
    }
    if (event.target.matches('input[name="customer_name"], input[name="customer_email"], input[name="company"]')) {
      var ownerForm = event.target.closest && event.target.closest("form[data-np-onboarding]");
      if (ownerForm) updateOnboarding(ownerForm);
    }
    var editor = event.target.closest("[data-np-plan-editor]");
    if (editor && !editor.hasAttribute("data-np-dirty-guard")) editor.dataset.npDirty = "true";
  });

  document.addEventListener("focusout", function (event) {
    if (event.target && event.target.matches && event.target.matches("[data-np-onboarding-domain]")) {
      event.target.value = normalizeOnboardingDomain(event.target.value);
      updateOnboarding((event.target.closest && event.target.closest("form[data-np-onboarding]")) || document);
    }
  });

  // Reusable list-report controller. Any panel marked [data-np-list] gets
  // filtering, sorting and paging over rows that are already in the document,
  // so a list of every hosted domain stays usable without a round trip.
  function listRows(list) {
    return Array.prototype.slice.call(list.querySelectorAll("[data-np-list-row]"));
  }

  function listMatches(row, query, filters) {
    for (var key in filters) {
      if (!filters[key]) continue;
      if ((row.dataset[key] || "") !== filters[key]) return false;
    }
    if (!query) return true;
    return row.textContent.toLowerCase().indexOf(query) !== -1;
  }

  function applyList(list) {
    var searchField = list.querySelector("[data-np-list-search]");
    var query = searchField ? searchField.value.trim().toLowerCase() : "";
    var filters = {};
    each("[data-np-list-filter]", list, function (select) {
      filters[select.getAttribute("data-np-list-filter")] = select.value;
    });

    var rows = listRows(list);
    var matched = [];
    rows.forEach(function (row) {
      if (listMatches(row, query, filters)) matched.push(row);
      else row.hidden = true;
    });

    var pageSize = parseInt(list.getAttribute("data-np-list-page-size"), 10) || 25;
    var shown = parseInt(list.dataset.npListShown, 10) || pageSize;
    if (shown < pageSize) shown = pageSize;
    matched.forEach(function (row, index) { row.hidden = index >= shown; });

    var visible = Math.min(shown, matched.length);
    var count = list.querySelector("[data-np-list-count]");
    if (count) {
      var noun = list.getAttribute("data-np-list-noun") || "items";
      var singular = list.getAttribute("data-np-list-noun-one") || noun;
      count.textContent = matched.length === rows.length
        ? rows.length + " " + (rows.length === 1 ? singular : noun)
        : matched.length + " of " + rows.length + " match";
    }
    var status = list.querySelector("[data-np-list-status]");
    if (status) status.textContent = "Showing " + visible + " of " + matched.length;
    var foot = list.querySelector("[data-np-list-foot]");
    if (foot) foot.hidden = matched.length <= pageSize;
    var more = list.querySelector("[data-np-list-more]");
    if (more) more.hidden = visible >= matched.length;
    var empty = list.querySelector("[data-np-list-empty]");
    if (empty) empty.hidden = rows.length === 0 || matched.length !== 0;
    if (typeof CustomEvent === "function" && typeof list.dispatchEvent === "function") {
      list.dispatchEvent(new CustomEvent("nakpanel:list-updated", { bubbles: true }));
    }
  }

  function sortList(list, columnIndex, button) {
    var body = list.querySelector("[data-np-list-body]");
    if (!body) return;
    var ascending = button.getAttribute("data-np-sorted") !== "asc";
    each("[data-np-list-sort]", list, function (other) {
      other.removeAttribute("data-np-sorted");
      var header = other.closest("th");
      if (header) header.removeAttribute("aria-sort");
    });
    button.setAttribute("data-np-sorted", ascending ? "asc" : "desc");
    var header = button.closest("th");
    if (header) header.setAttribute("aria-sort", ascending ? "ascending" : "descending");

    var rows = listRows(list);
    rows.sort(function (a, b) {
      var left = (a.children[columnIndex] || {}).textContent || "";
      var right = (b.children[columnIndex] || {}).textContent || "";
      return ascending
        ? left.trim().localeCompare(right.trim(), undefined, { numeric: true })
        : right.trim().localeCompare(left.trim(), undefined, { numeric: true });
    });
    rows.forEach(function (row) { body.appendChild(row); });
    applyList(list);
  }


  document.addEventListener("input", function (event) {
    var list = event.target.closest ? event.target.closest("[data-np-list]") : null;
    if (list && event.target.matches("[data-np-list-search]")) {
      list.dataset.npListShown = "";
      applyList(list);
    }
  });

  document.addEventListener("change", function (event) {
    var list = event.target.closest ? event.target.closest("[data-np-list]") : null;
    if (list && event.target.matches("[data-np-list-filter]")) {
      list.dataset.npListShown = "";
      applyList(list);
    }
  });

  document.addEventListener("click", function (event) {
    var sortButton = event.target.closest ? event.target.closest("[data-np-list-sort]") : null;
    if (sortButton) {
      var list = sortButton.closest("[data-np-list]");
      if (list) sortList(list, parseInt(sortButton.getAttribute("data-np-list-sort"), 10) || 0, sortButton);
      return;
    }
    var moreButton = event.target.closest ? event.target.closest("[data-np-list-more]") : null;
    if (moreButton) {
      var moreList = moreButton.closest("[data-np-list]");
      if (!moreList) return;
      var pageSize = parseInt(moreList.getAttribute("data-np-list-page-size"), 10) || 25;
      var shown = parseInt(moreList.dataset.npListShown, 10) || pageSize;
      moreList.dataset.npListShown = String(shown + pageSize);
      applyList(moreList);
    }
  });

  document.addEventListener("submit", function (event) {
    var onboardingForm = event.target && event.target.closest ? event.target.closest("form[data-np-onboarding]") : null;
    if (onboardingForm && ((window.NakpanelUI && window.NakpanelUI.fetch) || window.fetch)) {
      event.preventDefault();
      reviewHosting(onboardingForm, submitOnboardingForm);
      return;
    }
    var inlineToggleForm = event.target && event.target.closest ? event.target.closest("form[data-np-inline-toggle]") : null;
    if (inlineToggleForm) {
      event.preventDefault();
      var toggleCheckbox = inlineToggleForm.querySelector ? inlineToggleForm.querySelector('input[type="checkbox"]') : null;
      if (toggleCheckbox && inlineToggleForm.dataset.npInlineBusy !== "true") {
        submitInlineToggle(inlineToggleForm, toggleCheckbox, toggleCheckbox.checked);
      }
      return;
    }
	var sslRetry = event.target.closest('[data-np-setup-retry]');
	if (sslRetry && window.NakpanelUI) {
		event.preventDefault();
		if (sslRetry.dataset.npSubmitting === 'true') return;
		sslRetry.dataset.npSubmitting = 'true';setFormBusy(sslRetry,true);
		var retryPanel = sslRetry.closest('[data-np-setup-tracker]');
		window.NakpanelUI.fetch(sslRetry.action,{method:'POST',body:new URLSearchParams(new FormData(sslRetry)),headers:{'X-Nakpanel-SPA':'true'}}).then(function(response){return response.json();}).then(function(data){if(!data.ok)throw new Error(data.error||'SSL retry could not start.');trackSiteSetup(retryPanel,data);}).catch(function(error){renderSiteSetupProgress(retryPanel,{state:'attention',message:error.message||'Check SSL status before retrying.',can_retry_ssl:false});}).finally(function(){setFormBusy(sslRetry,false);sslRetry.dataset.npSubmitting='false';});
		return;
	}
    var databaseForm = event.target.closest('[data-np-domain-db-form]');
    if (databaseForm && window.fetch) {event.preventDefault();submitDomainDatabase(databaseForm);return;}
    var mailQueueFilter = event.target.closest("[data-np-mail-queue-filter]");
    if (mailQueueFilter && window.fetch) {
      event.preventDefault();
      loadMailQueue(mailQueueFilter);
      return;
    }
    var mailLogFilter = event.target.closest("[data-np-mail-log-filter]");
    if (mailLogFilter && window.fetch) {
      event.preventDefault();
      loadMailLogs(mailLogFilter);
      return;
    }
    var journalFilter = event.target.closest("[data-np-journal-filter]");
    if (journalFilter && window.fetch) {
      event.preventDefault();
      loadServerJournal(journalFilter);
      return;
    }
    var serverAdminForm = event.target.closest("[data-np-service-form], [data-np-reauth-form]");
    if (serverAdminForm && window.fetch) {
      event.preventDefault();
      submitServerAdminForm(serverAdminForm, event.submitter);
      return;
    }
    var phase26Form = event.target.closest("[data-np-database-form], [data-np-update-install-form], [data-np-power-form]");
    if (phase26Form && window.fetch) {
      event.preventDefault();
      var statusSelector = phase26Form.matches("[data-np-database-form]") ? "[data-np-database-operation]" :
        (phase26Form.matches("[data-np-power-form]") ? "[data-np-power-operation]" : "[data-np-update-operation]");
	      submitPhase26Form(phase26Form, statusSelector, event.submitter);
      return;
    }
	var policyForm = event.target.closest("[data-np-policy-builder]");
	if (policyForm) buildHostingPolicyPatch(policyForm);
	var sitePolicyForm = event.target.closest("[data-np-site-policy-builder]");
	if (sitePolicyForm) buildSitePolicyPatch(sitePolicyForm);
    else sitePolicyForm = event.target.closest("[data-np-site-policy-form]");
    prepareForms(document);
	if (sitePolicyForm && window.fetch) {
	  event.preventDefault();
	  submitSitePolicyForm(sitePolicyForm, event.submitter);
	  return;
	}
	var planEditorForm = event.target.closest("[data-np-plan-editor]");
	var planForm = event.target.closest('[data-np-plan-editor][action="/plans"]');
	if (planForm) {
	  if (!planSubmitBypass && document.getElementById("plan-preview-dialog")) {
        event.preventDefault();
        reviewPlan(planForm);
        return;
      }
      planSubmitBypass = false;
    }
	if (planEditorForm) planEditorForm.dataset.npDirty = "false";
	var v2Form = event.target.closest("[data-np-v2-create-site-form]");
	if (v2Form && window.fetch) {
	  event.preventDefault();
	  reviewHosting(v2Form, submitWebsiteV2);
	  return;
	}
	var subdomainForm = event.target.closest("[data-np-create-subdomain-form]");
	if (subdomainForm) {
	  updateSubdomainGate(subdomainForm.closest("dialog") || document);
	  if (subdomainForm.dataset.npGateBlocked === "true") { event.preventDefault(); return; }
	  if (window.NakpanelUI) { event.preventDefault(); submitSite(subdomainForm); }
	  return;
	}
	var form = event.target.closest("[data-np-create-site-form]");
    if (!form) {
      var dialogForm = event.target.closest('dialog form[method="post"]');
      if (!event.defaultPrevented && dialogForm && window.NakpanelUI &&
          !dialogForm.matches('[data-np-backup-create-form],[data-np-backup-remove-form]') &&
          /^(\/sites\/\d+\/(dns-records|dns-template\/reset|certificates\/custom)|\/backups|\/restores)$/.test(new URL(dialogForm.action, window.location.href).pathname)) {
        event.preventDefault();
        submitDialogForm(dialogForm, event.submitter);
      }
      return;
    }
    updateCreateGate(form.closest("dialog") || document);
    if (form.dataset.npGateBlocked === "true") { event.preventDefault(); return; }
    if (!window.NakpanelUI) return;
    event.preventDefault();
    submitSite(form);
  });

  document.addEventListener("input", function (event) {
    var form = event.target.closest("[data-np-create-subdomain-form]");
    if (form) updateSubdomainGate(form.closest("dialog") || document);
  });
  document.addEventListener('input',function(event){
    var form=event.target.closest('.np-domain-db-create-form');
    if(!form)return;
    if(event.target.name==='db_user')form.dataset.npUserEdited='true';
    if(event.target.name==='db_name' && form.dataset.npUserEdited!=='true')form.elements.db_user.value=event.target.value.toLowerCase();
  });
  function databaseStorageReport(storage) {
    function size(value) {
      if (value < 1024) return value + ' B';
      if (value < 1048576) return (value / 1024).toFixed(1) + ' KiB';
      return (value / 1048576).toFixed(2) + ' MiB';
    }
    var lines = ['Tables: ' + storage.tables, 'Data: ' + size(storage.data_bytes), 'Indexes: ' + size(storage.index_bytes),
      'Total: ' + size(storage.data_bytes + storage.index_bytes)];
    if (!storage.tables) lines.push('', 'No base tables yet.');
    else {
      lines.push('', 'Largest tables (including indexes)');
      storage.largest.forEach(function (item) {
        lines.push(size(item.bytes) + '  ' + JSON.stringify(item.table));
      });
    }
    return lines.join('\n');
  }

  var databaseDialogRequests = new WeakMap();
  async function openDatabaseConnection(button) {
    var dialog = document.getElementById('database-connection-dialog');
    var format = dialog.querySelector('[data-np-db-format]');
    var output = dialog.querySelector('[data-np-db-connection-output]');
    var help = dialog.querySelector('[data-np-db-connection-help]');
    var copy = dialog.querySelector('[data-np-db-copy-example]');
    var support = button.closest('[data-np-domain-databases]').dataset.npDbSupport;
    var id = button.dataset.npDbConnection;
    var controller = new AbortController();
    var signal = controller.signal;
    var version = 0;
    var previous = databaseDialogRequests.get(dialog);
    if (previous) previous.abort();
    databaseDialogRequests.set(dialog,controller);
    dialog.addEventListener('close', function () {
      if (!dialog.open) controller.abort();
    }, {signal:signal});
    format.value = 'summary';
    format.disabled = copy.disabled = true;
    help.textContent = '';
    output.textContent = 'Loading connection details…';
    if (!openDialog(dialog.id, button)) return;

    async function read(action) {
      var url = '/databases/' + id + '/' + action + (parseInt(support,10)>0 ? '?support_customer_id='+encodeURIComponent(support) : '');
      var response = await fetch(url,{credentials:'same-origin',headers:{Accept:'application/json'},signal:signal});
      var payload = await response.json();
      if (!response.ok || payload.ok === false || String(payload.database_id) !== id) throw new Error();
      return payload;
    }
    try {
      var info = await read('connection');
      if (signal.aborted) return;
      var wordpress = format.querySelector && format.querySelector('option[value="wordpress"]');
      if (wordpress) wordpress.disabled = wordpress.hidden = info.engine === 'pgsql';
      format.disabled = false;
      var examples = {
        summary:'Database: ' + info.database + '\nUser: ' + info.username + '\nHost: ' + info.host + (info.port ? '\nPort: ' + info.port : '\nSocket: ' + info.socket),
        laravel:info.laravel, wordpress:info.wordpress, pdo:info.pdo
      };
      async function show() {
        var current = ++version;
        var mode = format.value;
        copy.disabled = mode === 'storage';
        if (mode !== 'storage') {
          output.textContent = examples[mode];
          help.textContent = mode === 'summary' ? 'Use the password saved when creating the database. Reset it only if it is lost.' :
            'Replace YOUR_DATABASE_PASSWORD in your application. Keep passwords out of version control.';
          return;
        }
        output.textContent = 'Checking storage for ' + info.database + '…';
        help.textContent = '';
        try {
          var snapshot = await read('storage');
          if (signal.aborted || current !== version) return;
          output.textContent = info.database + '\n' + databaseStorageReport(snapshot.storage);
          help.textContent = info.engine === 'pgsql' ? 'PostgreSQL table and index sizes cover the public schema.' : 'MariaDB estimates for base tables only. Export sizes can differ. Open phpMyAdmin to import or export data.';
          copy.disabled = false;
        } catch (_) {
          if (signal.aborted || current !== version) return;
          output.textContent = 'Storage unavailable for ' + info.database + '.';
          help.textContent = 'Select this view again to retry or ask your provider to check database ownership.';
        }
      }
      format.addEventListener('change',show,{signal:signal});
      copy.addEventListener('click',async function () {
        var current = version;
        try {
          await navigator.clipboard.writeText(output.textContent);
          if (!signal.aborted && current === version) help.textContent = 'Copied. Example passwords are placeholders.';
        } catch (_) {
          if (!signal.aborted && current === version) help.textContent = 'Select and copy the text above manually.';
        }
      },{signal:signal});
      show();
    } catch (_) {
      if (!signal.aborted) output.textContent = 'Connection details are unavailable. Close this dialog and try again.';
    }
  }

  document.addEventListener('click',async function(event) {
    var button = event.target.closest('[data-np-db-generate], [data-np-db-copy], [data-np-db-reveal], [data-np-db-connection]');
    if (!button) return;
    if (button.hasAttribute('data-np-db-connection')) {
      await openDatabaseConnection(button);
      return;
    }
    var form=button.closest('form');
    var password=form.querySelector('[data-np-db-password]');
    var help=form.querySelector('[data-np-db-password-help]');
    if (button.hasAttribute('data-np-db-generate')) {password.value=generateDatabasePassword();help.textContent='Password generated. Copy and save it before submitting.';}
    if (button.hasAttribute('data-np-db-reveal')) {password.type=password.type==='password'?'text':'password';button.setAttribute('aria-label',password.type==='password'?'Show password':'Hide password');}
    if (button.hasAttribute('data-np-db-copy')) {
      try {if (!password.value) throw new Error();await navigator.clipboard.writeText(password.value);help.textContent='Password copied. Store it securely.';} catch (_) {help.textContent='Reveal and select the password to copy it manually.';}
    }
  });

  document.addEventListener("dragover", function (event) {
    var manager = event.target.closest && event.target.closest("[data-np-file-manager]");
    if (!manager || manager.hasAttribute("data-np-file-unavailable")) return;
    event.preventDefault();
    manager.classList.add("is-dragging");
  });

  document.addEventListener("dragleave", function (event) {
    var manager = event.target.closest && event.target.closest("[data-np-file-manager]");
    if (manager && (!event.relatedTarget || !manager.contains(event.relatedTarget))) manager.classList.remove("is-dragging");
  });

  function readFileEntry(entry) {
    return new Promise(function (resolve) {
      if (!entry) return resolve([]);
      if (entry.isFile && typeof entry.file === "function") {
        entry.file(function (file) {
          var rel = String(entry.fullPath || file.webkitRelativePath || file.name).replace(/^\/+/, "");
          resolve([{ file: file, relative: rel }]);
        }, function () {
          resolve([]);
        });
        return;
      }
      if (entry.isDirectory && typeof entry.createReader === "function") {
        var reader = entry.createReader();
        var collected = [];
        function readBatch() {
          reader.readEntries(function (batch) {
            if (!batch || !batch.length) {
              Promise.all(collected.map(readFileEntry)).then(function (groups) {
                resolve([].concat.apply([], groups));
              });
              return;
            }
            collected = collected.concat(Array.prototype.slice.call(batch));
            readBatch();
          }, function () {
            resolve([]);
          });
        }
        readBatch();
        return;
      }
      resolve([]);
    });
  }

  function collectDroppedEntries(dataTransfer) {
    var items = dataTransfer && dataTransfer.items;
    if (items && items.length) {
      var fsEntries = [];
      for (var i = 0; i < items.length; i += 1) {
        if (items[i] && typeof items[i].webkitGetAsEntry === "function") {
          var fsEntry = items[i].webkitGetAsEntry();
          if (fsEntry) fsEntries.push(fsEntry);
        }
      }
      if (fsEntries.length) {
        return Promise.all(fsEntries.map(readFileEntry)).then(function (groups) {
          var flattened = [].concat.apply([], groups);
          if (flattened.length) return flattened;
          var fallbackFiles = dataTransfer.files;
          return fallbackFiles ? Array.prototype.map.call(fallbackFiles, function (file) {
            return { file: file, relative: file.webkitRelativePath || file.name };
          }) : [];
        });
      }
    }
    var files = dataTransfer && dataTransfer.files;
    if (!files || !files.length) return Promise.resolve([]);
    return Promise.resolve(Array.prototype.map.call(files, function (file) {
      return { file: file, relative: file.webkitRelativePath || file.name };
    }));
  }

  document.addEventListener("drop", function (event) {
    var manager = event.target && event.target.closest && event.target.closest("[data-np-file-manager]");
    if (!manager || manager.hasAttribute("data-np-file-unavailable")) return;
    event.preventDefault();
    manager.classList.remove("is-dragging");
    collectDroppedEntries(event.dataTransfer).then(function (entries) {
      if (entries && entries.length) uploadFileQueue(manager, entries, null);
    });
  });

  // Run after document delegates and the navigation controller claim submits.
  window.addEventListener("submit", function (event) {
    if (event.defaultPrevented) return;
    var form = event.target && event.target.closest && event.target.closest("[data-np-dirty-guard]");
    if (!form || form.hasAttribute("data-np-editor-form")) return;
    form.dataset.npDirty = "false";
    var submits = form.querySelectorAll ? form.querySelectorAll("[data-np-dirty-submit]") : (form.querySelector && form.querySelector("[data-np-dirty-submit]") ? [form.querySelector("[data-np-dirty-submit]")] : []);
    Array.prototype.forEach.call(submits, function (submit) {
      if (submit) submit.disabled = false;
    });
    var bar = form.querySelector ? form.querySelector("[data-np-dirty-bar]") : null;
    if (bar) {
      bar.hidden = true;
      if (bar.classList) bar.classList.remove("is-visible");
    }
  });

  window.addEventListener("beforeunload", function (event) {
    var dirty = document.querySelector && document.querySelector('[data-np-dirty-guard][data-np-dirty="true"]');
    if (!dirty) return;
    event.preventDefault();
    event.returnValue = "";
  });

  document.addEventListener("keydown", function (event) {
    var openDialog = dialogs.top();
    if (openDialog && openDialog.id === "np-file-editor-drawer" && (event.metaKey || event.ctrlKey) && !event.altKey && String(event.key || "").toLowerCase() === "s") {
      event.preventDefault();
      var drawerForm = openDialog.querySelector && openDialog.querySelector("[data-np-ajax-editor]");
      if (drawerForm) ajaxSaveEditorForm(drawerForm);
      return;
    }
    var serviceMenu = event.target && event.target.closest && event.target.closest(".np-settings-service-menu");
    if (!openDialog && serviceMenu && ["ArrowDown", "ArrowUp", "Home", "End"].indexOf(event.key) !== -1) {
      event.preventDefault();
      closeServiceMenus(serviceMenu, false);
      serviceMenu.open = true;
      var commands = Array.prototype.slice.call(serviceMenu.querySelectorAll("button:not(:disabled)"));
      var at = commands.indexOf(event.target);
      var next = event.key === "End" || at < 0 && event.key === "ArrowUp" ? commands.length - 1 : event.key === "Home" || at < 0 ? 0 : (at + (event.key === "ArrowUp" ? -1 : 1) + commands.length) % commands.length;
      if (commands[next]) commands[next].focus();
      return;
    }
    if (event.key === "Tab" && openDialog) {
      var focusable = dialogs.focusable(openDialog);
      if (focusable.length) {
        var first = focusable[0];
        var last = focusable[focusable.length - 1];
        if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
        else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
      }
      return;
    }
    if (event.key === "ArrowDown" && event.target && event.target.matches && event.target.matches("[data-np-search-input]")) {
      var firstResult = document.querySelector("[data-np-search-results] a");
      if (firstResult) { event.preventDefault(); firstResult.focus(); }
      return;
    }
    if (event.key === "[" && !event.metaKey && !event.ctrlKey && !event.altKey) {
      var kbdTarget = event.target;
      var kbdTag = kbdTarget && kbdTarget.tagName ? String(kbdTarget.tagName).toLowerCase() : "";
      if (kbdTag === "input" || kbdTag === "textarea" || kbdTag === "select" || (kbdTarget && kbdTarget.isContentEditable)) return;
      if (openDialog || (kbdTarget && kbdTarget.closest && kbdTarget.closest("dialog[open]"))) return;
      if (typeof window.matchMedia === "function" && window.matchMedia("(max-width: 760px)").matches) return;
      var hasToggle = (document.querySelector && document.querySelector("[data-np-sidebar-toggle]")) ||
        (document.querySelectorAll && document.querySelectorAll("[data-np-sidebar-toggle]").length > 0);
      if (!hasToggle) return;
      if (event.preventDefault) event.preventDefault();
      toggleSidebar();
      return;
    }
    if (event.key !== "Escape") return;
    dismissFileContextMenu();
    if (openDialog) { event.preventDefault(); closeDialog(openDialog); return; }
    if (document.querySelector && document.querySelector("dialog[open]")) return;
    closeServiceMenus(null, true);
    each(".np-dns-action-menu[open]", document, function (menu) { menu.open = false; });
    setMenu(false);
    var results = document.querySelector("[data-np-search-results]");
    if (results) results.hidden = true;
  });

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
  if (window.NakpanelUI) {
    window.NakpanelUI.toggleSidebar = toggleSidebar;
    window.NakpanelUI.toggleTheme = toggleTheme;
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

  if (window.NakpanelUI) {
    window.NakpanelUI.toggleSidebar = toggleSidebar;
    window.NakpanelUI.toggleTheme = toggleTheme;
  }

  function formatPulseBytes(value) {
    var bytes = Number(value || 0);
    if (!bytes) return "0 B";
    var units = ["B", "KB", "MB", "GB", "TB"];
    var index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    var scaled = bytes / Math.pow(1024, index);
    return scaled.toFixed(index > 0 && scaled < 10 ? 1 : 0) + " " + units[index];
  }

  function formatPulseUptime(seconds) {
    var total = Math.floor(Number(seconds || 0));
    if (!(total > 0)) return "Unknown";
    var days = Math.floor(total / 86400);
    var hours = Math.floor((total % 86400) / 3600);
    var mins = Math.floor((total % 3600) / 60);
    if (days > 0) return days + "d " + hours + "h";
    if (hours > 0) return hours + "h " + mins + "m";
    if (mins === 0) mins = 1;
    return mins + "m";
  }

  function setPulseMeter(meter, pct) {
    if (!meter) return;
    var clamped = Math.max(0, Math.min(100, Math.round(pct)));
    if (meter.style) meter.style.width = clamped + "%";
    if (typeof meter.value === "number") meter.value = clamped;
    meter.setAttribute("aria-valuenow", String(clamped));
  }

  function pulseServiceEntry(item, isPHP) {
    if (!item) return null;
    if (isPHP) {
      var phpID = String(item.service_id || (item.version ? "php-" + item.version : item.id) || "").toLowerCase().trim();
      var phpRaw = String(item.state || "").toLowerCase().trim();
      var phpPill = "np-pill-pend";
      var phpState = "Stopped";
      if (phpRaw === "active" || phpRaw === "running" || phpRaw === "ready") {
        phpPill = "np-pill-ok";
        phpState = "Running";
      } else if (phpRaw === "failed" || phpRaw === "degraded") {
        phpPill = "np-pill-fail";
        phpState = phpRaw === "degraded" ? "Degraded" : "Failed";
      } else if (phpRaw === "unavailable") {
        phpPill = "np-pill-pend";
        phpState = "Unavailable";
      } else if (phpRaw && phpRaw !== "stopped" && phpRaw !== "inactive") {
        phpState = item.state;
      }
      return {
        id: phpID,
        altId: item.version ? ("php-" + String(item.version).trim()).toLowerCase() : "",
        label: item.version ? "PHP " + item.version : (item.id || phpID || "PHP"),
        state: phpState,
        pillClass: phpPill
      };
    }
    var svcID = String(item.id || "").toLowerCase().trim();
    var rawState = String(item.active_state || "").toLowerCase().trim();
    var res = String(item.result || "").toLowerCase().trim();
    var pillClass = "np-pill-pend";
    var state = "Stopped";
    if (!item.available) {
      pillClass = "np-pill-pend";
      state = "Unavailable";
    } else if ((res && res !== "success") || rawState === "failed" || rawState === "degraded") {
      pillClass = "np-pill-fail";
      state = rawState === "degraded" ? "Degraded" : "Failed";
    } else if (rawState === "active" || rawState === "running" || rawState === "ready") {
      pillClass = "np-pill-ok";
      state = "Running";
    } else if (rawState && rawState !== "inactive" && rawState !== "stopped") {
      state = item.active_state;
    }
    return {
      id: svcID,
      altId: "",
      label: item.display_name || item.id || "service",
      state: state,
      pillClass: pillClass
    };
  }

  function loadCockpitPulse(pulse) {
    if (!pulse || !window.fetch) return;
    var signal = lifetime(pulse);
    var fetchFn = (window.NakpanelUI && window.NakpanelUI.fetch) ? window.NakpanelUI.fetch : fetch;
    fetchFn("/tools-settings/inventory", {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: signal
    })
      .then(function (response) { return response.json(); })
      .then(function (payload) {
        if (signal.aborted || pulse.isConnected === false) return;
        var inv = payload && payload.inventory;
        if (!inv) return;

        var hostEl = pulse.querySelector("[data-np-pulse-host]");
        if (hostEl) {
          var hostParts = [];
          if (inv.hostname) hostParts.push(inv.hostname);
          if (inv.operating_system) hostParts.push(inv.operating_system);
          var hostText = hostParts.length ? hostParts.join(" · ") : "Host telemetry";
          if (payload.cached === true) hostText += " · cached";
          hostEl.textContent = hostText;
        }

        var load1 = Array.isArray(inv.load_average) && inv.load_average.length ? Number(inv.load_average[0]) : null;
        var cpus = Number(inv.cpu_count || 1);
        var cpuEl = pulse.querySelector("[data-np-pulse-cpu]");
        if (cpuEl) cpuEl.textContent = load1 !== null ? (load1.toFixed(2) + (inv.cpu_count ? " (" + inv.cpu_count + " CPU)" : "")) : "Unavailable";
        if (load1 !== null) setPulseMeter(pulse.querySelector("[data-np-pulse-cpu-meter]"), (load1 / Math.max(1, cpus)) * 100);

        var mem = inv.memory || {};
        var memTotal = Number(mem.total_bytes || 0);
        var memAvail = Number(mem.available_bytes || 0);
        var memUsed = Math.max(0, memTotal - memAvail);
        var memPct = memTotal > 0 ? Math.max(0, Math.min(100, Math.round((memUsed / memTotal) * 100))) : 0;
        var ramEl = pulse.querySelector("[data-np-pulse-ram]");
        var ramDetailEl = pulse.querySelector("[data-np-pulse-ram-detail]");
        if (ramEl && memTotal > 0) ramEl.textContent = memPct + "%";
        if (ramDetailEl && memTotal > 0) ramDetailEl.textContent = formatPulseBytes(memUsed) + " / " + formatPulseBytes(memTotal);
        if (memTotal > 0) setPulseMeter(pulse.querySelector("[data-np-pulse-ram-meter]"), memPct);

        var fsList = Array.isArray(inv.filesystems) ? inv.filesystems : [];
        var rootFS = fsList.find(function (fs) { return fs && fs.mountpoint === "/"; }) || fsList[0];
        if (rootFS && Number(rootFS.total_bytes || 0) > 0) {
          var diskTotal = Number(rootFS.total_bytes);
          var diskUsed = Math.max(0, diskTotal - Number(rootFS.available_bytes || 0));
          var diskPct = Math.max(0, Math.min(100, Math.round((diskUsed / diskTotal) * 100)));
          var diskEl = pulse.querySelector("[data-np-pulse-disk]");
          var diskDetailEl = pulse.querySelector("[data-np-pulse-disk-detail]");
          if (diskEl) diskEl.textContent = diskPct + "%";
          if (diskDetailEl) diskDetailEl.textContent = formatPulseBytes(diskUsed) + " / " + formatPulseBytes(diskTotal);
          setPulseMeter(pulse.querySelector("[data-np-pulse-disk-meter]"), diskPct);
        }

        var uptimeEl = pulse.querySelector("[data-np-pulse-uptime]");
        if (uptimeEl) uptimeEl.textContent = formatPulseUptime(inv.uptime_seconds);

        var statusEl = pulse.querySelector("[data-np-pulse-status]");
        if (statusEl) {
          var st = String(inv.status || "unknown").toLowerCase();
          statusEl.textContent = st;
          statusEl.className = "np-pill " + (st === "healthy" ? "np-pill-ok" : (st === "critical" || st === "degraded" ? "np-pill-fail" : "np-pill-pend"));
        }

        var services = Array.isArray(inv.services) ? inv.services : [];
        var phpHandlers = Array.isArray(inv.php_handlers) ? inv.php_handlers : [];
        var merged = [];
        var byID = {};
        services.forEach(function (svc) {
          var entry = pulseServiceEntry(svc, false);
          if (!entry) return;
          merged.push(entry);
          if (entry.id) byID[entry.id] = entry;
        });
        phpHandlers.forEach(function (handler) {
          var entry = pulseServiceEntry(handler, true);
          if (!entry) return;
          if (!byID[entry.id] && (!entry.altId || !byID[entry.altId])) merged.push(entry);
          if (entry.id && !byID[entry.id]) byID[entry.id] = entry;
          if (entry.altId && !byID[entry.altId]) byID[entry.altId] = entry;
        });

        var servicesBox = pulse.querySelector("[data-np-pulse-services]");
        if (servicesBox) {
          var existingPills = servicesBox.querySelectorAll("[data-np-pulse-service]");
          if (existingPills.length) {
            existingPills.forEach(function (pill) {
              var id = String(pill.getAttribute("data-np-pulse-service") || "").toLowerCase().trim();
              var match = byID[id];
              if (!match) return;
              var existingText = String(pill.textContent || "");
              var colonIdx = existingText.indexOf(":");
              var pillLabel = colonIdx > 0 ? existingText.slice(0, colonIdx).trim() : match.label;
              pill.className = "np-pill " + match.pillClass;
              pill.textContent = pillLabel + ": " + match.state;
            });
          } else {
            servicesBox.replaceChildren();
            merged.slice(0, 8).forEach(function (entry) {
              var pill = document.createElement("span");
              pill.className = "np-pill " + entry.pillClass;
              pill.setAttribute("data-np-pulse-service", entry.id || "");
              pill.textContent = entry.label + ": " + entry.state;
              servicesBox.appendChild(pill);
            });
          }
        }
        if (pulse.dataset) pulse.dataset.npPulseLoaded = "true";
      })
      .catch(function () {});
  }

  document.addEventListener("click", function (event) {
    var target = event.target;
    if (!target || !target.closest) return;
    if (!target.closest(".np-file-context-menu")) dismissFileContextMenu();

    var sidebarBtn = target.closest("[data-np-sidebar-toggle]");
    if (sidebarBtn) {
      event.preventDefault();
      toggleSidebar();
      return;
    }
    var themeBtn = target.closest("[data-np-theme-toggle]");
    if (themeBtn) {
      event.preventDefault();
      toggleTheme();
      return;
    }
    var dirtyReset = target.closest("[data-np-dirty-reset]");
    if (dirtyReset) {
      var resetForm = dirtyReset.closest("[data-np-dirty-guard]") || dirtyReset.form;
      if (resetForm) {
        event.preventDefault();
        if (typeof resetForm.reset === "function") resetForm.reset();
        if (resetForm.elements) {
          Array.prototype.forEach.call(resetForm.elements, function (ctrl) {
            if (!ctrl) return;
            var t = String(ctrl.type || "").toLowerCase();
            if (t !== "hidden" && t !== "submit" && t !== "button" && t !== "reset" && t !== "image" && typeof ctrl.dispatchEvent === "function") {
              ctrl.dispatchEvent(new Event("change", { bubbles: true }));
            }
          });
        }
        setFormDirtyState(resetForm, false);
      }
      return;
    }
  });

  document.addEventListener("dblclick", function (event) {
    var target = event.target;
    if (!target || !target.closest || target.closest("a, button, input, summary, details, select, textarea")) return;
    var row = target.closest('[data-np-file-row][data-editable="true"]');
    if (!row || !document.getElementById("np-file-editor-drawer")) return;
    var editLink = row.querySelector('.np-file-menu a[href*="/files/edit"]');
    var editURL = (row.dataset && row.dataset.editUrl) || (editLink && editLink.href);
    if (!editURL) return;
    event.preventDefault();
    openFileEditorDrawer(editURL, row);
  });

  document.addEventListener("contextmenu", function (event) {
    var target = event.target;
    if (!target || !target.closest) return;
    var manager = target.closest("[data-np-file-manager]");
    if (!manager || manager.hasAttribute("data-np-file-unavailable")) return;
    var row = target.closest("[data-np-file-row]");
    if (!row) return;
    event.preventDefault();
    openFileContextMenu(row, event.clientX || 0, event.clientY || 0);
  });

  document.addEventListener("scroll", function () {
    dismissFileContextMenu();
  }, true);

  document.addEventListener("nakpanel:navigated", function () {
    dismissFileContextMenu();
  });

  document.addEventListener("cancel", function (event) {
    var target = event.target;
    if (target && target.id === "np-file-editor-drawer" && target.querySelector && target.querySelector('[data-np-editor-form][data-np-dirty="true"]')) {
      event.preventDefault();
      event.stopImmediatePropagation();
      closeDialog(target);
    }
  }, true);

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

  document.addEventListener("change", function (event) {
    var checkbox = event.target && event.target.matches && event.target.matches('input[type="checkbox"]') ? event.target : null;
    var inlineForm = checkbox && checkbox.closest && checkbox.closest("form[data-np-inline-toggle]");
    if (!inlineForm || inlineForm.dataset.npInlineBusy === "true") return;
    submitInlineToggle(inlineForm, checkbox, !checkbox.checked);
  });

  document.addEventListener("np:operations-updated",loadServiceOperations);
  document.addEventListener("nakpanel:operations-update", loadServiceOperations);

  function mount(root) {
    prepareForms(root);
    syncShellToggles(root);
    mountEach("[data-np-list]", root, applyList);
    mountEach("[data-np-cockpit-pulse]", root, loadCockpitPulse);
    initDatabaseRefresh(root);
    initSiteLogs(root);
    mountEach("[data-np-error-back]", root, function (button) {
      button.addEventListener("click", function () {
        if (window.history && window.history.length > 1) window.history.back();
        else if (window.location) window.location.assign("/dashboard");
      });
    });
    var searchParams = new URLSearchParams((window.location && window.location.search) || "");
    var requestedDrawer = searchParams.get("drawer");
    each("dialog[data-np-dialog]", root, function (dialog) {
      dialogs.prepare(dialog);
      if (dialog.open && dialog.id === requestedDrawer && claim(dialog, "drawer-fallback")) {
        // A server-open fallback is nonmodal. Close it before showModal so the
        // shared controller can own focus, the backdrop and closing behavior.
        dialog.close();
        openDialog(dialog.id, null);
      }
    });
    if (root && root.matches && root.matches('dialog[data-np-dialog]')) dialogs.prepare(root);
    updateCreateGate(root);
    updateSubdomainGate(root);
    mountEach("[data-np-v2-create-site-form]", root, mountHostingChoice);
    if (searchParams.get("add") === "subdomain") {
      var subdomainDialog = root && root.querySelector ? root.querySelector(".np-subdomain-dialog") : null;
      if (subdomainDialog) {
        openDialog(subdomainDialog.id, null);
        if (window.location && window.history && typeof window.history.replaceState === "function") {
          var cleanURL = new URL(window.location.href);
          cleanURL.searchParams.delete("add");
          window.history.replaceState(window.history.state, "", cleanURL.pathname + cleanURL.search + cleanURL.hash);
        }
      }
    }
    if (root === document || (root && root.querySelector && root.querySelector("form[data-np-onboarding], [data-np-customer-mode]"))) updateOnboarding(root);
    mountEach("[data-np-bulk-form]", root, updateBulkForm);
    mountEach("[data-np-unlimited]", root, updateUnlimited);
    mountEach("[data-np-file-manager]", root, updateFileSelection);
    mountEach("[data-np-settings-search]", root, function (search) {
      var page = search.closest(".np-settings-page");
      var clear = page.querySelector("[data-np-settings-clear]");
      var signal = lifetime(search);
      // The fragment belongs to this history entry, so Back restores both
      // the filter and the router's scroll position without a server request.
      search.value = new URLSearchParams(window.location.hash.slice(1)).get("find") || "";
      filterSettings(search.value);
      function update() {
        filterSettings(search.value);
        var url = new URL(window.location.href);
        url.hash = search.value ? new URLSearchParams({find:search.value}).toString() : "";
        window.history.replaceState(window.history.state, "", url);
      }
      search.addEventListener("input", update, {signal:signal});
      clear.addEventListener("click", function () { search.value = ""; update(); search.focus(); }, {signal:signal});
    });
    initializeDirtyForms(root);
    initTLSRefresh(root);
    initSiteSetupProgress(root);
    initializeSubscriptionTabs(root);
    initializeDNSFilters(root);
    initializeDNSSettingsTabs(root);
    initializeDNSRecordForms(root);
    initializeCodeEditor(root);
    initializePHPApplicationWorkspace(root);
    initializeWordPressUninstall(root);
    mountEach('[data-np-wordpress-progress]', root, function (panel) {
      var signal = lifetime(panel);
      var timer = window.setInterval(function () {
        if (signal.aborted || document.hidden || (document.querySelector && (document.querySelector('#main-content[aria-busy="true"]') || document.querySelector("dialog[open]") || document.querySelector('[data-np-dirty-guard][data-np-dirty="true"]')))) return;
        refreshPage();
      }, 8000);
      signal.addEventListener('abort', function () { window.clearInterval(timer); }, {once:true});
    });
    mountEach("[data-np-service-refresh]", root, function (button) {
      button.addEventListener("click", function () {
        var label = button.querySelector("[data-np-service-refresh-label]");
        button.disabled = true;
        if (label) label.textContent = "Refreshing…";
        loadServerInventory().then(function (fresh) {
          if(!fresh){if(label)label.textContent="Try again";return;}
          if (!document.querySelector("[data-np-focus-services]")) {
            if (label) label.textContent = "Refresh";
            return;
          }
          return loadServiceOperations().then(function(checked){
            if(checked && serviceTracker && serviceTracker.clearUncertain()){
              var notice=document.querySelector("[data-np-service-operation]");
              if(notice){notice.hidden=false;notice.textContent="Current service state checked. The earlier request may have completed; review Tasks before choosing another action.";}
            }
          if (label) label.textContent = "Refreshed";
          later(button, function () {
            if (label) label.textContent = "Refresh";
          }, 1200);
          });
        }, function () {
          if (label) label.textContent = "Try again";
        }).then(function () {
          button.disabled = false;
        });
      });
    });
    mountEach("[data-np-update-refresh]", root, function (button) {
      button.addEventListener("click", function () {
        var label = button.querySelector("[data-np-update-refresh-label]");
        if (label) label.textContent = "Refreshing…";
        loadServerUpdates(false).then(function (success) {
          if (label) label.textContent = success ? "Inventory refreshed" : "Try again";
          if (success) later(button, function () { label.textContent = "Refresh inventory"; }, 1200);
        });
      });
    });
    if (!document.querySelector("[data-np-components]")) {
      mountEach("[data-np-settings-inventory]", root, function () { loadServerInventory(); });
    }
    mountEach("[data-np-journal-entries]", root, function () { loadServerJournal(); });
    mountEach("[data-np-update-packages]", root, function () { loadServerUpdates(false); });
    mountEach("[data-np-mail-status]", root, function () { loadMailStatus(); });
    mountEach("[data-np-security-state]", root, function () { loadServerSecurity(); });
    // Route mounts finish before the shell restores focus and scroll. Handle
    // managed service rows separately when their inventory arrives.
    mountEach(".np-settings-focus, .np-plan-editor", root, function (section) {
      var hash = window.location.hash;
      if (!/^#(firewall|ssh|malware|filter|incremental|postgresql|nodejs|python|waf|plan-(applications|wordpress|recovery|security|access|dnssec|filter))$/.test(hash)) return;
      var target = section.querySelector(hash);
      if (target) window.requestAnimationFrame(function () {
        if (target.isConnected && window.location.hash === hash && !target.closest("[hidden]")) {
          if (!target.hasAttribute("tabindex")) target.setAttribute("tabindex", "-1");
          target.focus({preventScroll:true});
          target.scrollIntoView({block:"start"});
          // Archive history and security tables expand above these links.
          // Follow the initial layout changes only while the link owns focus.
          if (!window.ResizeObserver || !/^#(incremental|malware|firewall|ssh)$/.test(hash)) return;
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
    });
    bindSecurityControls(root);
    mountEach("[data-np-backup-state]", root, function () { loadServerBackups(); });
    bindBackupControls(root);
    mountEach("[data-np-delivery-nav]", root, function (nav) {
      var signal = lifetime(nav);
      function select() {
        var active = window.location.hash === "#delivery-logs" ? "#delivery-logs" : "#queue";
        each("a", nav, function (link) {
          var panel = document.getElementById(link.hash.slice(1));
          panel.hidden = link.hash !== active;
          if (panel.hidden) {
            link.removeAttribute("aria-current");
            var rows = panel.querySelector("[data-np-mail-queue-rows]");
            if (rows && rows.npQueueRead) {
              rows.npQueueRead.abort();
              panel.dataset.refreshQueue = "true";
            }
          } else {
            link.setAttribute("aria-current", "page");
            if (claim(panel, "load") || panel.dataset.refreshQueue) {
              delete panel.dataset.refreshQueue;
              if (active === "#queue") loadMailQueue();
              else loadMailLogs();
            }
          }
        });
      }
      each("a", nav, function (link) {
        link.addEventListener("click", function (event) {
          if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
          event.preventDefault();
          window.history.replaceState(window.history.state, "", link.hash);
          select();
        });
      });
      window.addEventListener("hashchange", select, {signal: signal});
      select();
    });
    mountEach("[data-np-database-rows]", root, function () { loadDatabaseAdmin(); });
  }
  lifecycle.onMount(mount);
  if (lifecycle.onUnmount) lifecycle.onUnmount(function (root) {
    if (pendingPlanForm && (pendingPlanSignal.aborted || pendingPlanForm === root || root.contains(pendingPlanForm))) {
      pendingPlanForm = null;
      pendingPlanSignal = null;
      planSubmitBypass = false;
    }
    dialogs.unmount(root);
  });
  mount(document);
})();
