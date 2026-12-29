// Frontend logic tests — run with: node --test frontend/tests/
//
// These load the REAL app.js under a headless DOM stub and assert on the
// behaviour that the create-page/edit-modal schema merge put at risk: the edit
// draft round-trips without dropping fingerprint fields, cascades rewrite
// dependent fields, and the two shared-schema editor instances stay isolated.
import { test } from 'node:test';
// Non-strict assert on purpose: app.js runs in a separate vm realm, so its
// objects/arrays have a different [[Prototype]] than the test realm's. deepEqual
// compares structure without the realm-sensitive prototype check that
// deepStrictEqual enforces; strictEqual is still exact for primitive assertions.
import assert from 'node:assert';
import { readFileSync, readdirSync } from 'node:fs';
import vm from 'node:vm';
import { loadApp, FakeEl, tick } from './harness.mjs';

// A fully-populated profile, mirroring internal/model.Profile's JSON shape.
function sampleProfile() {
  return {
    id: 'p1', name: '档案A', userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.7778.215 Safari/537.36',
    platform: 'Win32', language: 'en-US', languages: ['en-US', 'en'],
    timezone: 'America/New_York', locale: 'en-US', screenW: 1920, screenH: 1080,
    hwConcurrency: 8, deviceMemory: 16,
    webglVendor: 'Google Inc. (Intel)', webglRenderer: 'ANGLE (Intel, Intel(R) UHD Graphics 630 Direct3D11 vs_5_0 ps_5_0, D3D11)',
    spoofingOff: [], proxy: '', userDataDir: '/data/p1', startUrl: 'https://example.com',
    browserVersion: '148', browserFullVersion: '148.0.7778.215', uachPlatform: 'Windows',
    platformVersion: '15.0.0', architecture: 'x86', bitness: '64', mobile: false,
    vendor: 'Google Inc.', maxTouchPoints: 0, pixelRatio: 1, colorDepth: 24,
    doNotTrack: '', pdfViewerEnabled: true, webrtcMode: 'proxy',
    tags: ['t1', 't2'], lastLaunched: 0, launchCount: 0, notes: '备注X', group: 'G',
  };
}

function fieldSpec(app, key) {
  return app.FP_GROUPS.flatMap((g) => g.fields).find((f) => f.key === key);
}

test('FP_GROUPS is a well-formed schema with unique keys', () => {
  const app = loadApp();
  assert.ok(Array.isArray(app.FP_GROUPS) && app.FP_GROUPS.length > 0);
  const seen = new Set();
  for (const group of app.FP_GROUPS) {
    assert.ok(group.title, 'group has a title');
    assert.ok(Array.isArray(group.fields) && group.fields.length > 0);
    for (const f of group.fields) {
      assert.ok(f.key, 'field has a key');
      assert.ok(f.label, `field ${f.key} has a label`);
      assert.ok(!seen.has(f.key), `duplicate field key ${f.key}`);
      seen.add(f.key);
      if ('derived' in f) assert.equal(typeof f.derived, 'boolean');
      // num/bool coercion markers only make sense on value-typed controls.
      if (f.num || f.bool) assert.equal(f.type, 'select', `${f.key}: num/bool only on select`);
    }
  }
});

test('the two editor instances are isolated (create=preview/fp_, modal=editDraft/fpm_)', () => {
  const app = loadApp();
  assert.equal(app.fpCreateCtx.prefix, 'fp_');
  assert.equal(app.fpModalCtx.prefix, 'fpm_');

  app.state.preview = { tag: 'preview' };
  app.state.editDraft = { tag: 'draft' };
  assert.equal(app.fpCreateCtx.target, app.state.preview);
  assert.equal(app.fpModalCtx.target, app.state.editDraft);

  // Device selection must not bleed between the two.
  app.fpCreateCtx.deviceId = 'dev-a';
  app.fpModalCtx.deviceId = 'dev-b';
  assert.equal(app.fpCreateCtx.deviceId, 'dev-a');
  assert.equal(app.fpModalCtx.deviceId, 'dev-b');
});

test('edit basics and fingerprint schema keys do not overlap', () => {
  const app = loadApp();
  const fpKeys = new Set(app.FP_GROUPS.flatMap((g) => g.fields.map((f) => f.key)));
  for (const k of app.EDIT_BASIC_FIELDS) {
    assert.ok(!fpKeys.has(k), `basic field ${k} must not also be a schema field`);
  }
});

test('openEdit loads a detached draft copy and fills the basic inputs', () => {
  const app = loadApp();
  const p = sampleProfile();
  app.state.profiles = [p];

  app.openEdit('p1');

  // Draft is a deep copy — editing it must not mutate the stored profile.
  assert.deepEqual(app.state.editDraft, p);
  assert.notEqual(app.state.editDraft, p);
  app.state.editDraft.name = 'mutated';
  assert.equal(p.name, '档案A', 'stored profile untouched by draft edits');

  assert.equal(app.getEl('f_name').value, '档案A');
  assert.equal(app.getEl('f_group').value, 'G');
  // tags/notes have no inputs any more, but they must still ride along in the
  // draft so saving cannot silently blank them.
  assert.deepEqual(app.state.editDraft.tags, ['t1', 't2']);
  assert.equal(app.state.editDraft.notes, '备注X');
});

// The proxy field became a <select>. A profile pointing at a proxy that is no
// longer in the pool must still be representable, or opening and saving the
// dialog would quietly clear it.
test('edit proxy picker keeps a proxy that is not in the pool', async () => {
  let captured = null;
  const app = loadApp({
    apiImpl: {
      GetProxies: () => [{ url: 'http://in-pool:8080', name: '池里的' }],
      UpdateProfile: (p) => { captured = p; },
    },
  });
  const p = sampleProfile();
  p.proxy = 'http://gone-from-pool:1080';
  app.state.profiles = [p];
  app.state.proxies = [{ url: 'http://in-pool:8080', name: '池里的' }];

  const sel = new app.FakeEl('f_proxy', 'SELECT');
  app.register('f_proxy', sel);
  app.openEdit('p1');

  assert.equal(sel.value, 'http://gone-from-pool:1080', 'the orphaned proxy stays selected');
  assert.match(sel.innerHTML, /in-pool:8080/, 'pool entries are offered');
  assert.match(sel.innerHTML, /gone-from-pool:1080/, 'the orphaned one is offered too');

  await app.saveEdit();
  assert.equal(captured.proxy, 'http://gone-from-pool:1080', 'and survives the save');
});

test('saveEdit sends a complete profile — no fingerprint field is dropped', async () => {
  let captured = null;
  const app = loadApp({ apiImpl: { UpdateProfile: (p) => { captured = p; } } });
  const p = sampleProfile();
  // A non-empty value, so "preserved" means something stronger than "still []".
  p.spoofingOff = ['canvas'];
  app.state.profiles = [p];
  app.openEdit('p1');

  // User renames in the modal; everything else stays.
  app.getEl('f_name').value = '改过的名字';

  await app.saveEdit();

  assert.ok(captured, 'UpdateProfile was called');
  assert.equal(captured.name, '改过的名字', 'basic edit applied');
  // The modal no longer shows tags/notes. Removing the inputs must not mean
  // wiping the values — they come through from the draft untouched.
  assert.deepEqual(captured.tags, ['t1', 't2'], 'tags survive a form without a tags input');
  assert.equal(captured.notes, '备注X', 'notes survive a form without a notes input');
  // The regression this guards: switching the modal from the old flat FIELDS
  // array to a draft copy must carry every fingerprint field through untouched.
  // spoofingOff is in the list on purpose: its input was removed from the
  // modal, so nothing in the form writes it — it must ride through on the
  // draft instead of being reset to empty.
  for (const k of ['webglVendor', 'webglRenderer', 'hwConcurrency', 'deviceMemory',
    'uachPlatform', 'platformVersion', 'architecture', 'bitness', 'webrtcMode',
    'pixelRatio', 'maxTouchPoints', 'timezone', 'languages', 'spoofingOff']) {
    assert.deepEqual(captured[k], p[k], `field ${k} preserved through save`);
  }
});

