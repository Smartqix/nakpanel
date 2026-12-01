(function () {
  'use strict';

  function isTextNode(node) {
    if (!node) return false;
    if (node.nodeType === 3) return true;
    if (node.nodeType != null) return false;
    return node.tagName === 'text' || node.tagName === '#text' ||
      (!node.tagName && !node.name && ('textContent' in node || 'nodeValue' in node || 'text' in node));
  }

  function isElement(node) {
    if (!node) return false;
    if (node.nodeType === 1) return true;
    if (node.nodeType != null) return false;
    if (isTextNode(node)) return false;
    return typeof node.tagName === 'string' || typeof node.name === 'string';
  }

  function getTagName(node) {
    if (!node) return '';
    return String(node.tagName || node.name || '').toUpperCase();
  }

  function getAttributes(node) {
    if (!node || !node.attributes) return [];
    return Array.from(node.attributes);
  }

  function getAttr(node, name) {
    if (!node) return null;
    if (typeof node.getAttribute === 'function') return node.getAttribute(name);
    var attrs = getAttributes(node);
    for (var i = 0; i < attrs.length; i++) {
      if (attrs[i].name === name) return attrs[i].value;
    }
    return null;
  }

  function hasAttr(node, name) {
    if (!node) return false;
    if (typeof node.hasAttribute === 'function') return node.hasAttribute(name);
    var val = getAttr(node, name);
    return val !== null && val !== undefined;
  }

  function setAttr(node, name, value) {
    if (!node) return;
    if (typeof node.setAttribute === 'function') {
      node.setAttribute(name, value);
      return;
    }
    if (Array.isArray(node.attributes)) {
      for (var i = 0; i < node.attributes.length; i++) {
        if (node.attributes[i].name === name) {
          node.attributes[i].value = value;
          return;
        }
      }
      node.attributes.push({ name: name, value: value });
    }
  }

  function removeAttr(node, name) {
    if (!node) return;
    if (typeof node.removeAttribute === 'function') {
      node.removeAttribute(name);
      return;
    }
    if (Array.isArray(node.attributes)) {
      node.attributes = node.attributes.filter(function (attr) { return attr.name !== name; });
    }
  }

  function getText(node) {
    if (!node) return '';
    if (node.nodeValue != null) return String(node.nodeValue);
    if (node.textContent != null) return String(node.textContent);
    if (node.text != null) return String(node.text);
    return '';
  }

  function setText(node, text) {
    if (!node) return;
    if ('nodeValue' in node) node.nodeValue = text;
    else if ('textContent' in node) node.textContent = text;
    else if ('text' in node) node.text = text;
    else node.textContent = text;
  }

  function textOf(node) {
    if (!node) return '';
    if (isTextNode(node)) return getText(node);
    if (node.textContent != null) return String(node.textContent);
    var children = node.childNodes;
    if (!children || !children.length) return '';
    var out = '';
    for (var i = 0; i < children.length; i++) out += textOf(children[i]);
    return out;
  }

  var KEY_ATTRS = ['id', 'data-np-key', 'data-np-op-row-id', 'data-np-notification-id', 'data-site-id'];

  function explicitKey(node) {
    if (!isElement(node)) return null;
    for (var i = 0; i < KEY_ATTRS.length; i++) {
      var val = getAttr(node, KEY_ATTRS[i]);
      if (val !== null && val !== undefined && val !== '') {
        return KEY_ATTRS[i] + ':' + val;
      }
    }
    return null;
  }

  function childKey(node, counters) {
    var explicit = explicitKey(node);
    if (explicit !== null) return explicit;
    var bucket;
    if (isElement(node)) bucket = 'tag:' + getTagName(node);
    else if (isTextNode(node)) bucket = '#text';
    else bucket = '#other';
    var idx = counters[bucket] || 0;
    counters[bucket] = idx + 1;
    return bucket + ':' + idx;
  }

  function isFocusedControl(node, nextNode) {
    if (typeof document === 'undefined' || node !== document.activeElement) return false;
    if (!/^(INPUT|TEXTAREA|SELECT)$/.test(getTagName(node))) return false;
    if (hasAttr(node, 'data-np-morph-reset') || (nextNode && hasAttr(nextNode, 'data-np-morph-reset'))) return false;
    return true;
  }

  function syncAttributes(target, nextNode, preserveFocusedSelectOption) {
    var tag = getTagName(target);
    var preserveOpen = tag === 'DETAILS' && !hasAttr(nextNode, 'data-np-morph-reset');
    var keepControlState = isFocusedControl(target, nextNode);
    var nextAttrs = getAttributes(nextNode);
    var nextMap = Object.create(null);
    for (var i = 0; i < nextAttrs.length; i++) {
      nextMap[nextAttrs[i].name] = nextAttrs[i].value;
    }

    var currentAttrs = getAttributes(target);
    for (var j = 0; j < currentAttrs.length; j++) {
      var attrName = currentAttrs[j].name;
      if (preserveOpen && attrName === 'open') continue;
      if (keepControlState && (attrName === 'value' || attrName === 'checked')) continue;
      if (preserveFocusedSelectOption && tag === 'OPTION' && attrName === 'selected') continue;
      if (!Object.prototype.hasOwnProperty.call(nextMap, attrName)) {
        removeAttr(target, attrName);
      }
    }

    for (var k = 0; k < nextAttrs.length; k++) {
      var nextAttr = nextAttrs[k];
      if (preserveOpen && nextAttr.name === 'open') continue;
      if (keepControlState && (nextAttr.name === 'value' || nextAttr.name === 'checked')) continue;
      if (preserveFocusedSelectOption && tag === 'OPTION' && nextAttr.name === 'selected') continue;
      if (!hasAttr(target, nextAttr.name) || getAttr(target, nextAttr.name) !== nextAttr.value) {
        setAttr(target, nextAttr.name, nextAttr.value);
      }
    }
  }

  function syncControlValueBeforeChildren(target, nextNode) {
    if (isFocusedControl(target, nextNode)) return;
    var tag = getTagName(target);
    if (tag === 'INPUT') {
      var type = String(getAttr(nextNode, 'type') || nextNode.type || 'text').toLowerCase();
      if (type === 'checkbox' || type === 'radio') {
        var nextChecked = typeof nextNode.checked === 'boolean' ? nextNode.checked : hasAttr(nextNode, 'checked');
        if (target.checked !== nextChecked) target.checked = nextChecked;
      } else if ('value' in nextNode || hasAttr(nextNode, 'value')) {
        var nextVal = nextNode.value != null ? String(nextNode.value) : (getAttr(nextNode, 'value') || '');
        if (target.value !== nextVal) target.value = nextVal;
      }
    } else if (tag === 'TEXTAREA') {
      var nextTA = nextNode.value != null ? String(nextNode.value) : textOf(nextNode);
      if (target.value !== nextTA) target.value = nextTA;
    }
  }

  function morphControlChildren(target, nextNode, options, syncValue) {
    var select = getTagName(target) === 'SELECT';
    var focusedSelect = select && isFocusedControl(target, nextNode);
    // New options move out of nextNode during morphing, which changes its live selection.
    var syncSelect = select && syncValue && !focusedSelect;
    var selectedOptions = syncSelect && nextNode.multiple ? Array.from(nextNode.options, function (option) { return option.selected; }) : null;
    var value = syncSelect ? nextNode.value : null;
    morphChildren(target, nextNode, options, focusedSelect);
    if (selectedOptions) {
      Array.from(target.options).forEach(function (option, index) { option.selected = selectedOptions[index]; });
    } else if (value != null && target.value !== value) {
      target.value = value;
    }
  }

  function removeChildNode(parent, child) {
    if (typeof parent.removeChild === 'function') {
      try {
        parent.removeChild(child);
        return;
      } catch (_) {}
    }
    if (typeof child.remove === 'function') {
      child.remove();
    }
    if (Array.isArray(parent.childNodes)) {
      var idx = parent.childNodes.indexOf(child);
      if (idx !== -1) parent.childNodes.splice(idx, 1);
    }
  }

  function morphChildren(target, nextRoot, options, preserveFocusedSelectOption) {
    var oldChildren = Array.from(target.childNodes || []);
    var nextChildren = Array.from(nextRoot.childNodes || []);

    var oldCounters = Object.create(null);
    var oldByKey = new Map();
    for (var i = 0; i < oldChildren.length; i++) {
      var key = childKey(oldChildren[i], oldCounters);
      if (!oldByKey.has(key)) oldByKey.set(key, oldChildren[i]);
    }

    var nextCounters = Object.create(null);
    var reused = new Set();
    var desired = [];
    for (var j = 0; j < nextChildren.length; j++) {
      var nextChild = nextChildren[j];
      var nextKey = childKey(nextChild, nextCounters);
      var match = oldByKey.get(nextKey);
      if (match && !reused.has(match)) {
        if (isElement(match) && isElement(nextChild) && getTagName(match) !== getTagName(nextChild)) {
          match = null;
        }
      } else {
        match = null;
      }
      if (match) {
        reused.add(match);
        desired.push({ node: match, nextNode: nextChild, isNew: false });
      } else {
        desired.push({ node: nextChild, nextNode: nextChild, isNew: true });
      }
    }

    for (var r = 0; r < oldChildren.length; r++) {
      var oldChild = oldChildren[r];
      if (!reused.has(oldChild)) {
        if (typeof options.beforeRemove === 'function') options.beforeRemove(oldChild);
        removeChildNode(target, oldChild);
      }
    }

    var useInsertBefore = typeof target.insertBefore === 'function';
    if (useInsertBefore) {
      for (var d = 0; d < desired.length; d++) {
        var entry = desired[d];
        var current = target.childNodes[d] || null;
        if (entry.node !== current) {
          target.insertBefore(entry.node, current);
        }
        if (entry.isNew) {
          if (typeof options.afterAdd === 'function') options.afterAdd(entry.node);
        } else {
          morphNode(entry.node, entry.nextNode, options, preserveFocusedSelectOption);
        }
      }
      return;
    }

    // Minimal mock DOM fallback without insertBefore: morph matched nodes in-place,
    // then update childNodes order cleanly via replaceChildren or direct array mutation.
    var ordered = [];
    for (var m = 0; m < desired.length; m++) {
      var item = desired[m];
      if (!item.isNew) {
        morphNode(item.node, item.nextNode, options, preserveFocusedSelectOption);
      }
      ordered.push(item.node);
    }

    if (typeof target.replaceChildren === 'function') {
      target.replaceChildren.apply(target, ordered);
    } else if (Array.isArray(target.childNodes)) {
      target.childNodes.splice.apply(target.childNodes, [0, target.childNodes.length].concat(ordered));
    }

    if (typeof options.afterAdd === 'function') {
      for (var a = 0; a < desired.length; a++) {
        if (desired[a].isNew) options.afterAdd(desired[a].node);
      }
    }
  }

  function morphNode(target, nextNode, options, preserveFocusedSelectOption) {
    if (isTextNode(target) && isTextNode(nextNode)) {
      var nextText = getText(nextNode);
      if (getText(target) !== nextText) setText(target, nextText);
      return target;
    }
    if (isElement(target) && isElement(nextNode)) {
      syncAttributes(target, nextNode, preserveFocusedSelectOption);
      syncControlValueBeforeChildren(target, nextNode);
      morphControlChildren(target, nextNode, options, true);
    }
    return target;
  }

  function morph(target, nextRoot, options) {
    options = options || {};
    if (!target || !nextRoot) return target;

    if (isTextNode(target) && isTextNode(nextRoot)) {
      var nextText = getText(nextRoot);
      if (getText(target) !== nextText) setText(target, nextText);
      return target;
    }

    if (isElement(target) && isElement(nextRoot)) {
      var childrenOnly = options.morphChildrenOnly !== false;
      if (!childrenOnly && getTagName(target) !== getTagName(nextRoot)) {
        if (typeof target.replaceWith === 'function') {
          if (typeof options.beforeRemove === 'function') options.beforeRemove(target);
          target.replaceWith(nextRoot);
          if (typeof options.afterAdd === 'function') options.afterAdd(nextRoot);
          return nextRoot;
        }
      }
      if (!childrenOnly || options.syncRootAttributes) {
        syncAttributes(target, nextRoot, false);
        syncControlValueBeforeChildren(target, nextRoot);
      }
      morphControlChildren(target, nextRoot, options, !childrenOnly || options.syncRootAttributes);
      return target;
    }

    return target;
  }

  if (typeof module !== 'undefined' && module.exports) module.exports = { morph: morph };
  if (typeof window !== 'undefined' && window.NakpanelUI) window.NakpanelUI.morph = morph;
})();
