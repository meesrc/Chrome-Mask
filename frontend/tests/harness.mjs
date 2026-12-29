// Headless harness for the hand-written, bundler-free frontend.
//
// app.js is a classic browser script: top-level const/let, DOM access, and
// window.go.main.App.* binding calls. We load its REAL source (never a copy)
// into a Node vm context under a minimal DOM + Wails-binding stub, then read
// back the pieces we want to assert on. No jsdom, no npm — just node:vm and a
// small fake element. Keeping app.js untouched means the tests exercise exactly
// what ships.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

const APP_JS = fileURLToPath(new URL('../dist/app.js', import.meta.url));
const I18N_JS = fileURLToPath(new URL('../dist/i18n.js', import.meta.url));

class ClassList {
  constructor() { this._s = new Set(); }
  add(c) { this._s.add(c); }
  remove(c) { this._s.delete(c); }
  contains(c) { return this._s.has(c); }
  toggle(c, force) {
    const on = force === undefined ? !this._s.has(c) : force;
    if (on) this._s.add(c); else this._s.delete(c);
    return on;
  }
}

// FakeEl covers the element surface app.js actually touches. tagName defaults to
// INPUT; pass 'SELECT' when a test needs the <select> option-injection branch.
class FakeEl {
  constructor(id = '', tagName = 'INPUT') {
    this.id = id;
    this.tagName = tagName;
    this._value = '';
    this.innerHTML = '';
    this.textContent = '';
    this.className = '';
    this.placeholder = '';
    this.checked = false;
    this.disabled = false;
    this.firstChild = null;
    this.options = [];
    this.children = [];
    this._attrs = {};
    this._listeners = {};
    this.style = {};
    this.dataset = {};
    this.classList = new ClassList();
  }
  get value() { return this._value; }
  set value(v) { this._value = v == null ? '' : String(v); }
  addEventListener(type, cb) { (this._listeners[type] ||= []).push(cb); }
  removeEventListener() {}
  // Fire a captured listener — how tests simulate user input.
  dispatch(type, ev) { for (const cb of this._listeners[type] || []) cb(ev || { target: this }); }
  setAttribute(k, v) { this._attrs[k] = String(v); }
  removeAttribute(k) { delete this._attrs[k]; }
  hasAttribute(k) { return k in this._attrs; }
  focus() {}
  insertAdjacentHTML(_pos, html) { this.innerHTML += html; }
  remove() {}
  appendChild(c) { this.children.push(c); return c; }
  insertBefore(n) { this.options.unshift(n); return n; }
  querySelector() { return new FakeEl(); }
  querySelectorAll() { return []; }
}

// Loads app.js fresh into an isolated context. `apiImpl` overrides individual
// window.go.main.App methods; unspecified ones return sane empty values so the
// module's bottom init (refresh/refreshProxies/checkFpStatus/listDevices) runs
// without throwing. Returns handles into the loaded module plus DOM helpers.
export function loadApp({ apiImpl = {}, elements = {}, lang = 'zh-CN', platform = 'Win32' } = {}) {
  const registry = new Map();
  for (const [id, el] of Object.entries(elements)) registry.set(id, el);
  const getEl = (id) => {
    if (!registry.has(id)) registry.set(id, new FakeEl(id));
    return registry.get(id);
  };

  const calls = {};
  const record = (name, ret) => (...args) => {
    (calls[name] ||= []).push(args);
    const impl = apiImpl[name];
    return Promise.resolve(impl ? impl(...args) : ret);
  };

  const App = new Proxy({}, {
    get(_t, name) {
      // Every binding is an async no-op by default, recording its args, so tests
      // can assert what the UI would have sent to Go.
      const defaults = {
        GetProfiles: [], GetRunningStatus: {}, GetProxies: [],
        FPBrowserStatus: { installed: true }, ListDevices: [],
      };
      return record(name, name in defaults ? defaults[name] : undefined);
    },
  });

  // Document listeners are recorded rather than dropped: app.js tracks where a
  // mouse press started (to tell a click on a backdrop from a drag that merely
  // ended there), and that is only observable by firing the real listener.
  const docListeners = {};
  const documentStub = {
    getElementById: getEl,
    querySelectorAll: () => [],
    querySelector: () => new FakeEl(),
    createElement: (tag) => new FakeEl('', String(tag).toUpperCase()),
    addEventListener: (type, cb) => { (docListeners[type] ||= []).push(cb); },
    removeEventListener: () => {},
    body: new FakeEl('body'),
    documentElement: {},
  };

  const windowStub = {
    go: { main: { App } },
    runtime: { EventsOn: () => {}, EventsEmit: () => {} },
    addEventListener: () => {},
  };

  const sandbox = {
    atob: (v) => Buffer.from(v, 'base64').toString('binary'),
    URL, // parseProxyURL: without it every ordinary proxy takes the unparsed fallback

    window: windowStub,
    document: documentStub,
    navigator: { language: 'en-US', platform },
    localStorage: { getItem: () => lang, setItem: () => {} },
    setInterval: () => 0,
    clearInterval: () => {},
    setTimeout: () => 0,
    confirm: () => true,
    console,
  };
  sandbox.globalThis = sandbox;

  const src = readFileSync(APP_JS, 'utf8') +
    '\n;globalThis.__exports = { state, api, FP_GROUPS, fpCreateCtx, fpModalCtx,' +
    ' openEdit, saveEdit, attachFpField, syncFpInput, renderFpEditorCtx,' +
    ' derivedFields, EDIT_BASIC_FIELDS, uaVersion, updateVersionWarning,' +
    ' updateResolutionWarning, updatePlatformWarning, platformMismatch, hostUACHPlatform, onBackdropClick, moveProfileBefore,' +
    ' moveProfileIntoGroup,' +
    ' composePxQuickLine, parsePxQuickLine, errText, relativeTime, countryName, geoText, savedGeoText,' +
    ' stop, profileRowHTML, launch, batchLaunch, createAndMaybeLaunch, refreshSettings, onKernelSelect, doFpInstall,' +
    ' filteredProfiles, resolvePassword, proxyDisplayURL, parseProxyURL, proxyLabel, proxyOptionLabel, syncPxType, addProxy, openPxEdit, savePxEdit, downloadKernelUrl, kernelUrlProgress, renderKernelSelect, syncXrayForm, xrayFormValues, xraySetForm, xrayModeChanged,' +
    ' cancelFpInstall, openFpInstall, checkFpStatus, onFpBanner, resolveConfirm, COUNTRY_OPTS, I18N: window.I18N, tf };\n';

  vm.createContext(sandbox);
  // The real table, loaded first exactly as index.html does.
  vm.runInContext(readFileSync(I18N_JS, 'utf8'), sandbox, { filename: 'i18n.js' });
  vm.runInContext(src, sandbox, { filename: 'app.js' });

  return {
    ...sandbox.__exports,
    getEl,
    calls,
    FakeEl,
    register: (id, el) => registry.set(id, el),
    // Drive a document-level listener the way the browser would.
    fireDocument: (type, ev) => { for (const cb of docListeners[type] || []) cb(ev); },
  };
}

export { FakeEl };
// Let async init microtasks settle before assertions.
export const tick = () => new Promise((r) => setImmediate(r));
