/* File manager and code editor. */
(function () {
  "use strict";
  var ui = window.NakpanelUI, kit = ui.kit, fetch = ui.fetch;
  var askConfirmation = kit.askConfirmation, claim = kit.claim, csrfToken = kit.csrfToken, each = kit.each,
    lifetime = kit.lifetime, mountEach = kit.mountEach, openDialog = kit.openDialog, refreshPage = kit.refreshPage,
    showToastNotice = kit.showToastNotice;

  var editorLoadSeq = 0;

  var editorLoadController = null;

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
      var editorLabel = textarea.getAttribute("aria-label") || "File contents";
      editor.textInput.getElement().setAttribute("aria-label", editorLabel);
      editor.setOptions({ textInputAriaLabel: editorLabel, fontSize: "14px", showPrintMargin: false, useWorker: false, tabSize: 2, readOnly: Boolean(textarea.readOnly) });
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
    ui.lifecycle.unmount(body);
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
        downloadLink.className = "np-btn np-btn-secondary";
        downloadLink.href = editURL.replace("/files/edit", "/files/download");
        downloadLink.textContent = "Download";
        var saveBtn = document.createElement("button");
        saveBtn.type = "submit";
        saveBtn.className = "np-btn np-btn-primary";
        saveBtn.textContent = "Save";
        saveBtn.disabled = Boolean(data.read_only);
        right.append(downloadLink, saveBtn);
        toolbar.append(left, right);

        var textarea = document.createElement("textarea");
        textarea.name = "content";
        textarea.spellcheck = false;
        textarea.setAttribute("data-np-code-editor", "");
        textarea.setAttribute("aria-label", "File contents of " + fileName);
        textarea.value = data.content || "";
        if (data.read_only) textarea.readOnly = true;

        form.append(toolbar, textarea);
        ui.lifecycle.unmount(body);
        body.replaceChildren(form);
        initializeCodeEditor(body);
      })
      .catch(function (error) {
        if (seq !== editorLoadSeq || (error && error.name === "AbortError") || (signal && signal.aborted) || !drawer.open) return;
        ui.lifecycle.unmount(body);
        var err = document.createElement("p");
        err.className = "np-notice np-notice-fail";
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

  // --- events -----------------------------------------------------------------

  function editorIsDirty(dialog) {
    return dialog.id === "np-file-editor-drawer" && dialog.querySelector('[data-np-editor-form][data-np-dirty="true"]');
  }

  function stopEditorLoad() {
    editorLoadSeq++;
    if (editorLoadController) {
      editorLoadController.abort();
      editorLoadController = null;
    }
  }

  kit.beforeDialogClose(function (dialog) {
    if (!dialog.open || !editorIsDirty(dialog)) return true;
    return askConfirmation("Discard unsaved changes to this file?", { textContent: "Discard", isConnected: false }).then(function (confirmed) {
      if (!confirmed) {
        var closeBtn = dialog.querySelector("[data-np-dialog-close]");
        if (closeBtn && dialog.open) closeBtn.focus();
        return false;
      }
      dialog.querySelector("[data-np-editor-form]").dataset.npDirty = "false";
      return true;
    });
  });

  kit.onDialog("close", function (dialog) {
    if (dialog.id !== "np-file-editor-drawer") return;
    stopEditorLoad();
    var body = dialog.querySelector("[data-np-editor-drawer-body]");
    if (body) ui.lifecycle.unmount(body);
  });

  function toggleFolderTree(manager, open, restoreFocus) {
    if (!manager) return;
    var trigger = manager.querySelector("[data-np-file-tree-open]");
    var close = manager.querySelector("[data-np-file-tree-close]");
    if (!trigger || !close) return;
    manager.classList.toggle("np-file-tree-open", open);
    trigger.setAttribute("aria-expanded", String(open));
    if (open) close.focus();
    else if (restoreFocus) trigger.focus();
  }

  document.addEventListener("click", function (event) {
    var target = event.target;
    if (!target.closest(".np-file-context-menu")) dismissFileContextMenu();
    var manager = target.closest("[data-np-file-manager]");
    var returnFocus = kit.menuTrigger(target);
    var uploadTrigger = target.closest("[data-np-file-upload-trigger]");
    if (manager && uploadTrigger) {
      var fileInput = manager.querySelector('[data-np-file-input="' + uploadTrigger.getAttribute("data-np-file-upload-trigger") + '"]');
      if (fileInput) fileInput.click();
    }
    var fileDialogTrigger = target.closest("[data-np-file-dialog-open]");
    if (manager && fileDialogTrigger) {
      var paths = selectedFilePaths(manager);
      if (paths.length) {
        var fileDialog = document.getElementById(fileDialogTrigger.getAttribute("data-np-file-dialog-open"));
        populateFileSelection(fileDialog, paths);
        openDialog(fileDialog.id, fileDialogTrigger);
      }
    }
    var rowAction = target.closest("[data-np-file-row-action]");
    if (rowAction) openFileRowDialog(rowAction, returnFocus);
    var editLink = target.closest('.np-file-menu a[href*="/files/edit"]');
    if (editLink && !(event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button > 0) && document.getElementById("np-file-editor-drawer")) {
      event.preventDefault();
      openFileEditorDrawer(editLink.href, returnFocus || editLink);
    }
    if (target.closest("[data-np-file-tree-open]")) toggleFolderTree(manager, true);
    else if (target.closest("[data-np-file-tree-close]")) toggleFolderTree(manager, false, true);
    else if (!target.closest("[data-np-file-tree]") || target.closest("a")) toggleFolderTree(document.querySelector(".np-file-tree-open"), false);
  });

  document.addEventListener("change", function (event) {
    var manager = event.target.closest("[data-np-file-manager]");
    if (!manager) return;
    if (event.target.matches("[data-np-file-select-all]")) {
      each("[data-np-file-select]", manager, function (input) { input.checked = event.target.checked; });
      updateFileSelection(manager);
    } else if (event.target.matches("[data-np-file-select]")) {
      updateFileSelection(manager);
    }
    if (event.target.matches("[data-np-file-input]")) uploadFiles(manager, event.target);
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

  document.addEventListener("drop", function (event) {
    var manager = event.target.closest && event.target.closest("[data-np-file-manager]");
    if (!manager || manager.hasAttribute("data-np-file-unavailable")) return;
    event.preventDefault();
    manager.classList.remove("is-dragging");
    collectDroppedEntries(event.dataTransfer).then(function (entries) {
      if (entries && entries.length) uploadFileQueue(manager, entries, null);
    });
  });

  document.addEventListener("dblclick", function (event) {
    var target = event.target;
    if (!target.closest || target.closest("a, button, input, summary, details, select, textarea")) return;
    var row = target.closest('[data-np-file-row][data-editable="true"]');
    if (!row || !document.getElementById("np-file-editor-drawer")) return;
    var editLink = row.querySelector('.np-file-menu a[href*="/files/edit"]');
    var editURL = (row.dataset && row.dataset.editUrl) || (editLink && editLink.href);
    if (!editURL) return;
    event.preventDefault();
    openFileEditorDrawer(editURL, row);
  });

  document.addEventListener("contextmenu", function (event) {
    var manager = event.target.closest && event.target.closest("[data-np-file-manager]");
    if (!manager || manager.hasAttribute("data-np-file-unavailable")) return;
    var row = event.target.closest("[data-np-file-row]");
    if (!row) return;
    event.preventDefault();
    openFileContextMenu(row, event.clientX || 0, event.clientY || 0);
  });

  document.addEventListener("keydown", function (event) {
    var dialog = kit.dialogs.top();
    if (event.key === "Escape") {
      dismissFileContextMenu();
      if (!dialog) toggleFolderTree(document.querySelector(".np-file-tree-open"), false, true);
    }
    if (!dialog || dialog.id !== "np-file-editor-drawer" || !(event.metaKey || event.ctrlKey) || event.altKey || String(event.key || "").toLowerCase() !== "s") return;
    event.preventDefault();
    var form = dialog.querySelector("[data-np-ajax-editor]");
    if (form) ajaxSaveEditorForm(form);
  });

  document.addEventListener("scroll", dismissFileContextMenu, true);
  document.addEventListener("nakpanel:navigated", dismissFileContextMenu);

  document.addEventListener("cancel", function (event) {
    if (!event.target || !event.target.querySelector || !editorIsDirty(event.target)) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    kit.closeDialog(event.target);
  }, true);

  kit.start(function (root) {
    mountEach("[data-np-file-manager]", root, updateFileSelection);
    initializeCodeEditor(root);
  });
})();
