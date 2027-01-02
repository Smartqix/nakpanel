/* PHP application and WordPress pages of one website. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var clearSensitiveInputs = kit.clearSensitiveInputs, closeDialog = kit.closeDialog, each = kit.each,
    lifetime = kit.lifetime, mountEach = kit.mountEach, setFormBusy = kit.setFormBusy;

  function clearApplicationDialog(dialog) {
    if (dialog.id === "wordpress-uninstall-dialog") {
      var form = dialog.querySelector("[data-np-wordpress-uninstall]");
      form.reset();
      form.querySelector("[data-np-uninstall-backup]").dispatchEvent(new Event("change"));
    }
  }
  kit.onDialog("close", clearApplicationDialog);

  function initializePHPApplicationWorkspace(root) {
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

      function goToStep(index) {
        // Returning to an earlier step can leave a required field empty ahead.
        for (var i = currentStep; i < index; i++) {
          if (i !== currentStep) showStep(i, false);
          if (!stepIsValid(i)) return;
        }
        showStep(index, true);
      }

      // The browser can submit a hidden Review button when Enter is pressed
      // inside a field. Earlier steps advance without writing configuration.
      form.addEventListener("submit", function (event) {
        if (currentStep === stepPanels.length - 1) return;
        event.preventDefault();
        goToStep(currentStep + 1);
      });
      form.addEventListener("keydown", function (event) {
        if (event.key !== "Enter" || event.isComposing || event.target.tagName !== "INPUT" ||
            currentStep === stepPanels.length - 1) return;
        event.preventDefault();
        goToStep(currentStep + 1);
      });

      form.classList.add("is-enhanced");
      each("[data-np-php-step-next]", form, function (button) {
        button.addEventListener("click", function () {
          goToStep(currentStep + 1);
        });
      });
      each("[data-np-php-step-back]", form, function (button) {
        button.addEventListener("click", function () { showStep(currentStep - 1, true); });
      });
      stepLinks.forEach(function (link, index) {
        link.addEventListener("click", function (event) {
          event.preventDefault();
          goToStep(index);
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
        ui.lifecycle.unmount(workspace);
        next.prepend(notice);
        workspace.replaceWith(next);
        ui.lifecycle.mount(next);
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
        error.className = "np-notice np-notice-fail";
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

  kit.start(function (root) {
    initializePHPApplicationWorkspace(root);
    initializeWordPressUninstall(root);
    mountEach("[data-np-wordpress-progress]", root, function (panel) {
      var signal = lifetime(panel);
      var timer = window.setInterval(function () {
        if (signal.aborted || document.hidden || document.querySelector('#main-content[aria-busy="true"], dialog[open], [data-np-dirty-guard][data-np-dirty="true"]')) return;
        kit.refreshPage();
      }, 8000);
      signal.addEventListener("abort", function () { window.clearInterval(timer); }, {once: true});
    });
  });
})();