test('cascade: editing Chrome version rewrites the UA and derives the major', async () => {
  const app = loadApp();
  app.state.editDraft = {
    userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36',
    browserFullVersion: '148.0.7778.215', browserVersion: '148',
  };
  const uaEl = new FakeEl('fpm_userAgent');
  const verEl = new FakeEl('fpm_browserFullVersion');
  app.register('fpm_userAgent', uaEl);
  app.register('fpm_browserFullVersion', verEl);

  app.attachFpField(app.fpModalCtx, fieldSpec(app, 'browserFullVersion'));
  verEl.value = '160.0.1234.56';
  verEl.dispatch('input');
  await tick();

  assert.equal(app.state.editDraft.browserVersion, '160', 'major derived from full version');
  // Chrome's UA reduction: the UA takes the major and zeroes the rest. The
  // four-part version belongs to the client hints only, so a UA quoting it
  // would be a shape no real Chrome sends.
  assert.match(app.state.editDraft.userAgent, /Chrome\/160\.0\.0\.0/);
  assert.doesNotMatch(app.state.editDraft.userAgent, /160\.0\.1234\.56/, 'full version must not leak into the UA');
  assert.doesNotMatch(app.state.editDraft.userAgent, /148/, 'old version gone from UA');
  assert.match(uaEl.value, /Chrome\/160\.0\.0\.0/, 'UA input synced too');
  // The hints keep the precise version — only the UA is reduced.
  assert.equal(app.state.editDraft.browserFullVersion, '160.0.1234.56');
});

// Reported from the migrate dialog: press inside the box, drag out (selecting
// text in the password field), release over the backdrop — the dialog closed
// and the input was lost. A click's target is the common ancestor of press and
// release, so a drag ending on the backdrop reports the backdrop as its target.
test('a drag that starts inside a dialog does not dismiss it', () => {
  const app = loadApp();
  const backdrop = new FakeEl('migrateBackdrop');
  const field = new FakeEl('mig_pass');
  let closed = 0;
  const close = () => { closed++; };

  // Genuine outside click: pressed and released on the backdrop.
  app.fireDocument('mousedown', { target: backdrop });
  app.onBackdropClick({ target: backdrop, currentTarget: backdrop }, close);
  assert.equal(closed, 1, 'a real click on the backdrop should still close it');

  // The bug: press began on a field inside the dialog.
  app.fireDocument('mousedown', { target: field });
  app.onBackdropClick({ target: backdrop, currentTarget: backdrop }, close);
  assert.equal(closed, 1, 'a drag out of the dialog must not close it');

  // Clicks on the dialog body itself were never a dismissal and still are not.
  app.fireDocument('mousedown', { target: field });
  app.onBackdropClick({ target: field, currentTarget: backdrop }, close);
  assert.equal(closed, 1, 'clicking inside must not close it');
});

test('uaVersion reduces any version to <major>.0.0.0, matching the Go side', () => {
  const app = loadApp();
  assert.equal(app.uaVersion('148.0.7778.215'), '148.0.0.0');
  assert.equal(app.uaVersion('122.0.6261.128'), '122.0.0.0');
  assert.equal(app.uaVersion('150'), '150.0.0.0');
  assert.equal(app.uaVersion(''), '');
  assert.equal(app.uaVersion(null), '');
});

// The country shortcut has to go through the same DefaultsForLang the 主语言
// select uses, or the two controls could imply different timezones.
test('cascade: picking a country fills language, languages and timezone', async () => {
  const app = loadApp({
    apiImpl: {
      DefaultsForLang: (lang) => ({ locale: lang, languages: [lang, 'ja'], timezone: 'Asia/Tokyo' }),
    },
  });
  app.state.editDraft = { language: 'en-US', locale: 'en-US', languages: ['en-US', 'en'], timezone: 'America/New_York' };

  const country = new app.FakeEl('fpm___country', 'SELECT');
  const langEl = new app.FakeEl('fpm_language', 'SELECT');
  const tzEl = new app.FakeEl('fpm_timezone', 'SELECT');
  app.register('fpm___country', country);
  app.register('fpm_language', langEl);
  app.register('fpm_timezone', tzEl);

  app.attachFpField(app.fpModalCtx, fieldSpec(app, '__country'));
  country.value = 'ja-JP';
  country.dispatch('input');
  await tick();

  assert.equal(app.state.editDraft.language, 'ja-JP', 'primary language follows the country');
  assert.equal(app.state.editDraft.timezone, 'Asia/Tokyo', 'timezone follows the country');
  assert.deepEqual(app.state.editDraft.languages, ['ja-JP', 'ja']);
  assert.equal(langEl.value, 'ja-JP', 'the language select is synced too');
  assert.equal(tzEl.value, 'Asia/Tokyo', 'the timezone select is synced too');

  // The blank entry means "leave it alone", not "clear everything".
  country.value = '';
  country.dispatch('input');
  await tick();
  assert.equal(app.state.editDraft.language, 'ja-JP', 'the manual entry must not reset anything');
});

test('cascade type coercion: numeric select yields a number, boolean select a boolean', async () => {
  const app = loadApp();
  app.state.editDraft = { hwConcurrency: 8, mobile: false };

  const hw = new FakeEl('fpm_hwConcurrency', 'SELECT');
  app.register('fpm_hwConcurrency', hw);
  app.attachFpField(app.fpModalCtx, fieldSpec(app, 'hwConcurrency'));
  hw.value = '16';
  hw.dispatch('input');
  await tick();
  assert.strictEqual(app.state.editDraft.hwConcurrency, 16, 'stored as number, not "16"');

  // Every boolean field in the schema is currently derived, so none of them
  // renders as a control — but attachFpField's bool coercion still has to work
  // for the next one that isn't. Drive it with a synthetic spec rather than
  // tagging a derived field with a flag no code path would ever read.
  const mob = new FakeEl('fpm_mobile', 'SELECT');
  app.register('fpm_mobile', mob);
  app.attachFpField(app.fpModalCtx, { key: 'mobile', label: 'mobile', type: 'select', bool: true });
  mob.value = 'true';
  mob.dispatch('input');
  await tick();
  assert.strictEqual(app.state.editDraft.mobile, true, 'stored as boolean, not "true"');
});

test('derived fields render as a read-only block, not as form controls', () => {
  const app = loadApp();
  const host = new FakeEl('fpEditor');
  app.register('fpEditor', host);
  app.state.preview = sampleProfile();

  app.renderFpEditorCtx(app.fpCreateCtx);

  // No control is generated for a kernel-decided field — that was the wall of
  // padlocks. Editable fields still get theirs.
  assert.ok(!host.innerHTML.includes('id="fp_webglVendor"'), 'derived field must not be an input');
  assert.ok(!host.innerHTML.includes('id="fp_pixelRatio"'), 'derived field must not be an input');
  assert.ok(host.innerHTML.includes('id="fp_hwConcurrency"'), 'editable field still rendered');
  // deviceMemory stopped being derived once our own kernel learned to read
  // --fingerprint-device-memory; upstream still hard-codes 8 and the UI says so
  // via the capability hint rather than by locking the control.
  assert.ok(host.innerHTML.includes('id="fp_deviceMemory"'), 'deviceMemory is settable now');

  // ...but the field is still accounted for in the collapsed read-only block.
  assert.ok(host.innerHTML.includes('fp_derived'), 'derived block present');

  // Kernel- and host-decided fields name their SOURCE instead of echoing the
  // stored value. Measured against a live 148 kernel, the stored value is not
  // what the browser reports (a macOS profile stores architecture "x86" and the
  // browser says "arm"), so printing it would be a wrong prediction.
  assert.ok(!host.innerHTML.includes('Google Inc. (Intel)'),
    'stored WebGL value must not be presented as the expected one');
  assert.ok(host.innerHTML.includes('内核按种子决定'), 'kernel-decided source is labelled');
  assert.ok(host.innerHTML.includes('跟随本机'), 'host-decided source is labelled');

  // userAgent is the one derived field whose stored value IS what gets sent.
  assert.ok(host.innerHTML.includes('Chrome/'), 'UA still shown as a concrete value');

  // The old per-field lock note must be gone entirely.
  assert.ok(!host.innerHTML.includes('此处仅供查看'), 'per-field lock note removed');
});

