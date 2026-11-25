({ action, args = {}, generation = 0, files = [] }) => {
  const STATE_SYM = Symbol.for('sable.browser.dom.state');
  let state = globalThis[STATE_SYM];
  if (!state) {
    state = { generation: 0, refs: new Map() };
    Object.defineProperty(globalThis, STATE_SYM, {
      value: state,
      enumerable: false,
      configurable: true,
      writable: false,
    });
  }

  const NAV_KEYS = new Map([
    ['Enter', { key: 'Enter', code: 'Enter', keyCode: 13 }],
    ['Tab', { key: 'Tab', code: 'Tab', keyCode: 9 }],
    ['Escape', { key: 'Escape', code: 'Escape', keyCode: 27 }],
    ['Backspace', { key: 'Backspace', code: 'Backspace', keyCode: 8 }],
    ['Delete', { key: 'Delete', code: 'Delete', keyCode: 46 }],
    ['ArrowUp', { key: 'ArrowUp', code: 'ArrowUp', keyCode: 38 }],
    ['ArrowDown', { key: 'ArrowDown', code: 'ArrowDown', keyCode: 40 }],
    ['ArrowLeft', { key: 'ArrowLeft', code: 'ArrowLeft', keyCode: 37 }],
    ['ArrowRight', { key: 'ArrowRight', code: 'ArrowRight', keyCode: 39 }],
    ['Home', { key: 'Home', code: 'Home', keyCode: 36 }],
    ['End', { key: 'End', code: 'End', keyCode: 35 }],
    ['PageUp', { key: 'PageUp', code: 'PageUp', keyCode: 33 }],
    ['PageDown', { key: 'PageDown', code: 'PageDown', keyCode: 34 }],
    ['Space', { key: ' ', code: 'Space', keyCode: 32 }],
  ]);

  const INTERACTIVE_ROLES = new Set([
    'button', 'link', 'textbox', 'searchbox', 'combobox', 'listbox', 'option',
    'checkbox', 'radio', 'switch', 'tab', 'menuitem', 'menuitemcheckbox',
    'menuitemradio', 'slider', 'spinbutton', 'treeitem',
  ]);

  const SEMANTIC_ROLES = new Set([
    'heading', 'navigation', 'main', 'banner', 'contentinfo', 'complementary',
    'region', 'dialog', 'alertdialog', 'alert', 'status', 'tablist', 'list',
    'listitem', 'table', 'article', 'form', 'img', 'label',
  ]);

  const NON_EDITABLE_INPUT_TYPES = new Set([
    'button', 'submit', 'reset', 'checkbox', 'radio', 'hidden', 'image', 'file', 'range', 'color',
  ]);

  const SKIP_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'SVG', 'HEAD', 'META', 'LINK']);

  const normSpace = (s) => String(s || '').replace(/\s+/g, ' ').trim();

  const ownerWin = (el) => el?.ownerDocument?.defaultView || globalThis;

  const isVisible = (el) => {
    if (!el || el.nodeType !== 1 || !el.isConnected) return false;
    if (el.hidden || el.getAttribute?.('aria-hidden') === 'true') return false;
    const win = ownerWin(el);
    const style = win.getComputedStyle ? win.getComputedStyle(el) : null;
    if (style) {
      if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') {
        return false;
      }
    }
    if (typeof el.getBoundingClientRect === 'function') {
      const r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0) return false;
    }
    return true;
  };

  const computeRole = (el) => {
    const explicit = (el.getAttribute?.('role') || '').trim().toLowerCase();
    if (explicit) return explicit;
    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'A' && el.hasAttribute?.('href')) return 'link';
    if (tag === 'BUTTON' || tag === 'SUMMARY') return 'button';
    if (tag === 'TEXTAREA') return 'textbox';
    if (tag === 'SELECT') return 'combobox';
    if (tag === 'INPUT') {
      const type = (el.getAttribute?.('type') || el.type || 'text').toLowerCase();
      if (type === 'checkbox') return 'checkbox';
      if (type === 'radio') return 'radio';
      if (type === 'submit' || type === 'button' || type === 'reset' || type === 'file' || type === 'image') return 'button';
      if (type === 'search') return 'searchbox';
      if (type === 'range') return 'slider';
      if (type === 'number') return 'spinbutton';
      return 'textbox';
    }
    if (/^H[1-6]$/.test(tag)) return 'heading';
    if (tag === 'NAV') return 'navigation';
    if (tag === 'MAIN') return 'main';
    if (tag === 'HEADER') return 'banner';
    if (tag === 'FOOTER') return 'contentinfo';
    if (tag === 'ASIDE') return 'complementary';
    if (tag === 'ARTICLE') return 'article';
    if (tag === 'SECTION') return 'region';
    if (tag === 'DIALOG') return 'dialog';
    if (tag === 'FORM') return 'form';
    if (tag === 'IMG') return 'img';
    if (tag === 'UL' || tag === 'OL') return 'list';
    if (tag === 'LI') return 'listitem';
    if (tag === 'TABLE') return 'table';
    if (tag === 'LABEL') return 'label';
    return tag.toLowerCase();
  };

  const isDisabled = (el) => !!(el.disabled || el.getAttribute?.('aria-disabled') === 'true');

  const isEditable = (el) => {
    if (!el || isDisabled(el) || el.readOnly || el.getAttribute?.('aria-readonly') === 'true') {
      return false;
    }
    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'TEXTAREA') return true;
    if (tag === 'INPUT') {
      const type = (el.getAttribute?.('type') || el.type || 'text').toLowerCase();
      return !NON_EDITABLE_INPUT_TYPES.has(type);
    }
    if (el.isContentEditable === true) return true;
    const ce = el.getAttribute?.('contenteditable');
    if (ce === '' || (ce && ce.toLowerCase() === 'true') || (ce && ce.toLowerCase() === 'plaintext-only')) {
      return true;
    }
    return false;
  };

  const computeName = (el) => {
    const doc = el.ownerDocument || document;
    const ariaLabel = el.getAttribute?.('aria-label');
    if (ariaLabel && normSpace(ariaLabel)) return normSpace(ariaLabel).slice(0, 300);

    const labelledBy = el.getAttribute?.('aria-labelledby');
    if (labelledBy) {
      const root = el.getRootNode ? el.getRootNode() : doc;
      const joined = labelledBy
        .split(/\s+/)
        .map((id) => (root.getElementById ? root.getElementById(id) : doc.getElementById(id))?.textContent || '')
        .join(' ');
      if (normSpace(joined)) return normSpace(joined).slice(0, 300);
    }

    if (el.labels && el.labels.length > 0) {
      const labelText = Array.from(el.labels).map((l) => l.textContent || '').join(' ');
      if (normSpace(labelText)) return normSpace(labelText).slice(0, 300);
    }

    const alt = el.getAttribute?.('alt');
    if (alt && normSpace(alt)) return normSpace(alt).slice(0, 300);

    const title = el.getAttribute?.('title');
    if (title && normSpace(title)) return normSpace(title).slice(0, 300);

    const placeholder = el.getAttribute?.('placeholder');
    if (placeholder && normSpace(placeholder)) return normSpace(placeholder).slice(0, 300);

    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'INPUT') {
      const type = (el.getAttribute?.('type') || el.type || 'text').toLowerCase();
      if ((type === 'submit' || type === 'button' || type === 'reset') && el.value) {
        return normSpace(el.value).slice(0, 300);
      }
      return '';
    }

    const text = normSpace(el.innerText ?? el.textContent ?? '');
    return text.slice(0, 300);
  };

  const isInteractive = (el, role) => {
    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'A' && el.hasAttribute?.('href')) return true;
    if (tag === 'BUTTON' || tag === 'TEXTAREA' || tag === 'SELECT' || tag === 'SUMMARY') return true;
    if (tag === 'INPUT') {
      const type = (el.getAttribute?.('type') || el.type || 'text').toLowerCase();
      return type !== 'hidden';
    }
    if (isEditable(el)) return true;
    if (INTERACTIVE_ROLES.has(role)) return true;
    if (el.hasAttribute?.('onclick')) return true;
    const ti = el.getAttribute?.('tabindex');
    if (ti !== null && ti !== undefined && ti !== '' && Number(ti) >= 0) return true;
    return false;
  };

  const isSemanticContext = (el, role, name) => {
    const tag = (el.tagName || '').toUpperCase();
    if (/^H[1-6]$/.test(tag)) return true;
    if (SEMANTIC_ROLES.has(role)) {
      if (tag === 'SECTION' || tag === 'DIV' || tag === 'SPAN') {
        return Boolean(el.getAttribute?.('aria-label') || el.getAttribute?.('aria-labelledby') || el.getAttribute?.('role'));
      }
      return true;
    }
    if ((tag === 'P' || tag === 'LI') && name.length > 0 && name.length <= 240) {
      return true;
    }
    return false;
  };

  const walkElements = (root, visitor, meta = { inShadow: false, frameId: '' }) => {
    if (!root) return;
    const list = root.querySelectorAll ? root.querySelectorAll('*') : [];
    for (const el of list) {
      if (SKIP_TAGS.has((el.tagName || '').toUpperCase())) continue;
      visitor(el, meta);
      if (el.shadowRoot) {
        walkElements(el.shadowRoot, visitor, { inShadow: true, frameId: meta.frameId });
      }
      if ((el.tagName || '').toUpperCase() === 'IFRAME') {
        try {
          const doc = el.contentDocument;
          if (doc && doc.documentElement) {
            const fid = el.getAttribute('name') || el.id || 'iframe';
            walkElements(doc, visitor, { inShadow: meta.inShadow, frameId: fid });
          }
        } catch {
          // Cross-origin iframe: cannot traverse inside WKWebView same-origin boundary.
        }
      }
    }
  };

  const querySelectorAllDeep = (selector, root = document, inShadow = false, frameId = '', out = []) => {
    if (!root || !selector) return out;
    if (root.querySelectorAll) {
      try {
        for (const el of root.querySelectorAll(selector)) {
          out.push({ el, inShadow, frameId });
        }
      } catch (err) {
        throw new Error('Invalid selector: ' + selector);
      }
      for (const el of root.querySelectorAll('*')) {
        if (el.shadowRoot) {
          querySelectorAllDeep(selector, el.shadowRoot, true, frameId, out);
        }
        if ((el.tagName || '').toUpperCase() === 'IFRAME') {
          try {
            const doc = el.contentDocument;
            if (doc) {
              const fid = el.getAttribute('name') || el.id || 'iframe';
              querySelectorAllDeep(selector, doc, inShadow, fid, out);
            }
          } catch {
            // Ignore cross-origin iframe
          }
        }
      }
    }
    return out;
  };

  const querySelectorDeep = (selector) => {
    const matches = querySelectorAllDeep(selector);
    return matches.length > 0 ? matches[0] : null;
  };

  const resetGeneration = () => {
    const nextGen = Math.max(state.generation + 1, Number(generation) || 0);
    state.generation = nextGen;
    state.refs.clear();
    return nextGen;
  };

  const assignRef = (el, seq) => {
    const id = `g${state.generation}-e${seq}`;
    state.refs.set(id, el);
    return id;
  };

  const resolveRef = (refId) => {
    if (!refId) throw new Error('Element reference required');
    const el = state.refs.get(refId);
    if (!el || !el.isConnected) {
      throw new Error('Stale element reference; observe again');
    }
    return el;
  };

  const serializeElement = (el, ref, frameId) => {
    const rect = typeof el.getBoundingClientRect === 'function'
      ? el.getBoundingClientRect()
      : { x: 0, y: 0, width: 0, height: 0 };
    const role = computeRole(el);
    return {
      ref,
      frameId: frameId || undefined,
      role,
      name: computeName(el),
      tag: (el.tagName || '').toLowerCase(),
      editable: isEditable(el),
      disabled: isDisabled(el),
      x: rect.x,
      y: rect.y,
      width: rect.width,
      height: rect.height,
    };
  };

  const ensureInteractable = (el) => {
    if (isDisabled(el)) throw new Error('Element disabled');
    if (typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'center', inline: 'center' });
    }
    if (!isVisible(el)) throw new Error('Element not visible');
    const root = el.getRootNode ? el.getRootNode() : document;
    if (typeof root.elementFromPoint === 'function' && typeof el.getBoundingClientRect === 'function') {
      const r = el.getBoundingClientRect();
      const win = ownerWin(el);
      const vw = win.innerWidth || 1280;
      const vh = win.innerHeight || 800;
      const cx = (Math.max(0, r.left) + Math.min(vw, r.right)) / 2;
      const cy = (Math.max(0, r.top) + Math.min(vh, r.bottom)) / 2;
      const hit = root.elementFromPoint(cx, cy);
      if (hit && !(el === hit || el.contains(hit))) {
        throw new Error('Element obscured');
      }
    }
  };

  const centerPoint = (el) => {
    const r = typeof el.getBoundingClientRect === 'function'
      ? el.getBoundingClientRect()
      : { left: 0, top: 0, width: 0, height: 0 };
    return {
      x: r.left + r.width / 2,
      y: r.top + r.height / 2,
    };
  };

  const dispatchPointerMouse = (el, type, x, y, extra = {}) => {
    const win = ownerWin(el);
    const base = {
      bubbles: !type.endsWith('enter') && !type.endsWith('leave'),
      cancelable: true,
      composed: true,
      clientX: x,
      clientY: y,
      button: 0,
      ...extra,
    };
    if (type.startsWith('pointer') && typeof win.PointerEvent === 'function') {
      el.dispatchEvent(new win.PointerEvent(type, { pointerId: 1, pointerType: 'mouse', isPrimary: true, ...base }));
    } else if (typeof win.MouseEvent === 'function') {
      el.dispatchEvent(new win.MouseEvent(type, base));
    } else {
      el.dispatchEvent(new Event(type, { bubbles: base.bubbles, cancelable: true }));
    }
  };

  const fillElement = (el, valueText) => {
    if (isDisabled(el)) throw new Error('Element disabled');
    if (el.readOnly || el.getAttribute?.('aria-readonly') === 'true') throw new Error('Element readonly');
    const text = valueText == null ? '' : String(valueText);
    const win = ownerWin(el);
    const doc = el.ownerDocument || document;
    el.focus?.();

    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'INPUT' || tag === 'TEXTAREA') {
      if (tag === 'INPUT' && (el.type || '').toLowerCase() === 'file') {
        throw new Error('Use browser_upload for file inputs');
      }
      const proto = tag === 'TEXTAREA' ? win.HTMLTextAreaElement?.prototype : win.HTMLInputElement?.prototype;
      const setter = proto && Object.getOwnPropertyDescriptor(proto, 'value')?.set;
      if (setter) {
        setter.call(el, text);
      } else {
        el.value = text;
      }
      if (typeof win.InputEvent === 'function') {
        el.dispatchEvent(new win.InputEvent('input', { bubbles: true, composed: true, data: text, inputType: 'insertText' }));
      } else {
        el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
      }
      el.dispatchEvent(new Event('change', { bubbles: true }));
      return;
    }

    if (el.isContentEditable || el.getAttribute?.('contenteditable') === 'true' || el.getAttribute?.('contenteditable') === '') {
      let inserted = false;
      try {
        if (typeof doc.createRange === 'function' && typeof win.getSelection === 'function') {
          const range = doc.createRange();
          range.selectNodeContents(el);
          const sel = win.getSelection();
          sel.removeAllRanges();
          sel.addRange(range);
        }
        if (typeof doc.execCommand === 'function') {
          inserted = !!doc.execCommand('insertText', false, text);
        }
      } catch {
        inserted = false;
      }
      if (!inserted) {
        el.textContent = text;
        if (typeof win.InputEvent === 'function') {
          el.dispatchEvent(new win.InputEvent('input', { bubbles: true, composed: true, data: text, inputType: 'insertText' }));
        } else {
          el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
        }
      }
      el.dispatchEvent(new Event('change', { bubbles: true }));
      return;
    }

    throw new Error('Element is not editable');
  };

  const insertTextAtCursor = (el, text) => {
    const win = ownerWin(el);
    const doc = el.ownerDocument || document;
    const tag = (el.tagName || '').toUpperCase();
    if (tag === 'INPUT' || tag === 'TEXTAREA') {
      if (isDisabled(el) || el.readOnly) throw new Error('Element is not editable');
      const cur = el.value || '';
      const start = typeof el.selectionStart === 'number' ? el.selectionStart : cur.length;
      const end = typeof el.selectionEnd === 'number' ? el.selectionEnd : cur.length;
      const next = cur.slice(0, start) + text + cur.slice(end);
      const proto = tag === 'TEXTAREA' ? win.HTMLTextAreaElement?.prototype : win.HTMLInputElement?.prototype;
      const setter = proto && Object.getOwnPropertyDescriptor(proto, 'value')?.set;
      if (setter) setter.call(el, next);
      else el.value = next;
      if (typeof el.setSelectionRange === 'function') {
        const pos = start + text.length;
        try { el.setSelectionRange(pos, pos); } catch {}
      }
      if (typeof win.InputEvent === 'function') {
        el.dispatchEvent(new win.InputEvent('input', { bubbles: true, composed: true, data: text, inputType: 'insertText' }));
      } else {
        el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
      }
      return;
    }
    if (el.isContentEditable || el.getAttribute?.('contenteditable') === 'true' || el.getAttribute?.('contenteditable') === '') {
      let inserted = false;
      try {
        if (typeof doc.execCommand === 'function') {
          inserted = !!doc.execCommand('insertText', false, text);
        }
      } catch {
        inserted = false;
      }
      if (!inserted) {
        el.textContent = (el.textContent || '') + text;
        el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
      }
      return;
    }
    throw new Error('Focused element is not editable');
  };

  const sanitizeLinkHref = (rawHref) => {
    if (!rawHref) return '';
    try {
      const u = new URL(rawHref, location.href);
      if (u.protocol === 'http:' || u.protocol === 'https:') {
        return u.origin + u.pathname;
      }
      return '';
    } catch {
      return '';
    }
  };

  const extractMarkdown = (root, maxChars) => {
    const MAX_NODES = 10000;
    const MAX_DEPTH = 64;
    let visited = 0;
    let truncated = false;
    const chunks = [];
    let length = 0;

    const push = (str) => {
      if (!str || truncated) return;
      if (length + str.length > maxChars) {
        chunks.push(str.slice(0, Math.max(0, maxChars - length)));
        length = maxChars;
        truncated = true;
        return;
      }
      chunks.push(str);
      length += str.length;
    };

    const walk = (node, depth, listDepth, olIndex) => {
      if (!node || truncated) return;
      if (depth > MAX_DEPTH || visited >= MAX_NODES) {
        truncated = true;
        return;
      }
      visited++;

      if (node.nodeType === 3) {
        const t = (node.nodeValue || '').replace(/\s+/g, ' ');
        if (t.trim()) push(t);
        return;
      }
      if (node.nodeType !== 1) return;

      const tag = (node.tagName || '').toUpperCase();
      if (SKIP_TAGS.has(tag)) return;
      if (node.hidden || node.getAttribute?.('aria-hidden') === 'true') return;
      const win = ownerWin(node);
      const style = win.getComputedStyle ? win.getComputedStyle(node) : null;
      if (style && (style.display === 'none' || style.visibility === 'hidden')) return;

      const walkChildren = (nextListDepth = listDepth) => {
        const children = node.shadowRoot ? node.shadowRoot.childNodes : node.childNodes;
        let idx = 1;
        for (const child of children) {
          if (truncated) break;
          walk(child, depth + 1, nextListDepth, idx);
          if (child.nodeType === 1 && (child.tagName || '').toUpperCase() === 'LI') idx++;
        }
      };

      if (/^H[1-6]$/.test(tag)) {
        const lvl = Number(tag[1]);
        push('\n\n' + '#'.repeat(lvl) + ' ');
        walkChildren();
        push('\n\n');
        return;
      }
      if (tag === 'BR') {
        push('\n');
        return;
      }
      if (tag === 'HR') {
        push('\n\n---\n\n');
        return;
      }
      if (tag === 'A' && node.hasAttribute?.('href')) {
        const label = normSpace(node.innerText ?? node.textContent ?? '');
        const cleanHref = sanitizeLinkHref(node.getAttribute('href'));
        if (label && cleanHref) {
          push(`[${label}](${cleanHref})`);
        } else if (label) {
          push(label);
        }
        return;
      }
      if (tag === 'STRONG' || tag === 'B') {
        push('**');
        walkChildren();
        push('**');
        return;
      }
      if (tag === 'EM' || tag === 'I') {
        push('*');
        walkChildren();
        push('*');
        return;
      }
      if (tag === 'PRE') {
        const code = (node.textContent || '').trimEnd();
        push('\n\n```\n' + code + '\n```\n\n');
        return;
      }
      if (tag === 'CODE') {
        push('`' + (node.textContent || '').trim() + '`');
        return;
      }
      if (tag === 'BLOCKQUOTE') {
        push('\n\n> ');
        walkChildren();
        push('\n\n');
        return;
      }
      if (tag === 'UL' || tag === 'OL') {
        push('\n');
        walkChildren(listDepth + 1);
        push('\n');
        return;
      }
      if (tag === 'LI') {
        const indent = '  '.repeat(Math.max(0, listDepth - 1));
        const isOrdered = (node.parentElement?.tagName || '').toUpperCase() === 'OL';
        push('\n' + indent + (isOrdered ? `${olIndex}. ` : '- '));
        walkChildren();
        return;
      }
      if (tag === 'TR') {
        const cells = Array.from(node.children || []).filter((c) => {
          const ct = (c.tagName || '').toUpperCase();
          return ct === 'TD' || ct === 'TH';
        });
        if (cells.length > 0) {
          push('\n| ' + cells.map((c) => normSpace(c.innerText ?? c.textContent ?? '')).join(' | ') + ' |');
        }
        return;
      }
      if (tag === 'P' || tag === 'DIV' || tag === 'SECTION' || tag === 'ARTICLE' || tag === 'MAIN' || tag === 'HEADER' || tag === 'FOOTER') {
        push('\n\n');
        walkChildren();
        push('\n');
        return;
      }
      walkChildren();
    };

    walk(root, 0, 0, 1);
    const cleaned = chunks
      .join('')
      .replace(/[ \t]+\n/g, '\n')
      .replace(/\n{3,}/g, '\n\n')
      .trim();
    const finalText = cleaned.length > maxChars ? cleaned.slice(0, maxChars) : cleaned;
    return {
      format: 'markdown',
      text: finalText,
      chars: finalText.length,
      truncated: truncated || cleaned.length > maxChars,
    };
  };

  // --- Action Dispatch ---

  if (action === 'observe') {
    const gen = resetGeneration();
    const maxElements = Math.max(20, Math.min(400, Number(args.maxElements) || 240));
    const interactiveQuota = Math.ceil((maxElements * 2) / 3);
    const semanticQuota = maxElements - interactiveQuota;

    const interactive = [];
    const semantic = [];
    let order = 0;

    const consider = (el, frameId) => {
      if (!isVisible(el)) return;
      const role = computeRole(el);
      const name = computeName(el);
      if (args.query && !name.toLowerCase().includes(String(args.query).toLowerCase())) return;
      if (isInteractive(el, role)) {
        interactive.push({ el, frameId, order: order++ });
      } else if (isSemanticContext(el, role, name)) {
        semantic.push({ el, frameId, order: order++ });
      }
    };

    if (args.selector) {
      for (const item of querySelectorAllDeep(args.selector)) {
        if (!isVisible(item.el)) continue;
        const name = computeName(item.el);
        if (args.query && !name.toLowerCase().includes(String(args.query).toLowerCase())) continue;
        interactive.push({ el: item.el, frameId: item.frameId, order: order++ });
      }
    } else {
      walkElements(document, (el, meta) => consider(el, meta.frameId));
    }

    const total = interactive.length + semantic.length;
    let takeI = Math.min(interactive.length, interactiveQuota);
    let takeS = Math.min(semantic.length, semanticQuota);
    let remaining = maxElements - (takeI + takeS);
    if (remaining > 0 && takeI < interactive.length) {
      const add = Math.min(remaining, interactive.length - takeI);
      takeI += add;
      remaining -= add;
    }
    if (remaining > 0 && takeS < semantic.length) {
      const add = Math.min(remaining, semantic.length - takeS);
      takeS += add;
    }

    const selected = [...interactive.slice(0, takeI), ...semantic.slice(0, takeS)]
      .sort((a, b) => a.order - b.order);

    const elements = selected.map((item, idx) => {
      const ref = assignRef(item.el, idx + 1);
      return serializeElement(item.el, ref, item.frameId);
    });

    return {
      title: document.title || '',
      url: location.href || '',
      generation: gen,
      elements,
      total,
      truncated: total > elements.length,
    };
  }

  if (action === 'find') {
    const gen = resetGeneration();
    const maxResults = Math.max(1, Math.min(50, Number(args.maxResults) || 20));
    const roleFilter = (args.role || '').trim().toLowerCase();
    const nameFilter = (args.name || '').trim().toLowerCase();
    const queryFilter = (args.query || '').trim().toLowerCase();
    const exact = !!args.exact;

    const matched = [];
    const check = (el, frameId) => {
      if (!isVisible(el)) return;
      const role = computeRole(el);
      const name = computeName(el);
      const nameLower = name.toLowerCase();
      if (roleFilter && role !== roleFilter) return;
      if (nameFilter) {
        if (exact ? nameLower !== nameFilter : !nameLower.includes(nameFilter)) return;
      }
      if (queryFilter) {
        if (!nameLower.includes(queryFilter) && !role.includes(queryFilter)) return;
      }
      matched.push({ el, frameId });
    };

    if (args.selector) {
      for (const item of querySelectorAllDeep(args.selector)) {
        check(item.el, item.frameId);
      }
    } else {
      walkElements(document, (el, meta) => check(el, meta.frameId));
    }

    const sliced = matched.slice(0, maxResults);
    const elements = sliced.map((item, idx) => {
      const ref = assignRef(item.el, idx + 1);
      return serializeElement(item.el, ref, item.frameId);
    });

    return {
      title: document.title || '',
      url: location.href || '',
      generation: gen,
      elements,
      total: matched.length,
      truncated: matched.length > elements.length,
    };
  }

  if (action === 'wait_for') {
    const kind = (args.kind || args.waitKind || '').trim().toLowerCase();
    const val = args.value ?? args.waitValue ?? '';

    if (kind === 'url') {
      const href = location.href || '';
      const ok = val ? href.includes(String(val)) : true;
      return { matched: ok, kind: 'url', value: String(val), url: href, count: ok ? 1 : 0 };
    }
    if (kind === 'text') {
      const bodyText = document.body?.innerText ?? document.body?.textContent ?? '';
      const ok = val ? bodyText.includes(String(val)) : false;
      return { matched: ok, kind: 'text', value: String(val), url: location.href || '', count: ok ? 1 : 0 };
    }
    if (kind === 'selector' || (!kind && args.selector)) {
      const sel = kind === 'selector' ? String(val || args.selector || '') : String(args.selector || '');
      const matches = querySelectorAllDeep(sel).filter((m) => isVisible(m.el));
      return { matched: matches.length > 0, kind: 'selector', value: sel, url: location.href || '', count: matches.length };
    }
    // Legacy query fallback
    if (args.query) {
      const q = String(args.query).toLowerCase();
      let count = 0;
      walkElements(document, (el) => {
        if (isVisible(el) && computeName(el).toLowerCase().includes(q)) count++;
      });
      return { matched: count > 0, kind: 'text', value: String(args.query), url: location.href || '', count };
    }
    throw new Error('wait_for requires kind ("url"|"text"|"selector") and value');
  }

  if (action === 'click') {
    if (args.button && args.button !== 'left') {
      throw new Error('Only left click is supported');
    }
    const el = resolveRef(args.ref);
    ensureInteractable(el);
    const { x, y } = centerPoint(el);
    dispatchPointerMouse(el, 'pointerdown', x, y, { buttons: 1 });
    dispatchPointerMouse(el, 'mousedown', x, y, { buttons: 1 });
    el.focus?.();
    dispatchPointerMouse(el, 'pointerup', x, y, { buttons: 0 });
    dispatchPointerMouse(el, 'mouseup', x, y, { buttons: 0 });
    el.click();
    return { clicked: true, url: location.href || '' };
  }

  if (action === 'fill') {
    const el = resolveRef(args.ref);
    ensureInteractable(el);
    fillElement(el, args.text ?? '');
    return { filled: true };
  }

  if (action === 'press' || action === 'type') {
    const target = args.ref ? resolveRef(args.ref) : (document.activeElement || document.body);
    if (!target) throw new Error('No active element for key/text input');
    if (args.ref) {
      ensureInteractable(target);
      target.focus?.();
    }
    const mods = new Set((args.modifiers || []).map((m) => String(m).toLowerCase()));
    const modInit = {
      ctrlKey: mods.has('control') || mods.has('ctrl'),
      shiftKey: mods.has('shift'),
      altKey: mods.has('alt') || mods.has('option'),
      metaKey: mods.has('meta') || mods.has('command') || mods.has('cmd'),
    };

    const keyInput = action === 'type' ? '' : String(args.key || '');
    const nav = NAV_KEYS.get(keyInput);
    if (nav) {
      const win = ownerWin(target);
      const evtInit = {
        key: nav.key,
        code: nav.code,
        keyCode: nav.keyCode,
        which: nav.keyCode,
        bubbles: true,
        cancelable: true,
        composed: true,
        ...modInit,
      };
      const kd = typeof win.KeyboardEvent === 'function' ? new win.KeyboardEvent('keydown', evtInit) : new Event('keydown', evtInit);
      const notPrevented = target.dispatchEvent(kd);
      if (nav.key === 'Enter') {
        const kp = typeof win.KeyboardEvent === 'function' ? new win.KeyboardEvent('keypress', evtInit) : new Event('keypress', evtInit);
        target.dispatchEvent(kp);
        if (notPrevented) {
          const tag = (target.tagName || '').toUpperCase();
          if (tag === 'BUTTON' || tag === 'A') {
            target.click();
          } else if (tag === 'INPUT' && target.form) {
            if (typeof target.form.requestSubmit === 'function') {
              target.form.requestSubmit();
            } else {
              target.form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
            }
          }
        }
      } else if (nav.key === 'Backspace' && notPrevented) {
        const tag = (target.tagName || '').toUpperCase();
        if ((tag === 'INPUT' || tag === 'TEXTAREA') && !target.readOnly && !isDisabled(target)) {
          const cur = target.value || '';
          const start = typeof target.selectionStart === 'number' ? target.selectionStart : cur.length;
          const end = typeof target.selectionEnd === 'number' ? target.selectionEnd : cur.length;
          if (end > start) {
            const next = cur.slice(0, start) + cur.slice(end);
            fillElement(target, next);
          } else if (start > 0) {
            const next = cur.slice(0, start - 1) + cur.slice(end);
            fillElement(target, next);
          }
        }
      }
      const ku = typeof win.KeyboardEvent === 'function' ? new win.KeyboardEvent('keyup', evtInit) : new Event('keyup', evtInit);
      target.dispatchEvent(ku);
      return { pressed: nav.key, mode: 'key' };
    }

    const text = args.text != null && args.text !== '' ? String(args.text) : keyInput;
    if (!text) throw new Error('press requires key or text');
    if (text.length > 10000) throw new Error('press text exceeds 10,000 character limit');
    insertTextAtCursor(target, text);
    return { inserted: text.length, mode: 'text' };
  }

  if (action === 'hover') {
    const el = resolveRef(args.ref);
    ensureInteractable(el);
    const { x, y } = centerPoint(el);
    dispatchPointerMouse(el, 'pointerover', x, y);
    dispatchPointerMouse(el, 'pointerenter', x, y);
    dispatchPointerMouse(el, 'mouseover', x, y);
    dispatchPointerMouse(el, 'mouseenter', x, y);
    dispatchPointerMouse(el, 'pointermove', x, y);
    dispatchPointerMouse(el, 'mousemove', x, y);
    return { hovered: true };
  }

  if (action === 'drag') {
    const source = resolveRef(args.sourceRef || args.ref);
    const target = resolveRef(args.targetRef || args.toRef);
    ensureInteractable(source);
    if (typeof target.scrollIntoView === 'function') {
      target.scrollIntoView({ block: 'center', inline: 'center' });
    }
    const start = centerPoint(source);
    const end = centerPoint(target);
    const win = ownerWin(source);
    const dt = typeof win.DataTransfer === 'function' ? new win.DataTransfer() : undefined;
    const dispatchDrag = (el, type, x, y) => {
      if (typeof win.DragEvent === 'function') {
        el.dispatchEvent(new win.DragEvent(type, { bubbles: true, cancelable: true, composed: true, clientX: x, clientY: y, dataTransfer: dt }));
      } else {
        el.dispatchEvent(new Event(type, { bubbles: true, cancelable: true }));
      }
    };

    let pressed = false;
    try {
      dispatchPointerMouse(source, 'pointerdown', start.x, start.y, { buttons: 1 });
      dispatchPointerMouse(source, 'mousedown', start.x, start.y, { buttons: 1 });
      pressed = true;
      dispatchDrag(source, 'dragstart', start.x, start.y);
      const steps = 4;
      for (let i = 1; i <= steps; i++) {
        const mx = start.x + ((end.x - start.x) * i) / steps;
        const my = start.y + ((end.y - start.y) * i) / steps;
        const moveTarget = i === steps ? target : source;
        dispatchPointerMouse(moveTarget, 'pointermove', mx, my, { buttons: 1 });
        dispatchPointerMouse(moveTarget, 'mousemove', mx, my, { buttons: 1 });
      }
      dispatchDrag(target, 'dragenter', end.x, end.y);
      dispatchDrag(target, 'dragover', end.x, end.y);
      dispatchDrag(target, 'drop', end.x, end.y);
    } finally {
      if (pressed) {
        dispatchPointerMouse(target, 'pointerup', end.x, end.y, { buttons: 0 });
        dispatchPointerMouse(target, 'mouseup', end.x, end.y, { buttons: 0 });
        dispatchDrag(source, 'dragend', end.x, end.y);
      }
    }
    return { dragged: true };
  }

  if (action === 'scroll') {
    let targetEl = null;
    let targetLabel = 'window';
    let isWindow = true;
    if (args.ref) {
      targetEl = resolveRef(args.ref);
      targetLabel = args.ref;
      isWindow = false;
    } else if (args.selector) {
      const found = querySelectorDeep(args.selector);
      if (!found) throw new Error('Scroll container not found: ' + args.selector);
      targetEl = found.el;
      targetLabel = args.selector;
      isWindow = false;
    } else {
      targetEl = document.scrollingElement || document.documentElement || document.body;
    }

    const metrics = () => ({
      scrollTop: Number(isWindow ? (window.scrollY ?? targetEl?.scrollTop ?? 0) : (targetEl?.scrollTop ?? 0)),
      scrollLeft: Number(isWindow ? (window.scrollX ?? targetEl?.scrollLeft ?? 0) : (targetEl?.scrollLeft ?? 0)),
      scrollHeight: Number(targetEl?.scrollHeight ?? 0),
      scrollWidth: Number(targetEl?.scrollWidth ?? 0),
      clientHeight: Number(isWindow ? (window.innerHeight ?? targetEl?.clientHeight ?? 0) : (targetEl?.clientHeight ?? 0)),
      clientWidth: Number(isWindow ? (window.innerWidth ?? targetEl?.clientWidth ?? 0) : (targetEl?.clientWidth ?? 0)),
    });

    const before = metrics();
    const pos = (args.position || '').trim().toLowerCase();
    if (pos === 'top') {
      if (isWindow && typeof window.scrollTo === 'function') window.scrollTo(before.scrollLeft, 0);
      else if (targetEl) targetEl.scrollTop = 0;
    } else if (pos === 'bottom') {
      const maxY = Math.max(0, before.scrollHeight - before.clientHeight);
      if (isWindow && typeof window.scrollTo === 'function') window.scrollTo(before.scrollLeft, maxY);
      else if (targetEl) targetEl.scrollTop = maxY;
    } else {
      const dx = Number(args.deltaX || 0);
      const dy = Number(args.deltaY || 0);
      if (!Number.isFinite(dx) || !Number.isFinite(dy) || Math.abs(dx) > 100000 || Math.abs(dy) > 100000) {
        throw new Error('Invalid scroll delta');
      }
      if (isWindow && typeof window.scrollBy === 'function') {
        window.scrollBy(dx, dy);
      } else if (targetEl && typeof targetEl.scrollBy === 'function') {
        targetEl.scrollBy(dx, dy);
      } else if (targetEl) {
        targetEl.scrollLeft = (targetEl.scrollLeft || 0) + dx;
        targetEl.scrollTop = (targetEl.scrollTop || 0) + dy;
      }
    }
    const after = metrics();
    return {
      target: targetLabel,
      before,
      after,
      moved: after.scrollTop !== before.scrollTop || after.scrollLeft !== before.scrollLeft,
    };
  }

  if (action === 'extract') {
    let targetEl = document.body || document.documentElement;
    if (args.ref) {
      targetEl = resolveRef(args.ref);
    } else if (args.selector) {
      const found = querySelectorDeep(args.selector);
      if (!found) throw new Error('Element not found');
      targetEl = found.el;
    }
    if (!targetEl) throw new Error('Element not found');
    const maxChars = Math.max(1, Math.min(100000, Number(args.maxChars) || 20000));
    const fmt = (args.format || 'text').trim().toLowerCase();
    if (fmt === 'markdown') {
      return extractMarkdown(targetEl, maxChars);
    }
    const rawText = targetEl.innerText ?? targetEl.textContent ?? '';
    const sliced = rawText.slice(0, maxChars);
    return {
      format: 'text',
      text: sliced,
      chars: sliced.length,
      truncated: rawText.length > maxChars,
    };
  }

  if (action === 'select_option') {
    let el = null;
    let selLabel = args.selector || args.ref || '';
    if (args.ref) {
      el = resolveRef(args.ref);
    } else if (args.selector) {
      const found = querySelectorDeep(args.selector);
      if (!found) throw new Error('Select element not found: ' + args.selector);
      el = found.el;
    } else {
      throw new Error('select_option requires ref or selector');
    }
    if ((el.tagName || '').toUpperCase() !== 'SELECT') {
      throw new Error('Element is not a select');
    }
    if (isDisabled(el)) throw new Error('Element disabled');

    const options = Array.from(el.options || []);
    const chosen = new Set();

    if (Array.isArray(args.values) && args.values.length > 0) {
      if (!el.multiple && args.values.length !== 1) {
        throw new Error('Single select requires one value');
      }
      for (const v of args.values) {
        const opt = options.find((o) => o.value === v && !o.disabled);
        if (!opt) throw new Error('Option unavailable: ' + v);
        chosen.add(opt);
      }
    } else if (args.index !== null && args.index !== undefined) {
      const idx = Number(args.index);
      if (!Number.isInteger(idx) || idx < 0 || idx >= options.length || options[idx].disabled) {
        throw new Error('Option index unavailable: ' + idx);
      }
      chosen.add(options[idx]);
    } else if (args.label !== null && args.label !== undefined && args.label !== '') {
      const want = String(args.label).trim();
      const opt = options.find((o) => !o.disabled && ((o.label || '').trim() === want || (o.textContent || '').trim() === want));
      if (!opt) throw new Error('Option label unavailable: ' + want);
      chosen.add(opt);
    } else if (args.value !== null && args.value !== undefined && args.value !== '') {
      const want = String(args.value);
      const opt = options.find((o) => o.value === want && !o.disabled);
      if (!opt) throw new Error('Option value unavailable: ' + want);
      chosen.add(opt);
    } else {
      throw new Error('select_option requires value, label, index, or values');
    }

    for (const o of options) {
      o.selected = chosen.has(o);
    }
    el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    const selectedOpts = options.filter((o) => o.selected);
    return {
      selector: selLabel,
      selected: selectedOpts.map((o) => o.value),
      labels: selectedOpts.map((o) => (o.label || o.textContent || '').trim()),
    };
  }

  if (action === 'upload') {
    let el = null;
    if (args.ref) {
      el = resolveRef(args.ref);
    } else if (args.selector) {
      const found = querySelectorDeep(args.selector);
      if (!found) throw new Error('File input not found: ' + args.selector);
      el = found.el;
    } else {
      throw new Error('upload requires ref or selector');
    }
    if ((el.tagName || '').toUpperCase() !== 'INPUT' || (el.type || '').toLowerCase() !== 'file') {
      throw new Error('Target element is not a file input');
    }
    if (isDisabled(el)) throw new Error('File input is disabled');
    if (!Array.isArray(files) || files.length === 0) {
      throw new Error('No authorized files provided for upload');
    }
    if (!el.multiple && files.length > 1) {
      throw new Error('File input does not accept multiple files');
    }
    const win = ownerWin(el);
    if (typeof win.DataTransfer !== 'function' || typeof win.File !== 'function') {
      throw new Error('DataTransfer/File API unavailable in this environment');
    }
    const dt = new win.DataTransfer();
    for (const f of files) {
      const bin = atob(f.base64 || '');
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      dt.items.add(new win.File([bytes], f.name || 'upload.bin', { type: f.mimeType || 'application/octet-stream' }));
    }
    el.files = dt.files;
    el.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    return { count: files.length, files: files.map((f) => f.name) };
  }

  if (action === 'dom_action') {
    const op = (args.domAction || args.action || '').trim().toLowerCase();
    const sel = (args.selector || '').trim();
    if (!sel) throw new Error('dom_action requires selector');
    if (!['focus', 'fill', 'click', 'inspect'].includes(op)) {
      throw new Error('dom_action requires action in focus|fill|click|inspect');
    }
    const found = querySelectorDeep(sel);
    if (!found) throw new Error('Element not found for selector: ' + sel);
    const { el, inShadow } = found;

    if (op === 'focus') {
      if (isDisabled(el)) throw new Error('Element disabled');
      el.scrollIntoView?.({ block: 'center', inline: 'center' });
      el.focus?.();
    } else if (op === 'fill') {
      el.scrollIntoView?.({ block: 'center', inline: 'center' });
      fillElement(el, args.text ?? '');
    } else if (op === 'click') {
      if (isDisabled(el)) throw new Error('Element disabled');
      el.scrollIntoView?.({ block: 'center', inline: 'center' });
      if (!isVisible(el)) throw new Error('Element not visible');
      el.click();
    }

    const tag = (el.tagName || '').toLowerCase();
    const inputType = tag === 'input' ? (el.getAttribute?.('type') || el.type || 'text').toLowerCase() : '';
    let valuePreview = null;
    if (tag === 'input' && inputType === 'password') {
      valuePreview = null; // Never leak password field contents.
    } else if (tag === 'input' || tag === 'textarea' || tag === 'select') {
      valuePreview = String(el.value ?? '').slice(0, 200);
    } else if (isEditable(el)) {
      valuePreview = String(el.textContent ?? '').slice(0, 200);
    }

    return {
      action: op,
      selector: sel,
      tag,
      role: computeRole(el),
      name: computeName(el),
      editable: isEditable(el),
      disabled: isDisabled(el),
      visible: isVisible(el),
      inShadowDom: inShadow,
      valuePreview,
    };
  }

  throw new Error('Unsupported DOM action: ' + action);
}
