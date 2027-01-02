/* Plan editor: tabs, checks before saving and the hosting policy. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var csrfToken = kit.csrfToken, each = kit.each, lifetime = kit.lifetime, openDialog = kit.openDialog;

  var planSubmitBypass = false;

  var pendingPlanForm = null;

  var pendingPlanSignal = null;

  var planPreviewGenerations = new WeakMap();

  function selectPlanTab(tab, updateURL) {
    if (!tab) return;
    each("[data-np-plan-tab]", document, function (link) {
      var active = link.getAttribute("data-np-plan-tab") === tab;
      link.classList.toggle("is-active", active);
      link.setAttribute("aria-current", active ? "page" : "false");
      // Validation can select a tab beyond the visible mobile tab strip.
      var nav = link.parentElement;
      if (active && nav && nav.scrollWidth > nav.clientWidth) {
        var item = link.getBoundingClientRect(), bounds = nav.getBoundingClientRect();
        if (item.left < bounds.left || item.right > bounds.right) {
          nav.scrollLeft += item.left - bounds.left - (nav.clientWidth - item.width) / 2;
        }
      }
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
      "[data-np-preview-disk]": preview.committed_disk_mb < 0 ? "Unlimited" : ui.format.megabytes(preview.committed_disk_mb)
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
        resellerValue.textContent = ui.format.megabytes(preview.reseller_committed_disk_mb) + " of " + ui.format.megabytes(preview.reseller_capacity_mb);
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
    }, "No limit changes.");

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
      row.className = "np-notice np-notice-fail";
      row.textContent = message;
      return row;
    }, "");
    var blockers = document.querySelector("[data-np-preview-blockers]");
    if (blockers && (!preview.blocking_reasons || !preview.blocking_reasons.length)) blockers.hidden = true;

    renderPreviewList("[data-np-preview-warnings]", preview.warnings, function (message) {
      var row = document.createElement("p");
      row.className = "np-notice";
      row.textContent = message;
      return row;
    }, "");
    var warnings = document.querySelector("[data-np-preview-warnings]");
    if (warnings && (!preview.warnings || !preview.warnings.length)) warnings.hidden = true;

    var warning = document.querySelector("[data-np-preview-warning]");
    if (warning) {
      warning.textContent = preview.warning || (preview.allowed === false ? "Resolve the issues below before saving." : "Capacity checks passed.");
      warning.classList.toggle("np-notice-fail", !preview.allowed);
    }
    var confirm = document.querySelector("[data-np-plan-confirm-submit]");
    if (confirm) confirm.disabled = !preview.allowed;
  }

  function clearPlanPreview() {
    each("[data-np-preview-synced], [data-np-preview-locked], [data-np-preview-custom], [data-np-preview-disk]", document, function (target) {
      target.textContent = "—";
    });
    each("[data-np-preview-changes], [data-np-preview-impacts], [data-np-preview-capabilities], [data-np-preview-blockers], [data-np-preview-warnings]", document, function (target) {
      target.replaceChildren();
      target.hidden = true;
    });
    var resellerRow = document.querySelector("[data-np-preview-reseller-row]");
    if (resellerRow) resellerRow.hidden = true;
    var confirm = document.querySelector("[data-np-plan-confirm-submit]");
    if (confirm) confirm.disabled = true;
  }

  function planSubmits(form) {
    return Array.prototype.slice.call(form.querySelectorAll("[data-np-plan-submit]"));
  }

  function invalidatePlanPreview(event) {
    if (!pendingPlanForm || event.target.closest("[data-np-plan-editor]") !== pendingPlanForm) return;
    planSubmits(pendingPlanForm).forEach(function (button) { button.disabled = false; });
    pendingPlanForm = null;
    pendingPlanSignal = null;
    clearPlanPreview();
  }

  document.addEventListener("input", invalidatePlanPreview);
  document.addEventListener("change", invalidatePlanPreview);
  document.addEventListener("reset", invalidatePlanPreview);

  function reviewPlan(form, submitter) {
    var signal = lifetime(form);
    if (signal.aborted || form.isConnected === false) return;
    var generation = (planPreviewGenerations.get(form) || 0) + 1;
    planPreviewGenerations.set(form, generation);
    pendingPlanForm = form;
    pendingPlanSignal = signal;
    function current() {
      return !signal.aborted && form.isConnected !== false && pendingPlanForm === form && planPreviewGenerations.get(form) === generation;
    }
    var submits = planSubmits(form);
    // The dirty bar replaces the regular submit button once a plan changes.
    var submit = submits.find(function (btn) { return btn.getClientRects && btn.getClientRects().length; }) || submitter || submits[0] || null;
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
      if (warning) { warning.textContent = error.message; warning.classList.add("np-notice-fail"); }
      var confirm = document.querySelector("[data-np-plan-confirm-submit]");
      if (confirm) confirm.disabled = true;
      openDialog("plan-preview-dialog", submit);
    }).finally(function () {
      if (current()) submits.forEach(function (btn) { if (btn) btn.disabled = false; });
    });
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

  document.addEventListener("click", function (event) {
    var submit = event.target.closest("[data-np-plan-submit]");
    if (submit && revealInvalidPlanField(submit.closest("[data-np-plan-editor]"))) {
      event.preventDefault();
      return;
    }
    var tab = event.target.closest("[data-np-plan-tab]");
    if (tab && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
      event.preventDefault();
      selectPlanTab(tab.getAttribute("data-np-plan-tab"), true);
    }
    var confirm = event.target.closest("[data-np-plan-confirm-submit]");
    if (confirm && !confirm.disabled && pendingPlanForm && pendingPlanForm.isConnected !== false && !pendingPlanSignal.aborted) {
      kit.closeDialog(document.getElementById("plan-preview-dialog"));
      planSubmitBypass = true;
      try {
        pendingPlanForm.requestSubmit();
      } finally {
        planSubmitBypass = false;
      }
    }
  });

  document.addEventListener("submit", function (event) {
    var policy = event.target.closest("[data-np-policy-builder]");
    if (policy) buildHostingPolicyPatch(policy);
    var editor = event.target.closest("[data-np-plan-editor]");
    if (!editor) return;
    if (editor.matches('[action="/plans"]')) {
      if (!planSubmitBypass && document.getElementById("plan-preview-dialog")) {
        event.preventDefault();
        reviewPlan(editor, event.submitter);
        return;
      }
      planSubmitBypass = false;
    }
    editor.dataset.npDirty = "false";
  });

  ui.lifecycle.onUnmount(function (root) {
    if (!pendingPlanForm || !pendingPlanSignal.aborted && pendingPlanForm !== root && !root.contains(pendingPlanForm)) return;
    pendingPlanForm = null;
    pendingPlanSignal = null;
    planSubmitBypass = false;
  });
})();