// Every derived field has to declare where its value really comes from, so a
// newly-added one can't silently fall back to displaying a stored value that
// the browser will never report. userAgent is the sole exemption: after the UA
// reduction fix its stored value matches what is actually sent.
test('every derived field declares a value source', () => {
  const app = loadApp();
  const exempt = new Set(['userAgent']);
  for (const f of app.derivedFields()) {
    if (exempt.has(f.key)) continue;
    assert.ok(['kernel', 'host'].includes(f.src),
      `derived field ${f.key} must declare src: "kernel" or "host", got ${JSON.stringify(f.src)}`);
  }
});

// Derived fields never render as controls, so an options list on one is dead
// config — and the deviceMemory list was actively wrong (0.25–8, while a live
// kernel reports 8/16/32).
test('derived fields carry no dead select options', () => {
  const app = loadApp();
  for (const f of app.derivedFields()) {
    assert.ok(!f.options, `derived field ${f.key} should not carry options`);
  }
});

// Changing the language alone must NOT move locale / languages / timezone.
// Those three are a package deal filled by the country shortcut; rewriting the
// timezone because someone picked a language would silently destroy a
// deliberate combination (zh-CN on a Singapore proxy wants Asia/Singapore).
test('language change updates languages but leaves locale and timezone alone', async () => {
  const app = loadApp();
  app.state.editDraft = {
    language: 'en-US', locale: 'en-US',
    languages: ['en-US', 'en'], timezone: 'America/New_York',
  };
  const langEl = new FakeEl('fpm_language', 'SELECT');
  app.register('fpm_language', langEl);
  app.attachFpField(app.fpModalCtx, fieldSpec(app, 'language'));

  langEl.value = 'zh-CN';
  langEl.dispatch('input');
  await tick();

  assert.equal(app.state.editDraft.language, 'zh-CN', 'the language itself changes');
  // languages MUST follow: --accept-lang drives navigator.language while --lang
  // drives ICU's locale (what Intl reports). Letting them disagree ships a
  // self-contradiction that scanners score against.
  assert.deepEqual(app.state.editDraft.languages, ['zh-CN', 'zh'], 'languages followed');
  // Timezone and locale stay put — those belong to the country shortcut.
  assert.equal(app.state.editDraft.locale, 'en-US', 'locale untouched');
  assert.equal(app.state.editDraft.timezone, 'America/New_York', 'timezone untouched');
});

// The country select is a shortcut, not a mirror of the language. Rewriting it
// on every language pick made it jump around while the user was still editing.
test('language change does not move the country select', () => {
  const app = loadApp();
  app.state.editDraft = { language: 'en-US', locale: 'en-US', languages: ['en-US'], timezone: 'America/New_York' };
  const langEl = new FakeEl('fpm_language', 'SELECT');
  const cty = new FakeEl('fpm___country', 'SELECT');
  cty.value = 'ja-JP';
  app.register('fpm_language', langEl);
  app.register('fpm___country', cty);
  app.attachFpField(app.fpModalCtx, fieldSpec(app, 'language'));

  langEl.value = 'zh-CN';
  langEl.dispatch('input');

  assert.equal(cty.value, 'ja-JP', 'country select untouched by a language pick');
});

// The resolution preset writes screenW/H through a virtual key. "0x0" is the
// custom window mode (no --window-size, maximized first launch, size
// remembered by Chromium) and must round-trip as real zeros, not NaN.
test('resolution preset: custom writes 0x0, presets write concrete sizes', () => {
  const app = loadApp();
  app.state.editDraft = { screenW: 1920, screenH: 1080 };
  const sel = new FakeEl('fpm___resolution', 'SELECT');
  app.register('fpm___resolution', sel);
  app.attachFpField(app.fpModalCtx, fieldSpec(app, '__resolution'));

  sel.value = '0x0';
  sel.dispatch('input');
  assert.strictEqual(app.state.editDraft.screenW, 0);
  assert.strictEqual(app.state.editDraft.screenH, 0);

  sel.value = '2560x1440';
  sel.dispatch('input');
  assert.strictEqual(app.state.editDraft.screenW, 2560);
  assert.strictEqual(app.state.editDraft.screenH, 1440);
});

// screenW/H no longer exist as standalone inputs — the select is the only
// control, and it must not warn in custom mode (nothing is being overclaimed).
test('resolution schema: no width/height fields, warning clears in custom mode', () => {
  const app = loadApp();
  assert.ok(!fieldSpec(app, 'screenW'), 'screenW input removed from the schema');
  assert.ok(!fieldSpec(app, 'screenH'), 'screenH input removed from the schema');

  app.state.editDraft = { screenW: 0, screenH: 0 };
  const warn = new FakeEl('fpm___resolution_warn');
  warn.hidden = false; warn.textContent = 'stale';
  app.register('fpm___resolution_warn', warn);
  app.updateResolutionWarning(app.fpModalCtx);
  assert.strictEqual(warn.hidden, true, 'custom mode must not warn');
});

// Claiming another OS than the host's is warned about (editor and list), never
// blocked, and never rewritten on the stored profile.
test('platform differing from the host warns but is left alone', () => {
  const app = loadApp({ platform: 'Win32' });
  assert.strictEqual(app.hostUACHPlatform(), 'Windows');
  assert.strictEqual(app.platformMismatch({ uachPlatform: 'Windows' }), false);
  assert.strictEqual(app.platformMismatch({ uachPlatform: 'macOS' }), true);
  assert.strictEqual(app.platformMismatch({ uachPlatform: '' }), false, 'unknown claim: no warning');

  const warn = new FakeEl('fpm_uachPlatform_warn');
  app.register('fpm_uachPlatform_warn', warn);
  app.state.editDraft = { uachPlatform: 'macOS' };
  app.updatePlatformWarning(app.fpModalCtx);
  assert.strictEqual(warn.hidden, false);
  assert.match(warn.textContent, /Windows/);
  assert.strictEqual(app.state.editDraft.uachPlatform, 'macOS', 'the profile is not changed');
  app.state.editDraft = { uachPlatform: 'Windows' };
  app.updatePlatformWarning(app.fpModalCtx);
  assert.strictEqual(warn.hidden, true);

  const row = (p) => app.profileRowHTML({ id: 'x', name: 'n', userAgent: '', ...p });
  assert.match(row({ uachPlatform: 'Linux' }), /row-warn/);
  assert.doesNotMatch(row({ uachPlatform: 'Windows' }), /row-warn/);

  // Unknown host (navigator.platform empty): nothing to compare, no warning.
  const app2 = loadApp({ platform: '' });
  assert.strictEqual(app2.platformMismatch({ uachPlatform: 'macOS' }), false);
});

// Quick proxy edit: the one-line form must round-trip through compose/parse
// without losing any field, and its format must match the bulk import's
// address-first shorthand.
test('proxy quick-edit line composes and parses as inverses', () => {
  const app = loadApp();
  const cases = [
    { remark: '美国', typ: 'http', host: '1.2.3.4:1080', user: 'user', pass: 'pass' },
    { remark: '', typ: 'socks5', host: '1.2.3.4:1080', user: 'u', pass: 'p:with:colons' },
    { remark: '备注 x', typ: 'https', host: 'proxy.example.com:8080', user: '', pass: '' },
    { remark: '', typ: 'http', host: '10.0.0.1:3128', user: '', pass: '' },
  ];
  for (const f of cases) {
    const line = app.composePxQuickLine(f);
    assert.deepEqual(app.parsePxQuickLine(line), f, `round-trip failed for ${line}`);
  }
  // http omits the scheme — same as the bulk sample.
  assert.strictEqual(app.composePxQuickLine(cases[0]), '1.2.3.4:1080@user:pass {美国}');

  // The legacy URL order is still accepted on parse.
  assert.deepEqual(app.parsePxQuickLine('user:pass@1.2.3.4:1080'),
    { remark: '', typ: 'http', host: '1.2.3.4:1080', user: 'user', pass: 'pass' });

  // Garbage is rejected, not mis-split.
  assert.strictEqual(app.parsePxQuickLine('no-port-here'), null);
  assert.strictEqual(app.parsePxQuickLine('a:b@c:d'), null);
  assert.strictEqual(app.parsePxQuickLine(''), null);
});

