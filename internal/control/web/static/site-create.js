/* Add website and Add subscription. Needs site-setup.js. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var askConfirmation = kit.askConfirmation, clearSensitiveInputs = kit.clearSensitiveInputs, closeDialog = kit.closeDialog,
    csrfToken = kit.csrfToken, each = kit.each, lifetime = kit.lifetime, mountEach = kit.mountEach,
    refusal = kit.refusal, resetPasswordToggle = kit.resetPasswordToggle, setFormBusy = kit.setFormBusy,
    showFieldRefusal = kit.showFieldRefusal, showToastNotice = kit.showToastNotice;
  var trackSiteSetup = ui.siteSetup.track;

  var customerSelectOptionCache = new WeakMap();

  var planSelectOptionCache = new WeakMap();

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
      if (gate) gate.hidden = !(hasPlan && createChecked && versions.length === 0);

      var submit = form.querySelector('button[type="submit"]');
      if (submit) {
        submit.disabled = Boolean(block) || !hasPlan || (createChecked && versions.length === 0) || (typeof form.getAttribute === "function" && form.getAttribute("aria-busy") === "true");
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
    if (ui.forms && ui.forms.clearErrors) ui.forms.clearErrors(form);
    // Catch a mistyped domain here, not after the review.
    if ((!fields.create_site || fields.create_site.checked) && !/^[^\s.]+(\.[^\s.]+)+$/.test(normalizeOnboardingDomain(fields.domain.value))) {
      showFieldRefusal(form, refusal({field: "domain", error: "Enter a full domain name, such as example.com."}));
      return;
    }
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
    askConfirmation(details.join("\n"), button, button).then(function (approved) {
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
        throw refusal(payload, "Could not create subscription.");
      }
      if (form.dataset) form.dataset.npDirty = "false";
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
        link.className = "np-btn np-btn-primary";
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
      if (showFieldRefusal(form, error)) return;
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
    if (!blocked && kind && data.phpVersions === "") {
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
    var pageSignal = lifetime(form);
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
        if (!response.ok || !data.ok) throw refusal(data, "Website setup could not start.");
        return data;
      });
    }).then(function (data) {
      if (form.isConnected === false || pageSignal.aborted) return;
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
      if (form.isConnected === false || pageSignal.aborted) return;
	  if ([400,401,403,404,409,422,429].indexOf(error.status) !== -1) confirmedRejection = true;
	  form.dataset.npSubmitting = confirmedRejection ? 'false' : 'true';
      updateV2CreateGate(form);
      var atField = confirmedRejection && showFieldRefusal(form, error);
      if (gate) { gate.textContent = atField ? 'Correct the highlighted field to continue.' : confirmedRejection ? (error.message || "Website setup could not start.") : 'Creation could not be confirmed. Check Websites before trying again; setup may already be running.'; gate.setAttribute("role", "alert"); }
      if (submit && !submit.disabled && !atField) submit.focus();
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

  function onboardingScope(target) {
    return target.closest("form[data-np-onboarding]") || document;
  }

  // The drawer keeps its form between openings, so each opening starts clean.
  function resetOnboarding(dialog) {
    var form = dialog.querySelector("form[data-np-onboarding]");
    if (!form) return;
    var customers = form.querySelector("[data-np-customer-select]"), plans = form.querySelector("[data-np-onboarding-plan]");
    [[customers, customerSelectOptionCache], [plans, planSelectOptionCache]].forEach(function (pair) {
      if (!pair[0] || typeof pair[0].replaceChildren !== "function") return;
      var options = cachedSelectOptions(pair[1], pair[0]);
      if (options.length) pair[0].replaceChildren.apply(pair[0], options);
    });
    if (typeof form.reset === "function") form.reset();
    if (ui.forms && ui.forms.clearErrors) ui.forms.clearErrors(form);
    kit.setFormBusy(form, false);
    var filter = form.querySelector("[data-np-customer-filter]");
    if (filter) filter.value = "";
    var name = form.querySelector("[data-np-onboarding-name]");
    if (name && name.dataset) delete name.dataset.npManualName;
    var ssl = form.querySelector("[data-np-onboarding-ssl]");
    if (ssl && ssl.dataset) delete ssl.dataset.npSslManual;
    if (plans && plans.dataset) delete plans.dataset.npLastPlan;
    each("details", form, function (details) { details.open = false; });
    clearSensitiveInputs(form);
    var error = dialog.querySelector("[data-np-onboarding-error]");
    if (error) {
      error.hidden = true;
      error.textContent = "";
    }
  }

  kit.beforeDialogClose(function (dialog) {
    if (!dialog.open || dialog.id !== "subscription-onboarding-dialog") return true;
    var form = dialog.querySelector("form[data-np-onboarding]");
    if (!form || form.dataset.npDirty !== "true") return true;
    return askConfirmation("Discard unsaved subscription details?", {textContent:"Discard changes"}, document.activeElement).then(function (confirmed) {
      if (confirmed) form.dataset.npDirty = "false";
      return confirmed;
    });
  });

  kit.onDialog("close", function (dialog) {
    if (dialog.id === "subscription-onboarding-dialog") clearSensitiveInputs(dialog);
  });

  kit.onDialog("reset", function (dialog) {
    if (dialog.id === "subscription-onboarding-dialog") resetOnboarding(dialog);
  });

  kit.onDialog("prepare", function (dialog, trigger) {
    if (dialog.id === "subscription-onboarding-dialog" && trigger && trigger.getAttribute && trigger.getAttribute("data-np-dialog-prefill")) {
      var existing = dialog.querySelector('input[name="customer_mode"][value="existing"]');
      if (existing) existing.checked = true;
    }
    var form = dialog.querySelector("form[data-np-onboarding]");
    if (form) {
      updateOnboarding(dialog);
      form.dataset.npDirty = "false";
    }
  });

  document.addEventListener("change", function (event) {
    var target = event.target;
    if (target.matches('[data-np-creation-php], [data-np-v2-create-site-form] select[name="subscription_id"], [data-np-v2-create-site-form] select[name="source"]')) updateV2CreateGate(target.closest("form"));
    if (target.matches('input[name="customer_mode"], [data-np-create-first-site], [data-np-onboarding-type], [data-np-onboarding] select[name="source"], [data-np-onboarding-plan], [data-np-onboarding-login-toggle], [data-np-onboarding-ssl], [data-np-onboarding-php], [data-np-customer-select]')) {
      if (target.matches("[data-np-onboarding-ssl]") && target.dataset) target.dataset.npSslManual = target.checked ? "false" : "true";
      updateOnboarding(onboardingScope(target));
    }
  });

  document.addEventListener("input", function (event) {
    var target = event.target;
    if (target.matches("[data-np-onboarding-domain]")) updateOnboarding(onboardingScope(target));
    if (target.matches("[data-np-onboarding-name]")) {
      if (target.dataset) target.dataset.npManualName = target.value.trim() ? "true" : "false";
      updateOnboarding(onboardingScope(target));
    }
    if (target.matches("[data-np-customer-filter]")) {
      var form = target.closest("form[data-np-onboarding]");
      filterCustomerSelect(form && form.querySelector("[data-np-customer-select]"), target.value);
    }
    if (target.matches('input[name="customer_name"], input[name="customer_email"], input[name="company"]')) {
      var ownerForm = target.closest("form[data-np-onboarding]");
      if (ownerForm) updateOnboarding(ownerForm);
    }
  });

  document.addEventListener("focusout", function (event) {
    if (!event.target.matches || !event.target.matches("[data-np-onboarding-domain]")) return;
    event.target.value = normalizeOnboardingDomain(event.target.value);
    updateOnboarding(onboardingScope(event.target));
  });

  document.addEventListener("submit", function (event) {
    var onboarding = event.target.closest("form[data-np-onboarding]");
    var website = !onboarding && event.target.closest("[data-np-v2-create-site-form]");
    if (!onboarding && !website) return;
    event.preventDefault();
    if (onboarding) reviewHosting(onboarding, submitOnboardingForm);
    else reviewHosting(website, submitWebsiteV2);
  });

  kit.start(function (root) {
    mountEach("[data-np-v2-create-site-form]", root, mountHostingChoice);
    if (root.querySelector("form[data-np-onboarding], [data-np-customer-mode]")) updateOnboarding(root);
  });
})();
