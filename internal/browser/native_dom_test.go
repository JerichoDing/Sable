package browser

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"
)

func TestNativeDOMScriptSemantics(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun required to execute native_dom.js unit harness")
	}

	harness := `
const fn = (` + nativeDOM + `);

// Minimal deterministic DOM mock supporting Shadow DOM, Events, Selection, DataTransfer, File, Select, Scroll, Markdown.
class MockEvent {
  constructor(type, init = {}) {
    this.type = type;
    this.bubbles = !!init.bubbles;
    this.cancelable = !!init.cancelable;
    this.defaultPrevented = false;
    Object.assign(this, init);
  }
  preventDefault() { this.defaultPrevented = true; }
}
globalThis.Event = MockEvent;
globalThis.MouseEvent = class MouseEvent extends MockEvent {};
globalThis.PointerEvent = class PointerEvent extends MockEvent {};
globalThis.KeyboardEvent = class KeyboardEvent extends MockEvent {};
globalThis.InputEvent = class InputEvent extends MockEvent {};
globalThis.DragEvent = class DragEvent extends MockEvent {};
globalThis.File = class MockFile {
  constructor(parts, name, opts = {}) {
    this.parts = parts;
    this.name = name;
    this.type = opts.type || '';
    this.size = parts.reduce((n, p) => n + (p.byteLength ?? String(p).length), 0);
  }
};
globalThis.DataTransfer = class MockDataTransfer {
  constructor() {
    this._files = [];
    this.items = { add: (f) => this._files.push(f) };
  }
  get files() { return this._files; }
};

class MockTextNode {
  constructor(value) { this.nodeType = 3; this.nodeValue = value; this.childNodes = []; }
}

class MockElement {
  constructor(tag, attrs = {}, text = '') {
    this.nodeType = 1;
    this.tagName = tag.toUpperCase();
    this.attrs = new Map(Object.entries(attrs));
    this.children = [];
    this.childNodes = [];
    this.parentElement = null;
    this.isConnected = true;
    this.hidden = false;
    this.disabled = !!attrs.disabled;
    this.readOnly = !!attrs.readonly;
    this.isContentEditable = attrs.contenteditable === 'true' || attrs.contenteditable === '';
    this.value = attrs.value ?? '';
    this.type = attrs.type ?? 'text';
    this.id = attrs.id ?? '';
    this.scrollTop = 0;
    this.scrollLeft = 0;
    this.scrollHeight = 1000;
    this.scrollWidth = 500;
    this.clientHeight = 200;
    this.clientWidth = 500;
    this.events = [];
    this.listeners = new Map();
    this.shadowRoot = null;
    this.options = [];
    this.multiple = !!attrs.multiple;
    this.files = [];
    this._rect = { x: 10, y: 10, left: 10, top: 10, right: 110, bottom: 40, width: 100, height: 30 };
    if (text) {
      this.childNodes.push(new MockTextNode(text));
    }
  }
  get ownerDocument() { return globalThis.document; }
  get textContent() {
    if (this.childNodes.length === 0) return '';
    return this.childNodes.map(c => c.nodeType === 3 ? c.nodeValue : c.textContent).join('');
  }
  set textContent(v) {
    this.childNodes = [new MockTextNode(String(v))];
  }
  get innerText() { return this.textContent; }
  getAttribute(k) { return this.attrs.has(k) ? String(this.attrs.get(k)) : null; }
  hasAttribute(k) { return this.attrs.has(k); }
  appendChild(child) {
    if (child.nodeType === 1) {
      child.parentElement = this;
      this.children.push(child);
    }
    this.childNodes.push(child);
    return child;
  }
  getBoundingClientRect() { return this._rect; }
  scrollIntoView() {}
  scrollBy(dx, dy) { this.scrollLeft += dx; this.scrollTop += dy; }
  focus() { globalThis.document.activeElement = this; this.events.push('focus'); }
  click() { this.events.push('click'); }
  getRootNode() { return this._root || globalThis.document; }
  addEventListener(type, cb) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(cb);
  }
  dispatchEvent(ev) {
    this.events.push(ev.type);
    for (const cb of (this.listeners.get(ev.type) || [])) {
      cb(ev);
    }
    return !ev.defaultPrevented;
  }
  matches(sel) {
    for (const part of sel.split(',').map(s => s.trim())) {
      if (part === '*') return true;
      if (part.startsWith('#') && this.id === part.slice(1)) return true;
      if (part.toUpperCase() === this.tagName) return true;
      if (part.startsWith('[') && part.endsWith(']')) {
        const inner = part.slice(1, -1);
        const eq = inner.indexOf('=');
        if (eq > 0) {
          const k = inner.slice(0, eq);
          const v = inner.slice(eq + 1).replace(/^["']|["']$/g, '');
          if (this.getAttribute(k) === v) return true;
        } else if (this.hasAttribute(inner)) return true;
      }
    }
    return false;
  }
  querySelectorAll(sel) {
    const out = [];
    const walk = (node) => {
      for (const ch of node.children || []) {
        if (ch.matches(sel)) out.push(ch);
        walk(ch);
      }
    };
    walk(this);
    return out;
  }
}

globalThis.HTMLInputElement = function() {};
globalThis.HTMLTextAreaElement = function() {};
globalThis.getComputedStyle = (el) => ({ display: el._display || 'block', visibility: el._visibility || 'visible', opacity: '1' });
globalThis.innerWidth = 0; // Verify Quiet Mode works even with 0 viewport in mock
globalThis.innerHeight = 0;
globalThis.window = globalThis;
globalThis.location = { href: 'https://sable.dev/app/page?secret=1#top' };
globalThis.scrollX = 0;
globalThis.scrollY = 0;
globalThis.scrollBy = (dx, dy) => { globalThis.scrollX += dx; globalThis.scrollY += dy; };
globalThis.scrollTo = (x, y) => { globalThis.scrollX = x; globalThis.scrollY = y; };

let execCommandCalls = [];
globalThis.getSelection = () => ({ removeAllRanges() {}, addRange() {} });

const body = new MockElement('body');
globalThis.document = {
  title: 'Sable Test',
  body,
  documentElement: body,
  scrollingElement: body,
  defaultView: globalThis,
  activeElement: body,
  createRange: () => ({ selectNodeContents() {} }),
  execCommand: (cmd, _, text) => {
    execCommandCalls.push({ cmd, text });
    if (globalThis.document.activeElement) {
      globalThis.document.activeElement.textContent = text;
    }
    return true;
  },
  querySelectorAll: (sel) => body.querySelectorAll(sel),
  getElementById: (id) => body.querySelectorAll('#' + id)[0] || null,
  elementFromPoint: () => null,
};

// 1. Build 300 interactive buttons + 200 semantic headings to test 240/400 (2/3 interactive + 1/3 semantic) pruning.
for (let i = 0; i < 300; i++) {
  body.appendChild(new MockElement('button', { id: 'btn-' + i }, 'Button ' + i));
}
for (let i = 0; i < 200; i++) {
  body.appendChild(new MockElement('h2', { id: 'h-' + i }, 'Heading ' + i));
}
const obs240 = fn({ action: 'observe', args: { maxElements: 240 }, generation: 1 });
const interactiveCount = obs240.elements.filter(e => e.role === 'button').length;
const semanticCount = obs240.elements.filter(e => e.role === 'heading').length;
if (obs240.elements.length !== 240 || interactiveCount !== 160 || semanticCount !== 80 || !obs240.truncated) {
  throw new Error('240 pruning mismatch: len=' + obs240.elements.length + ' i=' + interactiveCount + ' s=' + semanticCount);
}
if ('text' in obs240) {
  throw new Error('observe should not return legacy 30KB text dump');
}
// Symbol-keyed state must not pollute Object.keys(globalThis)
if (Object.keys(globalThis).some(k => k.includes('sable.browser'))) {
  throw new Error('state leaked into enumerable globalThis keys');
}

// 2. Test full ref invalidation on find + editable flag + open Shadow DOM traversal.
const oldRef = obs240.elements[0].ref;
body.children = [];
body.childNodes = [];

const txtInput = new MockElement('input', { id: 'username', type: 'text', placeholder: 'Username' });
const pwInput = new MockElement('input', { id: 'secret-pw', type: 'password', value: 'super-secret' });
const roInput = new MockElement('input', { id: 'ro', type: 'text', readonly: true });
const richDiv = new MockElement('div', { id: 'editor', contenteditable: 'true' }, 'old rich');
const host = new MockElement('div', { id: 'shadow-host' });
const shadowBtn = new MockElement('button', { id: 'shadow-btn' }, 'Shadow Action');
const shadowRoot = new MockElement('div');
shadowBtn._root = shadowRoot;
shadowRoot.appendChild(shadowBtn);
host.shadowRoot = shadowRoot;

const scroller = new MockElement('div', { id: 'inner-scroll' });
scroller.scrollHeight = 1500;
scroller.clientHeight = 300;

const selEl = new MockElement('select', { id: 'country' });
const opt1 = { value: 'us', label: 'United States', textContent: 'United States', disabled: false, selected: false };
const opt2 = { value: 'jp', label: 'Japan', textContent: 'Japan', disabled: false, selected: false };
const opt3 = { value: 'xx', label: 'Disabled', textContent: 'Disabled', disabled: true, selected: false };
selEl.options = [opt1, opt2, opt3];

const fileInput = new MockElement('input', { id: 'uploader', type: 'file' });
const dragSrc = new MockElement('div', { id: 'drag-src', role: 'button' }, 'Drag Me');
const dragDst = new MockElement('div', { id: 'drag-dst', role: 'button' }, 'Drop Here');
dragDst.addEventListener('drop', () => { throw new Error('simulated drop listener error'); });

const mdContainer = new MockElement('article', { id: 'article' });
mdContainer.appendChild(new MockElement('h1', {}, 'Title'));
mdContainer.appendChild(new MockElement('a', { href: 'https://docs.sable.dev/guide/intro?token=SECRET#frag' }, 'Read Guide'));
const hiddenP = new MockElement('p', {}, 'HIDDEN_SECRET');
hiddenP.hidden = true;
mdContainer.appendChild(hiddenP);
mdContainer.appendChild(new MockElement('script', {}, 'alert("XSS")'));

for (const el of [txtInput, pwInput, roInput, richDiv, host, scroller, selEl, fileInput, dragSrc, dragDst, mdContainer]) {
  body.appendChild(el);
}

const obs2 = fn({ action: 'observe', args: { maxElements: 240 }, generation: 2 });
let staleThrew = false;
try {
  fn({ action: 'click', args: { ref: oldRef } });
} catch (e) {
  staleThrew = String(e.message).includes('Stale');
}
if (!staleThrew) throw new Error('old ref was not invalidated on observe');

const byId = Object.fromEntries(obs2.elements.map(e => [e.name || e.role, e]));
const userEl = obs2.elements.find(e => e.name === 'Username');
const roEl = obs2.elements.find(e => e.role === 'textbox' && !e.editable);
const richEl = obs2.elements.find(e => e.name === 'old rich');
const shEl = obs2.elements.find(e => e.name === 'Shadow Action');
if (!userEl?.editable) throw new Error('textbox should be editable=true');
if (!roEl || roEl.editable) throw new Error('readonly textbox should be editable=false');
if (!richEl?.editable) throw new Error('contenteditable should be editable=true');
if (!shEl) throw new Error('open Shadow DOM button not discovered by observe');

// 3. fill standard input & contenteditable (execCommand)
fn({ action: 'fill', args: { ref: userEl.ref, text: 'jericho' } });
if (txtInput.value !== 'jericho' || !txtInput.events.includes('input') || !txtInput.events.includes('change')) {
  throw new Error('standard fill failed: ' + txtInput.value + ' ' + txtInput.events);
}
execCommandCalls = [];
fn({ action: 'fill', args: { ref: richEl.ref, text: 'rich updated' } });
if (execCommandCalls.length !== 1 || execCommandCalls[0].cmd !== 'insertText' || richDiv.textContent !== 'rich updated') {
  throw new Error('contenteditable fill did not use execCommand insertText');
}

// 4. press: nav key vs text insertion
fn({ action: 'press', args: { ref: userEl.ref, key: 'Backspace' } });
if (txtInput.value !== 'jerich') throw new Error('Backspace press failed: ' + txtInput.value);
fn({ action: 'press', args: { ref: userEl.ref, text: 'o!' } });
if (txtInput.value !== 'jericho!') throw new Error('text press failed: ' + txtInput.value);

// 5. hover & drag (mouseup/pointerup guaranteed even when drop throws)
const srcEl = obs2.elements.find(e => e.name === 'Drag Me');
const dstEl = obs2.elements.find(e => e.name === 'Drop Here');
fn({ action: 'hover', args: { ref: srcEl.ref } });
if (!dragSrc.events.includes('pointerover') || !dragSrc.events.includes('mousemove')) {
  throw new Error('hover missing pointer/mouse events');
}
let dragThrew = false;
try {
  fn({ action: 'drag', args: { sourceRef: srcEl.ref, targetRef: dstEl.ref } });
} catch {
  dragThrew = true;
}
if (!dragThrew || !dragDst.events.includes('mouseup') || !dragDst.events.includes('pointerup')) {
  throw new Error('drag did not guarantee mouseup/pointerup in finally: ' + dragDst.events);
}

// 6. scroll internal container + metrics
const scrollRes = fn({ action: 'scroll', args: { selector: '#inner-scroll', deltaY: 250 } });
if (!scrollRes.moved || scrollRes.before.scrollTop !== 0 || scrollRes.after.scrollTop !== 250) {
  throw new Error('internal scroll metrics mismatch: ' + JSON.stringify(scrollRes));
}
const scrollBottom = fn({ action: 'scroll', args: { selector: '#inner-scroll', position: 'bottom' } });
if (!scrollBottom.moved || scrollBottom.after.scrollTop !== 1200) {
  throw new Error('scroll bottom mismatch: ' + JSON.stringify(scrollBottom));
}

// 7. extract bounded Markdown (strips query/hash, skips hidden & script)
const mdRes = fn({ action: 'extract', args: { selector: '#article', format: 'markdown', maxChars: 2000 } });
if (!mdRes.text.includes('# Title') || !mdRes.text.includes('[Read Guide](https://docs.sable.dev/guide/intro)')) {
  throw new Error('markdown extract mismatch: ' + mdRes.text);
}
if (mdRes.text.includes('SECRET') || mdRes.text.includes('XSS') || mdRes.text.includes('HIDDEN')) {
  throw new Error('markdown leaked query/hidden/script: ' + mdRes.text);
}

// 8. select_option by label and index
const selByLabel = fn({ action: 'select_option', args: { selector: '#country', label: 'Japan' } });
if (selByLabel.selected[0] !== 'jp') throw new Error('select_option label failed: ' + JSON.stringify(selByLabel));
const selByIdx = fn({ action: 'select_option', args: { selector: '#country', index: 0 } });
if (selByIdx.selected[0] !== 'us') throw new Error('select_option index failed: ' + JSON.stringify(selByIdx));

// 9. upload via DataTransfer + File
const upRes = fn({
  action: 'upload',
  args: { selector: '#uploader' },
  files: [{ name: 'notes.txt', mimeType: 'text/plain', base64: btoa('hello world') }],
});
if (upRes.count !== 1 || fileInput.files.length !== 1 || fileInput.files[0].name !== 'notes.txt') {
  throw new Error('upload DataTransfer failed: ' + JSON.stringify(upRes));
}

// 10. dom_action across open Shadow DOM + password valuePreview === null
const domShadow = fn({ action: 'dom_action', args: { domAction: 'click', selector: '#shadow-btn' } });
if (!domShadow.inShadowDom || !shadowBtn.events.includes('click')) {
  throw new Error('dom_action failed to pierce open Shadow DOM: ' + JSON.stringify(domShadow));
}
const domPw = fn({ action: 'dom_action', args: { domAction: 'inspect', selector: '#secret-pw' } });
if (domPw.valuePreview !== null) {
  throw new Error('password valuePreview MUST be null, got: ' + JSON.stringify(domPw.valuePreview));
}

// 11. find invalidates previous refs + matches role & exact name
const prevRef = userEl.ref;
const findRes = fn({ action: 'find', args: { role: 'button', name: 'Shadow Action', exact: true, maxResults: 5 }, generation: 3 });
if (findRes.elements.length !== 1 || findRes.elements[0].name !== 'Shadow Action') {
  throw new Error('find failed: ' + JSON.stringify(findRes));
}
let staleAfterFind = false;
try { fn({ action: 'click', args: { ref: prevRef } }); } catch { staleAfterFind = true; }
if (!staleAfterFind) throw new Error('find did not invalidate prior refs');

// 12. wait_for url/text/selector
const wUrl = fn({ action: 'wait_for', args: { kind: 'url', value: 'sable.dev/app' } });
const wSel = fn({ action: 'wait_for', args: { kind: 'selector', value: '#shadow-btn' } });
if (!wUrl.matched || !wSel.matched) throw new Error('wait_for failed');

console.log(JSON.stringify({ ok: true }));
`

	cmd := exec.Command(bun, "-e", harness)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("native_dom.js harness failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || !out.OK {
		t.Fatalf("unexpected harness output: %q (%v)", stdout.String(), err)
	}
}