// The resolution hint states a hard limitation of the upstream kernel that is
// simply false on a self-built one. Saying "screen.* cannot be spoofed" while
// it is being spoofed would send users looking for a bug that isn't there.
test('resolution hint and warning follow the kernel capabilities', () => {
  const app = loadApp();
  const spec = fieldSpec(app, '__resolution');
  assert.ok(!spec.hint, 'must not carry a static hint');
  assert.equal(spec.dynamicHint, 'resolution');

  const host = new FakeEl('fpEditor');
  app.register('fpEditor', host);
  app.state.preview = { screenW: 3840, screenH: 2160 };

  app.state.kernelCaps = { screenSpoofing: false, translate: false };
  app.renderFpEditorCtx(app.fpCreateCtx);
  assert.ok(host.innerHTML.includes('无法伪装'), 'stock kernel: states the limitation');

  app.state.kernelCaps = { screenSpoofing: true, translate: true };
  app.renderFpEditorCtx(app.fpCreateCtx);
  assert.ok(!host.innerHTML.includes('无法伪装'), 'patched kernel: limitation text gone');
  assert.ok(host.innerHTML.includes(app.I18N.t('h.resOn')), 'patched kernel: says what it really does');

  // The over-claim warning is only a conflict when screen.* is NOT spoofed.
  const warn = new FakeEl('fp___resolution_warn');
  app.register('fp___resolution_warn', warn);
  app.state.kernelCaps = { screenSpoofing: true, translate: false };
  app.updateResolutionWarning(app.fpCreateCtx);
  assert.strictEqual(warn.hidden, true, 'no warning when the kernel spoofs screen.*');
});

// Drag-to-reorder: moveProfileBefore rewrites the flat order and sends the
// FULL id list to the backend — Reorder assigns SortOrder by index, so a
// partial list would scramble everyone else.
test('moveProfileBefore reorders the list and persists the full order', async () => {
  const app = loadApp();
  await tick(); // let the module-bottom refresh() settle before seeding state
  app.state.profiles = [
    { id: 'a', name: 'A' }, { id: 'b', name: 'B' }, { id: 'c', name: 'C' },
  ];

  // Drag c above b → a, c, b
  app.moveProfileBefore('c', 'b', true);
  await tick();
  assert.deepEqual(app.state.profiles.map((p) => p.id), ['a', 'c', 'b']);
  assert.deepEqual(app.calls.ReorderProfiles.at(-1)[0], ['a', 'c', 'b']);

  // Drag a below b (before=false) → c, b, a
  app.moveProfileBefore('a', 'b', false);
  await tick();
  assert.deepEqual(app.state.profiles.map((p) => p.id), ['c', 'b', 'a']);
  assert.deepEqual(app.calls.ReorderProfiles.at(-1)[0], ['c', 'b', 'a']);

  // Unknown target: order untouched, nothing persisted.
  const callsBefore = app.calls.ReorderProfiles.length;
  app.moveProfileBefore('c', 'nope', true);
  await tick();
  assert.deepEqual(app.state.profiles.map((p) => p.id), ['c', 'b', 'a']);
  assert.equal(app.calls.ReorderProfiles.length, callsBefore);
});

// Dropping into another group's section re-tags the profile. The order write
// alone would not stick: render() partitions by group, so the row would snap
// back to its old section on the next paint.
test('a cross-group drop moves the profile into the target group', async () => {
  const app = loadApp();
  await tick();
  app.state.profiles = [
    { id: 'a', name: 'A', group: '' },
    { id: 'b', name: 'B', group: 'work' },
    { id: 'c', name: 'C', group: 'work' },
  ];

  // Drop the ungrouped A above C (a 「work」 row) → A joins 「work」.
  app.moveProfileBefore('a', 'c', true);
  await tick();
  assert.equal(app.state.profiles.find(p => p.id === 'a').group, 'work');
  assert.deepEqual(app.state.profiles.map(p => p.id), ['b', 'a', 'c']);
  assert.equal(app.calls.UpdateProfile.at(-1)[0].id, 'a', 'the group change is persisted');
  assert.deepEqual(app.calls.ReorderProfiles.at(-1)[0], ['b', 'a', 'c']);

  // Same-group drop stays a pure reorder — no profile write.
  const writes = app.calls.UpdateProfile.length;
  app.moveProfileBefore('c', 'b', true);
  await tick();
  assert.equal(app.calls.UpdateProfile.length, writes);
});

// Dropping on a header (or the ungroup strip) has no row to anchor against, so
// it appends to the end of that section.
test('dropping on a group header appends to that group; the strip ungroups', async () => {
  const app = loadApp();
  await tick();
  app.state.profiles = [
    { id: 'a', name: 'A', group: '' },
    { id: 'b', name: 'B', group: 'work' },
    { id: 'c', name: 'C', group: 'work' },
  ];

  app.moveProfileIntoGroup('a', 'work');
  await tick();
  assert.equal(app.state.profiles.find(p => p.id === 'a').group, 'work');
  assert.deepEqual(app.state.profiles.map(p => p.id), ['b', 'c', 'a'], 'lands last in the section');
  assert.ok(!app.state.collapsedGroups.has('work'), 'the target group is never left collapsed');

  // The empty group name is the ungroup strip.
  app.moveProfileIntoGroup('b', '');
  await tick();
  assert.equal(app.state.profiles.find(p => p.id === 'b').group, '');
  assert.deepEqual(app.state.profiles.map(p => p.id), ['b', 'c', 'a']);

  // Dropping onto the group it already belongs to writes nothing.
  const writes = app.calls.UpdateProfile.length;
  const orders = app.calls.ReorderProfiles.length;
  app.moveProfileIntoGroup('c', 'work');
  await tick();
  assert.equal(app.calls.UpdateProfile.length, writes);
  assert.equal(app.calls.ReorderProfiles.length, orders);
});

// Resolution / CPU cores / memory describe one thing — what machine this claims
// to be — so they share a row instead of flowing through the two-column grid.
test('sizing fields share one equal-width row', () => {
  const app = loadApp();
  const host = new FakeEl('fpEditor');
  app.register('fpEditor', host);
  app.state.preview = sampleProfile();
  app.renderFpEditorCtx(app.fpCreateCtx);

  const html = host.innerHTML;
  assert.ok(html.includes('class="form-row" style="--cols:3"'),
    'the three sizing fields render inside one 3-column strip');

  const rowAt = html.indexOf('class="form-row"');
  const at = id => html.indexOf(`id="${id}"`);
  const res = at('fp___resolution'), cpu = at('fp_hwConcurrency'), mem = at('fp_deviceMemory');
  assert.ok(res > rowAt && cpu > res && mem > cpu,
    'resolution, cores and memory follow the row opening in that order');

  // Nothing else may slip between them, or they would not be one visual row.
  const between = html.slice(res, mem);
  const strays = app.FP_GROUPS.flatMap(g => g.fields)
    .filter(f => !f.derived && !['__resolution', 'hwConcurrency', 'deviceMemory'].includes(f.key))
    .filter(f => between.includes(`id="fp_${f.key}"`));
  assert.deepEqual(strays.map(f => f.key), [], 'no unrelated field inside the row');
});

// The schema drives both editors, so the grouping must not be create-page only.
test('the edit modal groups the sizing fields the same way', () => {
  const app = loadApp();
  const host = new FakeEl('fpModalEditor');
  app.register('fpModalEditor', host);
  app.state.editDraft = sampleProfile();
  app.renderFpEditorCtx(app.fpModalCtx);

  assert.ok(host.innerHTML.includes('class="form-row" style="--cols:3"'),
    'modal uses the same shared row');
  assert.ok(host.innerHTML.includes('id="fpm_deviceMemory"'), 'modal renders memory');
});

// ---------- translations ----------
const dist = (f) => readFileSync(new URL('../dist/' + f, import.meta.url), 'utf8');
const HAN = /[\u3040-\u30ff\u4e00-\u9fff\uac00-\ud7af]/;

function tables() {
  const ctx = { window: {}, navigator: { language: 'en' }, localStorage: { getItem: () => null },
    document: { addEventListener() {} } };
  vm.createContext(ctx);
  vm.runInContext(dist('i18n.js') + '\n;globalThis.__d = I18N_DATA;', ctx);
  return ctx.__d;
}

test('every language has the same keys and the same placeholders', () => {
  const data = tables();
  const base = data['zh-CN'];
  const slots = (s) => [...new Set(s.match(/\{\d\}/g) || [])].sort().join();
  assert.equal(Object.keys(data).length, 11);
  for (const [lang, table] of Object.entries(data)) {
    assert.deepEqual(Object.keys(table).sort(), Object.keys(base).sort(), lang);
    for (const k of Object.keys(base)) {
      assert.ok(table[k], `${lang}.${k} is empty`);
      assert.equal(slots(table[k]), slots(base[k]), `${lang}.${k} placeholders`);
      if (!/^(zh|ja)/.test(lang)) assert.ok(!/[\u4e00-\u9fff]/.test(table[k]), `${lang}.${k} is still Chinese`);
    }
  }
});

test('every key the UI asks for exists', () => {
  const base = tables().en;
  const used = new Set();
  for (const m of dist('index.html').matchAll(/data-i18n="([^"]+)"/g)) used.add(m[1]);
  for (const m of dist('app.js').matchAll(/\b(?:t|tf|toastFail)\("([^"]+)"/g)) if (!/[.]$/.test(m[1])) used.add(m[1]);
  const app = loadApp();
  for (const g of app.FP_GROUPS) {
    used.add(g.title);
    for (const f of g.fields) for (const v of [f.label, f.hint]) if (/^[a-z]+\.[A-Za-z]+$/.test(v || '') && !v.startsWith('navigator.')) used.add(v);
  }
  assert.deepEqual([...used].filter((k) => !(k in base)), []);
});

test('no text is hard-coded outside the translation table', () => {
  const html = dist('index.html').replace(/<!--[\s\S]*?-->/g, '')
    .replace(/<select[^>]*id="langSelect"[\s\S]*?<\/select>/, ''); // languages name themselves
  assert.deepEqual(html.split('\n').filter((l) => HAN.test(l)), []);
  const js = dist('app.js').replace(/^\s*\/\/.*$/gm, '').replace(/\s\/\/ .*$/gm, '').replace(/\/\*[\s\S]*?\*\//g, '');
  assert.deepEqual(js.split('\n').filter((l) => HAN.test(l)), []);
});

// Go names the problem, the table words it. Both halves must agree.
test('every error code the backend can return is translated', () => {
  const root = new URL('../../', import.meta.url);
  const files = ['', 'internal/settings/', 'internal/browser/', 'internal/profile/', 'internal/proxypool/', 'internal/migrate/']
    .flatMap((d) => readdirSync(new URL(d || '.', root)).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go')).map((f) => d + f));
  const names = new Set(files.flatMap((f) =>
    [...readFileSync(new URL(f, root), 'utf8').matchAll(/uierr\.New\("(\w+)"/g)].map((m) => m[1])));
  assert.ok(names.size > 10, 'found the codes');
  const app = loadApp({ lang: 'en' });
  for (const n of names) assert.ok(!/^err\./.test(app.errText(`err.${n}|A|B`)), `err.${n} has no text`);
  assert.ok(app.errText('err.profileRunning|Shop A').includes('Shop A'));
  assert.equal(app.errText(new Error('dial tcp: refused')), 'dial tcp: refused');
});

test('the country list and relative times follow the UI language', () => {
  const en = loadApp({ lang: 'en' });
  assert.equal(en.countryName('ja-JP'), 'Japan');
  assert.equal(loadApp({ lang: 'de' }).countryName('de-DE'), 'Deutschland');
  assert.match(en.relativeTime(Math.floor(Date.now() / 1000) - 7200), /2 hr/);
});

// Without a kernel the launch is replaced by the install prompt. Nothing
// started, so nothing may say that it did.
test('a launch that only opened the install prompt is not reported as started', async () => {
  const app = loadApp({ apiImpl: { FPBrowserStatus: () => ({ installed: false }) } });
  await app.launch('p1');
  app.state.selected = new Set(['p1']);
  await app.batchLaunch();
  assert.ok(!app.calls.Launch, 'the backend was never asked to launch');
  assert.deepEqual(app.getEl('toasts').children.map((x) => x.textContent), [], 'nothing claimed');
});

test('a window shows that it is stopping until the backend is done', async () => {
  let finish;
  const app = loadApp({ apiImpl: {
    GetProfiles: () => [sampleProfile()], GetRunningStatus: () => ({ p1: true }),
    StopProfile: () => new Promise((r) => { finish = r; }),
  } });
  await tick();
  const stopping = app.stop('p1');
  const row = app.profileRowHTML(app.state.profiles[0]);
  assert.ok(row.includes(app.I18N.t('status.stopping')) && row.includes('disabled'), 'says so, and Stop cannot be pressed twice');
  await tick();
  finish();
  await stopping;
  assert.equal(app.state.stopping.size, 0);
});

test('Android is not offered, but a profile that has it opens and saves unchanged', async () => {
  const old = { ...sampleProfile(), uachPlatform: 'Android', platform: 'Linux armv8l', platformVersion: '14.0.0', mobile: true };
  const app = loadApp({ apiImpl: { GetProfiles: () => [old], ListDevices: () => [{ id: 'px', name: 'Pixel 8', osFamily: 'android' }] } });
  await tick();
  const host = new FakeEl('fpEditor');
  app.register('fpEditor', host);
  app.state.preview = sampleProfile();
  app.renderFpEditorCtx(app.fpCreateCtx);
  assert.ok(!host.innerHTML.includes('Android'), 'a new profile cannot pick it');

  const modal = new FakeEl('fpModalEditor');
  app.register('fpModalEditor', modal);
  app.openEdit('p1');
  assert.ok(modal.innerHTML.includes('<option selected>Android</option>'), 'shown as it is');
  app.getEl('f_name').value = 'renamed';
  await app.saveEdit();
  const sent = Object.values(app.calls).flat(2).find((x) => x && x.name === 'renamed');
  for (const k of ['uachPlatform', 'platform', 'platformVersion', 'mobile']) assert.equal(sent[k], old[k], k);
});

// ---------- kernel picker ----------
function kernelApp(extra = {}) {
  const kernels = [
    { kind: 'official', version: '150.0.0.1', size: 193743241, tested: true, recommended: true, present: false },
    { kind: 'official', version: '148.0.0.1', size: 189767686, tested: true, present: true },
    { kind: 'official', version: '147.0.0.1', size: 0, tested: false, present: true, selected: true },
    { kind: 'custom', path: 'own', version: '151.0.0.1', present: true },
  ];
  const app = loadApp({ apiImpl: { GetKernelChoices: () => kernels, KernelConflicts: () => [], ...extra } });
  const pick = async (key) => { app.getEl('set_kernel').value = key; await app.onKernelSelect(); await tick(); };
  return { app, kernels, pick };
}

test('the kernel list shows version, size and state', async () => {
  const { app } = kernelApp();
  await app.refreshSettings();
  const rows = [...app.getEl('set_kernel').innerHTML.matchAll(/>([^<]+)<\/option>/g)].map((m) => m[1]);
  const t = (k) => app.I18N.t(k);
  assert.deepEqual(rows.slice(0, 4), [
    `${t('kern.official')} 150.0.0.1 · 194 MB · ${t('kern.recommended')} · ${t('kern.notDownloaded')}`,
    `${t('kern.official')} 148.0.0.1 · 190 MB · ${t('kern.downloaded')}`,
    `${t('kern.official')} 147.0.0.1 · ${t('kern.untested')} · ${t('kern.inUse')}`,
    `${t('kern.custom')} 151.0.0.1`,
  ]);
});

test('a downloaded kernel is switched to, a missing one is offered first', async () => {
  const { app, pick } = kernelApp();
  await app.refreshSettings();
  await pick('v:148.0.0.1');
  assert.deepEqual(app.calls.SelectKernel, [['148.0.0.1']]);
  await pick('p:own');
  assert.deepEqual(app.calls.SetKernelPath, [['own']]);

  await pick('v:150.0.0.1');
  assert.ok(app.getEl('fpInstallBackdrop').classList.contains('open'), 'asks before downloading');
  assert.ok(app.getEl('fpInstallDesc').textContent.includes('150.0.0.1'));
  assert.ok(!app.calls.InstallKernel, 'nothing is downloaded yet');
  await app.doFpInstall();
  assert.deepEqual(app.calls.InstallKernel, [['150.0.0.1']]);
  assert.ok(!app.getEl('fpInstallBackdrop').classList.contains('open'));
  assert.equal(app.calls.SelectKernel.length, 1, 'the backend switches after a download');
});

test('a cancelled or failed download says so and can be retried', async () => {
  let fail;
  const { app, pick } = kernelApp({ InstallKernel: () => new Promise((_, r) => { fail = r; }) });
  await app.refreshSettings();
  const toasts = () => app.getEl('toasts').children.map((x) => x.textContent);

  await pick('v:150.0.0.1');
  let done = app.doFpInstall();
  app.cancelFpInstall();
  assert.equal(app.calls.CancelKernelInstall.length, 1);
  assert.ok(app.getEl('fpInstallBackdrop').classList.contains('open'), 'stays until the backend stopped');
  fail('err.kernelCancelled');
  await done;
  assert.ok(!app.getEl('fpInstallBackdrop').classList.contains('open'));
  assert.equal(toasts().pop(), app.I18N.t('err.kernelCancelled'));

  await pick('v:150.0.0.1');
  done = app.doFpInstall();
  fail('err.kernelHash');
  await done;
  assert.ok(toasts().pop().includes(app.I18N.t('err.kernelHash')));
  assert.ok(app.getEl('fpInstallBackdrop').classList.contains('open'), 'left open to retry');
  assert.equal(app.getEl('fpInstallGo').disabled, false);
});

// With nothing installed the banner offers the recommended version, unless the
// user had picked another one whose files are gone.
test('the banner offers the right version', async () => {
  const { app, kernels } = kernelApp();
  app.api.fpStatus = async () => ({ installed: false });
  kernels[2].present = false;
  await app.launch('p1');
  assert.ok(app.getEl('fpInstallDesc').textContent.includes('150.0.0.1'));
  kernels[1].present = false; kernels[1].selected = true; kernels[2].selected = false;
  await app.launch('p1');
  assert.ok(app.getEl('fpInstallDesc').textContent.includes('148.0.0.1'));
});

// Chromium cannot open data a newer build has written, so say which windows
// that concerns before switching, not when one of them fails to start.
test('switching to an older kernel names the windows it cannot open', async () => {
  const names = Array.from({ length: 12 }, (_, i) => 'Shop ' + i);
  const { app, pick, kernels } = kernelApp({ KernelConflicts: () => names });
  await app.refreshSettings();
  await app.openFpInstall(kernels[0]);
  assert.ok(app.getEl('fpInstallNote').textContent.includes('Shop 0'), 'before a download too');

  const picking = pick('v:148.0.0.1');
  await tick();
  const msg = app.getEl('confirm_msg').textContent;
  assert.ok(msg.includes('12') && msg.includes('Shop 9') && !msg.includes('Shop 10'), msg);
  app.resolveConfirm(false);
  await picking;
  assert.ok(!app.calls.SelectKernel, 'declined: nothing changes');

  const again = pick('v:148.0.0.1');
  await tick();
  app.resolveConfirm(true);
  await again;
  assert.deepEqual(app.calls.SelectKernel, [['148.0.0.1']]);
});

// Existing users keep a kernel that freezes pages until they choose to leave it.
test('a kernel known to freeze pages is warned about, not replaced', async () => {
  let status = { installed: true, version: '150.0.0.1', mayFreeze: true, recommended: '148.0.0.1' };
  const { app, kernels } = kernelApp({ FPBrowserStatus: () => status });
  await app.checkFpStatus();
  const text = app.getEl('fpBannerText').textContent;
  assert.ok(text.includes('150.0.0.1') && text.includes('148.0.0.1'), text);
  assert.equal(app.getEl('fpBanner').style.display, 'flex');
  app.onFpBanner();
  assert.equal(app.state.page, 'settings');
  kernels[2].mayFreeze = true;
  await app.refreshSettings();
  assert.ok(app.getEl('set_kernel').innerHTML.includes(app.I18N.t('kern.mayFreeze')));
  assert.ok(!app.calls.SelectKernel && !app.calls.InstallKernel, 'nothing is changed for the user');

  status = { installed: true, version: '148.0.0.1', mayFreeze: false };
  await app.checkFpStatus();
  assert.equal(app.getEl('fpBanner').style.display, 'none');
});

test('a proxy location shows a country name, and old saved names still show', () => {
  const app = loadApp();
  assert.equal(app.geoText('US', 'Denver'), app.countryName('en-US') + ' / Denver');
  assert.equal(app.geoText('US', ''), app.countryName('en-US'));
  assert.equal(app.geoText('', ''), '');
  assert.equal(app.savedGeoText('US / Denver'), app.countryName('en-US') + ' / Denver');
  assert.equal(app.savedGeoText('United States / Denver'), 'United States / Denver');
  assert.equal(app.savedGeoText(undefined), '');
});

// ---------- launch password and hidden windows ----------
test('search matches names only, and a hidden window needs its whole name', () => {
  const app = loadApp();
  app.state.profiles = [
    { id: 'a', name: 'Shop A', proxy: 'http://secret-proxy:1', tags: ['vip'] },
    { id: 'b', name: 'Shop B', hidden: true },
  ];
  const ids = (q) => { app.getEl('search').value = q; return app.filteredProfiles().map((p) => p.id).join(','); };
  assert.equal(ids(''), 'a', 'a hidden window is not listed');
  assert.equal(ids('shop'), 'a', 'nor does part of its name bring it up');
  assert.equal(ids(' SHOP b '), 'b', 'its full name does, whatever the case');
  assert.equal(ids('secret-proxy'), '', 'proxies are no longer searched');
  assert.equal(ids('vip'), '', 'nor are tags');
});

test('a window with a launch password asks for it before starting', async () => {
  const list = [{ id: 'p1', name: 'Locked', lockHash: 'h' }, { id: 'p2', name: 'Open' }];
  const app = loadApp({ apiImpl: { GetProfiles: () => list } });
  await tick();
  app.state.profiles = list;

  let run = app.launch('p1');
  await tick();
  app.getEl('askpass_input').value = 'pw';
  app.resolvePassword(true);
  await run;
  assert.deepEqual(app.calls.LaunchProfileUnlocked.pop(), ['p1', 'pw']);
  assert.ok(!(app.calls.LaunchProfile || []).length, 'the plain launch is not used for it');

  run = app.launch('p1');
  await tick();
  app.resolvePassword(false);
  await run;
  assert.equal(app.calls.LaunchProfileUnlocked.length, 0, 'cancelling starts nothing');

  await app.launch('p2');
  assert.deepEqual(app.calls.LaunchProfile.pop(), ['p2'], 'a window without one starts directly');
});

test('saving an edit changes the launch password only through its own call', async () => {
  const p = sampleProfile();
  const app = loadApp({ apiImpl: { GetProfiles: () => [p] } });
  await tick();
  app.state.profiles = [p];

  // Untouched fields: no password call at all.
  app.openEdit('p1');
  await app.saveEdit();
  assert.ok(!(app.calls.SetProfilePassword || []).length);

  // Setting one on a window that has none needs no current password.
  app.openEdit('p1');
  app.state.editLock.on = true;
  app.state.editLock.pass = 'new';
  app.state.editDraft.hidden = true;
  await app.saveEdit();
  assert.deepEqual(app.calls.SetProfilePassword.pop(), ['p1', '', 'new']);
  assert.equal(app.calls.UpdateProfile.pop()[0].hidden, true, 'hidden is saved with the rest');

  // Removing an existing one asks for the current password first.
  p.lockHash = 'h';
  app.openEdit('p1');
  assert.equal(app.state.editLock.on, true, 'the box starts ticked when one is set');
  app.state.editLock.on = false;
  const run = app.saveEdit();
  await tick();
  app.getEl('askpass_input').value = 'old';
  app.resolvePassword(true);
  await run;
  assert.deepEqual(app.calls.SetProfilePassword.pop(), ['p1', 'old', '']);

  // Ticked with nothing typed on a window that has none: nothing is saved.
  delete p.lockHash;
  let n0 = app.calls.UpdateProfile.length;
  app.openEdit('p1');
  app.state.editLock.on = true;
  await app.saveEdit();
  assert.equal(app.calls.UpdateProfile.length, n0);
  p.lockHash = 'h';

  // Cancelling that prompt saves nothing.
  const before = app.calls.UpdateProfile.length;
  app.openEdit('p1');
  app.state.editLock.pass = 'x';
  const run2 = app.saveEdit();
  await tick();
  app.resolvePassword(false);
  await run2;
  assert.equal(app.calls.UpdateProfile.length, before);
});

// ---------- Xray nodes ----------
const NODE_ID = '0b1c2d3e-aaaa-4bbb-8ccc-123456789abc';
const VLESS = `vless://${NODE_ID}@hk.example.com:443?security=reality&pbk=PUBKEY&sid=ab#%E9%A6%99%E6%B8%AF`;
const VMESS = 'vmess://' + Buffer.from(JSON.stringify({ add: '9.9.9.9', port: '8443', id: NODE_ID, net: 'ws', ps: '节点' })).toString('base64');
const SS = 'ss://' + Buffer.from('aes-256-gcm:SsPass99@[2001:db8::1]:8388').toString('base64') + '#x';

test('a node is listed by protocol and server, never by its link', () => {
  const app = loadApp();
  assert.equal(app.proxyDisplayURL(VLESS), 'vless://hk.example.com:443');
  assert.equal(app.proxyDisplayURL(VMESS), 'vmess://9.9.9.9:8443');
  assert.equal(app.proxyDisplayURL(SS), 'ss://[2001:db8::1]:8388');
  assert.equal(app.proxyDisplayURL('trojan://TrPass99@jp.example.com:443?sni=a#n'), 'trojan://jp.example.com:443');
  for (const link of [VLESS, VMESS, SS]) {
    const shown = app.proxyDisplayURL(link) + app.proxyOptionLabel({ url: link, name: 'r' }) + app.proxyLabel(link);
    for (const secret of [NODE_ID, 'PUBKEY', 'SsPass99', VMESS.slice(8)]) assert.ok(!shown.includes(secret), `${secret} shown in ${shown}`);
  }
  assert.equal(app.proxyOptionLabel({ url: VLESS, name: '香港' }), '香港 - hk.example.com:443');
  assert.equal(app.proxyOptionLabel({ url: SS, name: '' }), '[2001:db8::1]:8388');
  // A link this side cannot read still must not be echoed.
  assert.equal(app.proxyDisplayURL('vmess://%%%'), 'vmess://…');
  // Ordinary proxies do not take the node path.
  assert.equal(app.parseProxyURL('socks5://1.2.3.4:1080').type !== 'xray', true);
});

test('quick-edit line round-trips a node', () => {
  const app = loadApp();
  const f = app.parsePxQuickLine(`${VLESS} {备注}`);
  assert.deepEqual(f, { remark: '备注', typ: 'xray', host: VLESS, user: '', pass: '' });
  assert.equal(app.composePxQuickLine(f), `${VLESS} {备注}`);
  assert.equal(app.parsePxQuickLine(VMESS).typ, 'xray');
});

test('choosing xray swaps the address fields for the node form', async () => {
  const app = loadApp();
  await tick();
  app.getEl('px_type').value = 'xray';
  app.syncPxType('px');
  for (const id of ['px_hostWrap', 'px_userWrap', 'px_passWrap']) assert.equal(app.getEl(id).style.display, 'none', id);
  assert.equal(app.getEl('px_xray').style.display, '');
  app.getEl('px_type').value = 'socks5';
  app.syncPxType('px');
  assert.equal(app.getEl('px_userWrap').style.display, '');
  assert.equal(app.getEl('px_xray').style.display, 'none');
});

test('the node form shows only what the protocol, transport and security use', async () => {
  const app = loadApp();
  await tick();
  const shown = (name) => app.getEl(`px_x${name}Wrap`).style.display !== 'none';
  const set = (o) => { for (const [k, v] of Object.entries(o)) app.getEl('px_x' + k).value = v; app.syncXrayForm('px'); };

  set({ mode: 'manual', protocol: 'vless', network: 'tcp', security: 'none' });
  assert.deepEqual(['flow', 'method', 'host', 'path', 'sni', 'pbk'].map(shown), [true, false, false, false, false, false]);
  assert.equal(app.getEl('px_xidLabel').textContent, 'UUID');

  set({ network: 'ws', security: 'tls' });
  assert.deepEqual(['host', 'path', 'sni', 'fp', 'alpn', 'pbk'].map(shown), [true, true, true, true, true, false]);

  set({ network: 'grpc', security: 'reality' });
  assert.deepEqual(['host', 'path', 'alpn', 'pbk', 'sid', 'spx'].map(shown), [false, true, false, true, true, true]);
  assert.equal(app.getEl('px_xpathLabel').textContent, 'serviceName');
  assert.deepEqual(['encryption', 'pqv'].map(shown), [true, true], 'VLESS encryption and the REALITY post-quantum key');

  set({ protocol: 'ss' });
  assert.deepEqual(['method', 'flow', 'network', 'security', 'path', 'sni', 'pbk'].map(shown), [true, false, false, false, false, false, false]);
  assert.equal(app.getEl('px_xidLabel').textContent, app.I18N.t('proxy.field.pass'));
  assert.equal(app.getEl('px_xmethod').value, 'aes-256-gcm', 'a cipher is preselected');

  set({ protocol: 'vmess' });
  assert.equal(app.getEl('px_xmethod').value, 'auto', 'and replaced when the protocol changes');

  set({ mode: 'link' });
  assert.equal(app.getEl('px_xmanual').style.display, 'none');
  assert.equal(shown('link'), true);
});

test('a node filled in by hand is saved as the link the backend builds', async () => {
  const app = loadApp({ apiImpl: { XrayLink: () => VLESS } });
  await tick();
  app.getEl('px_type').value = 'xray';
  app.getEl('px_name').value = '我的节点';
  for (const [k, v] of Object.entries({ mode: 'manual', protocol: 'vless', address: ' hk.example.com ', port: '443', id: NODE_ID,
    network: 'ws', path: '/w', security: 'tls', sni: 's.example.com', encryption: 'mlkem768x25519plus.x', pqv: 'VK' })) app.getEl('px_x' + k).value = v;
  await app.addProxy();
  const sent = app.calls.XrayLink.pop()[0];
  assert.equal(sent.encryption + '|' + sent.mldsa65Verify, 'mlkem768x25519plus.x|VK');
  assert.equal(sent.address, 'hk.example.com');
  assert.strictEqual(sent.port, 443, 'the port travels as a number');
  assert.equal(sent.name, '我的节点');
  assert.equal(sent.network + sent.path + sent.security + sent.sni, 'ws/wtlss.example.com');
  assert.deepEqual(app.calls.AddProxyParts.pop().slice(0, 3), ['我的节点', 'xray', VLESS]);
  assert.equal(app.getEl('px_xaddress').value, '', 'the form is cleared after adding');

  // In link mode the pasted link goes as it is.
  app.getEl('px_type').value = 'xray';
  app.getEl('px_xmode').value = 'link';
  app.getEl('px_xlink').value = ` ${VMESS} `;
  await app.addProxy();
  assert.deepEqual(app.calls.AddProxyParts.pop().slice(1, 3), ['xray', VMESS]);
  assert.equal(app.calls.XrayLink.length, 0);

  // A link pasted into the address field with another type selected is still a node.
  app.getEl('px_type').value = 'http';
  app.getEl('px_host').value = VLESS;
  await app.addProxy();
  assert.deepEqual(app.calls.AddProxyParts.pop().slice(1, 3), ['xray', VLESS]);
});

test('editing a node opens it in the form and keeps what the form has no input for', async () => {
  const fields = { protocol: 'vless', name: '香港', address: 'hk.example.com', port: 443, id: NODE_ID, flow: 'xtls-rprx-vision',
    network: 'tcp', security: 'reality', sni: 's.example.com', fingerprint: 'qq', publicKey: 'PUBKEY', shortId: 'ab', extra: { pcs: 'abcd' } };
  const app = loadApp({ apiImpl: { XrayFields: () => fields, XrayLink: () => VLESS, UpdateProxyParts: () => ({}) } });
  await tick();
  app.state.proxies = [{ id: 'x1', name: '香港', type: 'xray', url: VLESS }];
  app.openPxEdit('x1');
  assert.equal(app.getEl('pxe_xlink').value, VLESS, 'the link is there at once');
  await tick();
  assert.equal(app.getEl('pxe_xmode').value, 'manual');
  assert.equal(app.getEl('pxe_xaddress').value, 'hk.example.com');
  assert.equal(app.getEl('pxe_xport').value, '443');
  assert.equal(app.getEl('pxe_xpbk').value, 'PUBKEY');
  assert.equal(app.getEl('pxe_xfp').value, 'qq', 'a value the list does not offer is kept');
  assert.equal(app.getEl('pxe_xray').style.display, '');

  app.getEl('pxe_xaddress').value = 'jp.example.com';
  await app.savePxEdit();
  const sent = app.calls.XrayLink.pop()[0];
  assert.equal(sent.address, 'jp.example.com');
  assert.deepEqual(sent.extra, { pcs: 'abcd' }, 'parameters without an input ride along');
  assert.deepEqual(app.calls.UpdateProxyParts.pop().slice(0, 4), ['x1', '香港', 'xray', VLESS]);
});

test('a link the backend cannot read stays editable as a link', async () => {
  const app = loadApp({ apiImpl: { XrayFields: () => { throw new Error('err.xrayLink'); }, UpdateProxyParts: () => ({}) } });
  await tick();
  app.state.proxies = [{ id: 'x1', name: 'n', type: 'xray', url: VMESS }];
  app.openPxEdit('x1');
  await tick();
  assert.equal(app.getEl('pxe_xmode').value, 'link');
  await app.savePxEdit();
  assert.equal(app.calls.UpdateProxyParts.pop()[3], VMESS);

  // Switching to the form with such a link is refused, not silently emptied.
  app.getEl('pxe_xmode').value = 'manual';
  await app.xrayModeChanged('pxe');
  assert.equal(app.getEl('pxe_xmode').value, 'link');
  assert.equal(app.getEl('pxe_xlink').value, VMESS);
});

// ---------- a kernel from a download address ----------
test('adding a custom kernel asks for a download address and nothing else', async () => {
  const { app } = kernelApp();
  await tick();
  app.renderKernelSelect();
  assert.ok(app.getEl('set_kernel').innerHTML.includes(app.I18N.t('kern.customOpt')));
  assert.equal(app.getEl('set_kernelCustomWrap').style.display, 'none');
  app.getEl('set_kernel').value = '__custom__';
  app.onKernelSelect();
  assert.equal(app.getEl('set_kernelCustomWrap').style.display, '');
  // Typing a path is gone: a kernel only comes in through the data directory.
  const html = readFileSync(new URL('../dist/index.html', import.meta.url), 'utf8');
  assert.ok(!/set_kernelPath|set_kernelSource/.test(html));
  assert.ok(html.includes('id="set_kernelUrl"'));
});

test('a downloaded kernel is selected through the usual switch', async () => {
  let finish;
  const { app } = kernelApp({
    InstallKernelFromURL: () => new Promise((r) => { finish = r; }),
    SetKernelPath: () => {},
  });
  await tick();
  app.getEl('set_kernelUrl').value = '  https://dl.example.com/k.zip  ';
  const run = app.downloadKernelUrl();
  await tick();
  assert.deepEqual(app.calls.InstallKernelFromURL[0], ['https://dl.example.com/k.zip']);
  assert.equal(app.getEl('set_kernelUrlGo').style.display, 'none', 'download gives way to cancel');
  assert.equal(app.getEl('set_kernelUrlCancel').style.display, '');
  assert.equal(app.getEl('set_kernelUrl').disabled, true);

  // A second click while it runs starts nothing.
  await app.downloadKernelUrl();
  assert.equal(app.calls.InstallKernelFromURL.length, 1);

  app.kernelUrlProgress('download', 50e6, 200e6);
  assert.match(app.getEl('set_kernelOut').textContent, /50 \/ 200 MB.*25%/);
  assert.equal(app.getEl('set_kernelBarFill').style.width, '25%');
  app.kernelUrlProgress('download', 30e6, 0);
  assert.match(app.getEl('set_kernelOut').textContent, /30 MB/, 'a server that states no size');
  // The page being redrawn must not hide the running download.
  app.renderKernelSelect();
  assert.equal(app.getEl('set_kernelCustomWrap').style.display, '');

  finish({ path: 'data\\custom-kernels\\160.0.0.1', version: '160.0.0.1', sha256: 'ab12'.repeat(16) });
  await run;
  assert.deepEqual(app.calls.KernelConflicts.pop(), ['data\\custom-kernels\\160.0.0.1', '160.0.0.1'], 'conflicts are checked first');
  assert.deepEqual(app.calls.SetKernelPath.pop(), ['data\\custom-kernels\\160.0.0.1']);
  assert.equal(app.getEl('set_kernelUrl').value, '');
  assert.equal(app.getEl('set_kernelUrl').disabled, false);
  assert.equal(app.getEl('set_kernelUrlGo').style.display, '');
  // Nothing is typed in to check against; what arrived is shown instead, on a
  // line the switch that follows does not overwrite.
  assert.ok(app.getEl('set_kernelShaOut').textContent.includes('ab12'.repeat(16)));
  assert.equal(app.getEl('set_kernelShaOut').style.display, '');
  assert.ok(!/set_kernelSha"/.test(readFileSync(new URL('../dist/index.html', import.meta.url), 'utf8')), 'the checksum input is gone');
});

test('a failed or cancelled kernel download says so and selects nothing', async () => {
  let fail;
  const { app } = kernelApp({ InstallKernelFromURL: () => new Promise((_, r) => { fail = r; }), SetKernelPath: () => {} });
  await tick();

  await app.downloadKernelUrl();
  assert.equal(app.getEl('set_kernelOut').textContent, app.I18N.t('err.kernelUrl'), 'an empty address is refused here');
  assert.ok(!(app.calls.InstallKernelFromURL || []).length);

  app.getEl('set_kernelUrl').value = 'https://dl.example.com/k.zip';
  let run = app.downloadKernelUrl();
  await tick();
  fail(new Error('err.kernelNoExe'));
  await run;
  assert.equal(app.getEl('set_kernelOut').textContent, app.I18N.t('err.kernelNoExe'));
  assert.equal(app.getEl('set_kernelOut').className, 'hint err');
  assert.equal(app.getEl('set_kernelUrl').value, 'https://dl.example.com/k.zip', 'the address stays for another try');
  assert.equal(app.getEl('set_kernelUrl').disabled, false);

  run = app.downloadKernelUrl();
  await tick();
  fail(new Error('err.kernelCancelled'));
  await run;
  assert.equal(app.getEl('set_kernelOut').className, 'hint', 'cancelling is not an error');
  assert.ok(!(app.calls.SetKernelPath || []).length);
});

// A local client (Clash, v2rayN) puts every exit on 127.0.0.1 and tells them
// apart by port, so the port has to be in the label and each window has to
// resolve to its own entry.
test('proxies on one IP and different ports stay apart', () => {
  const app = loadApp();
  const jp = { id: 'a', name: '日本', url: 'socks5://127.0.0.1:1080', type: 'socks5' };
  const kr = { id: 'b', name: '韩国', url: 'socks5://127.0.0.1:1081', type: 'socks5' };
  app.state.proxies = [jp, kr];
  assert.equal(app.proxyLabel(jp.url), '日本 - 127.0.0.1:1080');
  assert.equal(app.proxyLabel(kr.url), '韩国 - 127.0.0.1:1081');
  // Same remark: the port is then the only thing telling the two apart.
  kr.name = '日本';
  assert.notEqual(app.proxyLabel(jp.url), app.proxyLabel(kr.url));
  // Credentials stay out of the label.
  assert.equal(app.proxyOptionLabel({ url: 'http://user:Secret99@1.2.3.4:8080', name: 'x' }), 'x - 1.2.3.4:8080');
});
