// Wails bindings — window.go.main.App.* at runtime.
const api = {
  list:         () => window.go.main.App.GetProfiles(),
  create:       (name, proxy) => window.go.main.App.CreateProfile(name, proxy),
  update:       (p) => window.go.main.App.UpdateProfile(p),
  del:          (id) => window.go.main.App.DeleteProfile(id),
  delMany:      (ids) => window.go.main.App.DeleteProfiles(ids),
  launch:       (id) => window.go.main.App.LaunchProfile(id),
  launchLocked: (id, pw) => window.go.main.App.LaunchProfileUnlocked(id, pw),
  installKernelUrl: (url) => window.go.main.App.InstallKernelFromURL(url),
  xrayFields:   (link) => window.go.main.App.XrayFields(link),
  xrayLink:     (f) => window.go.main.App.XrayLink(f),
  setProfilePassword: (id, current, next) => window.go.main.App.SetProfilePassword(id, current, next),
  stop:         (id) => window.go.main.App.StopProfile(id),
  launchMany:   (ids) => window.go.main.App.LaunchProfiles(ids),
  stopMany:     (ids) => window.go.main.App.StopProfiles(ids),
  runningMap:   () => window.go.main.App.GetRunningStatus(),
  clone:        (id, name) => window.go.main.App.CloneProfile(id, name),
  reorder:      (ids) => window.go.main.App.ReorderProfiles(ids),
  testProxy:    (url) => window.go.main.App.TestProxy(url),
  testProxyID:  (id) => window.go.main.App.TestProxyByID(id),
  // proxies
  getProxies:   () => window.go.main.App.GetProxies(),
  addProxy:     (name, url, note) => window.go.main.App.AddProxy(name, url, note),
  addProxyParts:(remark, typ, host, user, pass) => window.go.main.App.AddProxyParts(remark, typ, host, user, pass),
  updateProxyParts: (id, remark, typ, host, user, pass) => window.go.main.App.UpdateProxyParts(id, remark, typ, host, user, pass),
  updateProxy:  (p) => window.go.main.App.UpdateProxy(p),
  delProxy:     (id) => window.go.main.App.DeleteProxy(id),
  bulkProxies:  (text) => window.go.main.App.ImportProxiesBulk(text),
  preview:      (osHint, langHint) => window.go.main.App.PreviewProfile(osHint, langHint),
  previewSystem: (env) => window.go.main.App.PreviewSystemProfile(env),
  createFull:   (p) => window.go.main.App.CreateFromPreview(p),
  defaultsForLang: (lang) => window.go.main.App.DefaultsForLang(lang),
  defaultsForPlatform: (p, fullVer) => window.go.main.App.DefaultsForPlatform(p, fullVer),
  listDevices: () => window.go.main.App.ListDevices(),
  applyDevice: (id, fullVer) => window.go.main.App.ApplyDevice(id, fullVer),
  fpStatus:    () => window.go.main.App.FPBrowserStatus(),
  installKernel: (version) => window.go.main.App.InstallKernel(version),
  cancelInstall: () => window.go.main.App.CancelKernelInstall(),
  // Migration bundle — carries browser state + the cookie master key.
  exportBundle: (ids, pass) => window.go.main.App.ExportBundleDialog(ids, pass),
  importBundle: (pass) => window.go.main.App.ImportBundleDialog(pass),
  // System settings / access password
  getSettings: () => window.go.main.App.GetSettings(),
  isLocked:    () => window.go.main.App.IsLocked(),
  unlock:      (pw) => window.go.main.App.Unlock(pw),
  setPassword: (cur, next) => window.go.main.App.SetAccessPassword(cur, next),
  setLogEnabled: (on) => window.go.main.App.SetLogEnabled(on),
  setLockWindowSize: (on) => window.go.main.App.SetLockWindowSize(on),
  kernelChoices: () => window.go.main.App.GetKernelChoices(),
  selectKernel: (version) => window.go.main.App.SelectKernel(version),
  kernelConflicts: (path, version) => window.go.main.App.KernelConflicts(path, version),
  setKernelPath: (p) => window.go.main.App.SetKernelPath(p),
  disablePassword: (cur) => window.go.main.App.DisableAccessPassword(cur),
};

// Gate launches behind fingerprint-chromium being installed: we open the
// install modal instead of surfacing the Go-side "not installed" error.
// Without a kernel these open the install prompt instead and return false / null,
// so callers know not to announce a launch.
const _rawLaunch     = api.launch;
const _rawLaunchMany = api.launchMany;
// A window with a launch password goes through launchLocked; the backend
// refuses the plain call for it.
api.launch = async (id, password) => {
  if (!(await ensureFPInstalled())) return false;
  if (password != null) await api.launchLocked(id, password);
  else await _rawLaunch(id);
  return true;
};
api.launchMany = async (ids) => {
  if (!(await ensureFPInstalled())) return null;
  return _rawLaunchMany(ids);
};

let state = {
  profiles: [],
  running: {},
  stopping: new Set(),      // asked to quit, still saving their data
  proxies: [],
  devices: [],
  deviceId: "",
  selected: new Set(),
  cloneTargetId: null,
  page: "manage",
  preview: null,
  editLock: null,    // launch-password inputs of the edit modal: { on, pass }
  editDraft: null,   // working copy while the edit modal is open
  collapsedGroups: new Set(),
  seenGroups: new Set(),    // groups already observed — new ones auto-collapse
  kernelVersion: "",        // installed kernel; the UA major is pinned to it
  // What the installed kernel can do beyond the upstream release. Empty until
  // the status call returns, so every consumer must tolerate all-false.
  kernelCaps: { screenSpoofing: false, translate: false },
  logEnabled: false,        // chrome-mask.log is opt-in
  lockWindowSize: true,     // fixed window size is the default
  kernels: [],              // selectable browser builds, from the backend
};

// ---------- Global error bridge — pipes JS errors into chorme-mask.log ----
function jsLog(msg) {
  try { window.go && window.go.main && window.go.main.App.JSLog(String(msg)); } catch (e) {}
}
window.addEventListener("error", e => {
  jsLog(`[onerror] ${e.message} @ ${e.filename}:${e.lineno}:${e.colno} ${(e.error && e.error.stack) || ""}`);
});
window.addEventListener("unhandledrejection", e => {
  const r = e.reason;
  jsLog(`[unhandledrejection] ${(r && r.stack) || r || "?"}`);
});

// ---------- Errors ----------
// The backend reports errors it expects the user to see as "err.<name>|arg|…",
// because it does not know which language the UI is in. Anything else is a
// technical message from the OS or the network and is shown as it came.
const ERR_ALIAS = {
  wrongPassword: "settings.pw.wrong",
  needAccessPw: "migrate.err.needAccessPw",
  proxyHost: "ui.needHost",
};
function errText(e) {
  const raw = String((e && e.message) || e || "?");
  const m = /^err\.(\w+)((?:\|[^|]*)*)$/.exec(raw);
  if (!m) return raw;
  const key = ERR_ALIAS[m[1]] || "err." + m[1];
  return tf(key, ...m[2].split("|").slice(1));
}
// "Launch — failed: …". actionKey names what was being attempted.
function toastFail(actionKey, e, ms) {
  toast(`${t(actionKey)} — ${t("ui.failed")}: ${errText(e).slice(0, 300)}`, "error", ms || 5000);
}

// ---------- Toasts ----------
function toast(msg, kind = "success", ms = 2800) {
  const el = document.createElement("div");
  el.className = "toast " + kind;
  el.textContent = msg;
  document.getElementById("toasts").appendChild(el);
  setTimeout(() => { el.style.opacity = 0; el.style.transform = "translateY(12px)"; }, ms - 200);
  setTimeout(() => el.remove(), ms);
}

// ---------- Page routing ----------
function goto(page) {
  state.page = page;
  document.querySelectorAll(".page").forEach(el => el.classList.toggle("active", el.dataset.page === page));
  document.querySelectorAll(".nav-item").forEach(el => el.classList.toggle("active", el.dataset.page === page));
  if (page === "proxy") refreshProxies();
  if (page === "settings") refreshSettings();
  if (page === "create") {
    populateProxySelect();
    if (!state.preview) systemPreview();
  }
}
document.querySelectorAll(".nav-item").forEach(el => {
  el.addEventListener("click", () => goto(el.dataset.page));
});

// ---------- Profiles ----------
async function refresh() {
  try {
    const [profiles, running] = await Promise.all([api.list(), api.runningMap()]);
    state.profiles = profiles || [];
    state.running = running || {};
    lastRunningJSON = JSON.stringify(state.running); // keep the poll in step
    render();
    updateNavBadges();
  } catch (e) {
    toastFail("nav.manage", e, 8000);
    console.error("[refresh] failed:", e);
    jsLog("[refresh] " + ((e && (e.stack || e.message)) || e));
  }
}

function searchQuery() {
  const el = document.getElementById("search");
  return ((el && el.value) || "").trim().toLowerCase();
}

// The search box matches names only. A hidden window is listed only when its
// whole name is typed: matching on a fragment would bring every hidden window
// up after one letter.
function filteredProfiles() {
  const q = searchQuery();
  return state.profiles.filter(p => {
    const name = String(p.name || "").trim().toLowerCase();
    if (p.hidden) return q !== "" && name === q;
    return !q || name.includes(q);
  });
}

// Search runs on every keystroke; debounce so typing doesn't rebuild the whole
// table per character.
let renderTimer = 0;
function scheduleRender() {
  clearTimeout(renderTimer);
  renderTimer = setTimeout(render, 140);
}

function render() {
  const list = filteredProfiles();
  const tbody = document.getElementById("tbody");

  if (list.length === 0) {
    // Hidden windows do not count: "no matches" with an empty search box would
    // say that something is there.
    const msg = searchQuery() === "" ? t("empty.profiles") : t("empty.matches");
    tbody.innerHTML = `<tr><td colspan="7" class="empty">${escapeHtml(msg)}</td></tr>`;
    updateSelectAllBox(list); return;
  }

  // Partition: ungrouped first, then groups (alphabetically).
  const ungrouped = [];
  const groups = new Map();
  list.forEach(p => {
    const g = (p.group || "").trim();
    if (!g) ungrouped.push(p);
    else {
      if (!groups.has(g)) groups.set(g, []);
      groups.get(g).push(p);
    }
  });

  // Newly observed groups start collapsed. Once user opens one, we remember
  // (removed from collapsedGroups), so collapse state persists across renders.
  groups.forEach((_, name) => {
    if (!state.seenGroups.has(name)) {
      state.collapsedGroups.add(name);
      state.seenGroups.add(name);
    }
  });

  // One innerHTML write for the whole body: the old path parsed HTML per row and
  // then attached a listener per checkbox. Row events come from delegation set
  // up once in bindTableEvents().
  const html = [];
  ungrouped.forEach(p => html.push(profileRowHTML(p)));
  [...groups.keys()].sort().forEach(g => {
    const items = groups.get(g);
    const collapsed = state.collapsedGroups.has(g);
    html.push(groupHeaderHTML(g, items.length, collapsed));
    if (!collapsed) items.forEach(p => html.push(profileRowHTML(p)));
  });
  tbody.innerHTML = html.join("");

  updateSelectAllBox(list);
}

function profileRowHTML(p) {
  const isRun = !!state.running[p.id];
  const ending = isRun && state.stopping.has(p.id);
  const sel = state.selected.has(p.id);
  // data-id on the row itself: the context menu needs to know which row was
  // right-clicked, and only the checkbox carried an id before.
  return `<tr class="${sel ? "selected" : ""}" data-id="${p.id}" draggable="true">
    <td><input type="checkbox" ${sel ? "checked" : ""} data-id="${p.id}" class="row-check" /></td>
    <td style="max-width:240px">
      <div style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${escapeHtml(p.name)}"><strong>${escapeHtml(p.name)}</strong>${p.lockHash ? ` <span class="row-lock" title="${escapeHtml(t("f.lockPass"))}">${ICON.lock}</span>` : ""}</div>
      ${(p.tags && p.tags.length) ? `<div style="margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${p.tags.map(t => `<span class="tag dim">${escapeHtml(t)}</span>`).join("")}</div>` : ""}
    </td>
    <td style="white-space:nowrap"><span class="status-dot ${isRun ? "on" : "off"}"></span>${t(ending ? "status.stopping" : isRun ? "status.running" : "status.stopped")}</td>
    <td title="${escapeHtml(p.userAgent)}">${escapeHtml(p.uachPlatform || p.platform)}${platformMismatch(p) ? ` <span class="row-warn" title="${escapeHtml(tf("w.platformRow", hostUACHPlatform()))}">${ICON.warn}</span>` : ""}</td>
    <td title="${escapeHtml(p.timezone || "")}" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:118px">${escapeHtml(p.timezone || "—")}</td>
    <td title="${escapeHtml(p.proxy || "")}" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:140px">${escapeHtml(proxyLabel(p.proxy) || "—")}</td>
    <td class="actions">
      ${isRun ? `<button class="secondary" ${ending ? "disabled" : ""} onclick="stop('${p.id}')">${t("btn.stop")}</button>` : `<button class="primary" onclick="launch('${p.id}')">${t("btn.launch")}</button>`}
      <button class="ghost" onclick="openEdit('${p.id}')">${t("btn.edit")}</button>
      <button class="ghost" onclick="openClone('${p.id}')">${t("btn.clone")}</button>
      <button class="danger" onclick="del('${p.id}')">${t("btn.delete")}</button>
    </td></tr>`;
}

// Group name travels in a data attribute, not an inline onclick: quotes and
// spaces in names used to break the generated handler and silently kill clicks.
function groupHeaderHTML(name, count, collapsed) {
  return `<tr class="group-header" data-group="${escapeHtml(name)}">
    <td colspan="7">
      <span class="group-chev">${collapsed ? "▶" : "▼"}</span>
      <strong>${escapeHtml(name)}</strong>
      <span class="group-count">${count}</span>
    </td></tr>`;
}

function groupOf(id) {
  const p = state.profiles.find(x => x.id === id);
  return p ? (p.group || "").trim() : null;
}

// Move dragId next to targetId in the flat profile order. Dropping into another
// group's section also RE-TAGS the profile with that group — the section a row
// visually lands in is the group it belongs to, so anything else would be a lie
// the next render corrects by snapping the row back.
async function moveProfileBefore(dragId, targetId, before) {
  const arr = state.profiles;
  const from = arr.findIndex(p => p.id === dragId);
  const target = arr.find(p => p.id === targetId);
  if (from < 0 || !target) return;
  const moved = arr[from];
  const oldGroup = (moved.group || "").trim();
  const newGroup = (target.group || "").trim();
  arr.splice(from, 1);
  let to = arr.findIndex(p => p.id === targetId);
  if (to < 0) { arr.splice(from, 0, moved); return; }
  if (!before) to += 1;
  arr.splice(to, 0, moved);
  await applyMove(moved, oldGroup, newGroup);
}

// Drop straight onto a group header (or the ungroup strip): land at the end of
// that section, which is what "put it in this group" reads as when there is no
// row under the cursor to anchor against.
async function moveProfileIntoGroup(dragId, groupName) {
  const arr = state.profiles;
  const from = arr.findIndex(p => p.id === dragId);
  if (from < 0) return;
  const moved = arr[from];
  const oldGroup = (moved.group || "").trim();
  const newGroup = (groupName || "").trim();
  if (oldGroup === newGroup) return;
  arr.splice(from, 1);
  let to = -1;
  arr.forEach((p, i) => { if ((p.group || "").trim() === newGroup) to = i; });
  arr.splice(to + 1, 0, moved);
  await applyMove(moved, oldGroup, newGroup);
}

// Re-render right away for feedback, then persist. A cross-group drop is two
// writes: the group lives on the profile, the order lives in the flat list.
// On failure re-fetch so UI and disk agree.
async function applyMove(moved, oldGroup, newGroup) {
  const regrouped = oldGroup !== newGroup;
  if (regrouped) {
    moved.group = newGroup;
    // Never drop a row into a section that is collapsed — the move would look
    // like a deletion.
    state.seenGroups.add(newGroup);
    state.collapsedGroups.delete(newGroup);
  }
  render();
  try {
    if (regrouped) await api.update(moved);
    await api.reorder(state.profiles.map(p => p.id));
    if (regrouped) toast(newGroup ? t("toast.movedTo").replace("{0}", newGroup) : t("toast.ungrouped"), "success");
  } catch (e) {
    toast(t("toast.moveFail") + errText(e), "error");
    await refresh();
  }
}

// Delegated once, so re-rendering the table costs no listener bookkeeping.
function bindTableEvents() {
  const tbody = document.getElementById("tbody");
  if (!tbody || !tbody.addEventListener) return;
  tbody.addEventListener("change", e => {
    const cb = e.target && e.target.closest && e.target.closest(".row-check");
    if (cb) toggleRow(cb.dataset.id, cb.checked);
  });
  tbody.addEventListener("click", e => {
    const gh = e.target && e.target.closest && e.target.closest(".group-header");
    if (gh) toggleGroup(gh.dataset.group);
  });
  tbody.addEventListener("contextmenu", e => {
    const tr = e.target && e.target.closest && e.target.closest("tr[data-id]");
    if (!tr) return;   // group headers / empty state keep the native menu
    openRowMenu(e, tr.dataset.id);
  });

  // ---- Drag to reorder AND to re-group (hold left button on a row) ----
  // A drop anywhere is legal now: land between rows to reorder, land in another
  // group's section (on one of its rows or on its header) to join that group.
  // Leaving a group needs a target too, and there may be no ungrouped row to
  // aim at — hence the strip that appears at the top of the table while a
  // grouped row is being dragged.
  let dragRowId = null;
  const clearDropMarks = () => {
    tbody.querySelectorAll(".drop-above, .drop-below, .drop-into, .dragging")
      .forEach(el => el.classList.remove("drop-above", "drop-below", "drop-into", "dragging"));
  };
  const clearHints = () => {
    tbody.querySelectorAll(".drop-above, .drop-below, .drop-into")
      .forEach(el => el.classList.remove("drop-above", "drop-below", "drop-into"));
  };
  const showUngroupZone = () => {
    if (!document.createElement || document.getElementById("ungroupZone")) return;
    const tr = document.createElement("tr");
    tr.id = "ungroupZone";
    tr.className = "ungroup-zone";
    tr.innerHTML = `<td colspan="7">${escapeHtml(t("drag.ungroup"))}</td>`;
    tbody.insertBefore(tr, tbody.firstChild);
  };
  const hideUngroupZone = () => {
    const el = document.getElementById("ungroupZone");
    if (el && el.parentNode) el.parentNode.removeChild(el);
  };
  // Where a dragover/drop landed: a row, a group header, the ungroup strip.
  const dropTarget = e => {
    const el = e.target;
    if (!el || !el.closest) return null;
    const zone = el.closest(".ungroup-zone");
    if (zone) return { kind: "group", el: zone, group: "" };
    const gh = el.closest(".group-header");
    if (gh) return { kind: "group", el: gh, group: gh.dataset.group };
    const tr = el.closest("tr[data-id]");
    if (tr) return { kind: "row", el: tr, id: tr.dataset.id };
    return null;
  };

  tbody.addEventListener("dragstart", e => {
    const tr = e.target && e.target.closest && e.target.closest("tr[data-id]");
    // A press on a button/checkbox must stay a click, never become a drag.
    const onControl = pressStartedOn && pressStartedOn.closest && pressStartedOn.closest("button, input, select, a");
    if (!tr || onControl) { e.preventDefault(); return; }
    dragRowId = tr.dataset.id;
    tr.classList.add("dragging");
    e.dataTransfer.effectAllowed = "move";
    try { e.dataTransfer.setData("text/plain", dragRowId); } catch (_) {}
    // Deferred: mutating the tbody inside dragstart can cancel the drag the
    // browser is still setting up.
    if (groupOf(dragRowId)) setTimeout(showUngroupZone, 0);
  });
  tbody.addEventListener("dragover", e => {
    if (!dragRowId) return;
    const hit = dropTarget(e);
    clearHints();
    if (!hit) return;
    if (hit.kind === "group") {
      if ((hit.group || "") === groupOf(dragRowId)) return;   // already there
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      hit.el.classList.add("drop-into");
      return;
    }
    if (hit.id === dragRowId) return;
    e.preventDefault();   // this is what marks the row as a legal drop target
    e.dataTransfer.dropEffect = "move";
    const rect = hit.el.getBoundingClientRect();
    hit.el.classList.add(e.clientY < rect.top + rect.height / 2 ? "drop-above" : "drop-below");
  });
  tbody.addEventListener("drop", e => {
    const id = dragRowId;
    const hit = dropTarget(e);
    clearDropMarks();
    hideUngroupZone();
    dragRowId = null;
    if (!id || !hit) return;
    e.preventDefault();
    if (hit.kind === "group") { moveProfileIntoGroup(id, hit.group); return; }
    if (hit.id === id) return;
    const rect = hit.el.getBoundingClientRect();
    moveProfileBefore(id, hit.id, e.clientY < rect.top + rect.height / 2);
  });
  tbody.addEventListener("dragend", () => { dragRowId = null; clearDropMarks(); hideUngroupZone(); });

  // Dismissal is global: any click, Escape, or the page moving under the menu.
  if (typeof document !== "undefined" && document.addEventListener) {
    document.addEventListener("click", e => {
      // Same drag rule as the modal backdrops: a press that began inside the
      // menu must not dismiss it on release elsewhere. Menu items close it
      // themselves via rowMenuAction.
      const menu = document.getElementById("rowMenu");
      if (menu && menu.contains && pressStartedOn && menu.contains(pressStartedOn)) return;
      closeRowMenu();
    });
    document.addEventListener("keydown", e => { if (e.key === "Escape") closeRowMenu(); });
  }
  if (typeof window !== "undefined" && window.addEventListener) {
    window.addEventListener("resize", closeRowMenu);
    window.addEventListener("scroll", closeRowMenu, true);
  }
}

// ---------- Modal backdrop dismissal ----------
// A click's target is the common ancestor of where the press started and where
// it ended. Press inside a dialog, drag out (selecting text in a field, say),
// release over the backdrop, and the resulting click reports the backdrop as
// its target — the old `event.target === this` test read that as "clicked
// outside" and threw away whatever was being typed.
//
// So the press has to have STARTED on the backdrop too. Captured at the
// document level because the press may begin on any element.
let pressStartedOn = null;
if (typeof document !== "undefined" && document.addEventListener) {
  document.addEventListener("mousedown", e => { pressStartedOn = e.target; }, true);
}

function onBackdropClick(ev, close) {
  if (ev.target === ev.currentTarget && pressStartedOn === ev.currentTarget) close();
}

// ---------- Row context menu ----------
// Right-clicking a row that is NOT part of the current selection makes it the
// selection. That is what file managers do, and it stops an action from
// silently applying to rows ticked earlier and forgotten.
function openRowMenu(ev, id) {
  ev.preventDefault();
  if (!state.selected.has(id)) {
    state.selected.clear();
    state.selected.add(id);
    render();
  }
  const menu = document.getElementById("rowMenu");
  if (!menu) return;
  const head = document.getElementById("rowMenuCount");
  if (head) head.textContent = t("menu.selected").replace("{0}", state.selected.size);

  // Show first so the box has a measurable size, then keep it on screen.
  menu.classList.add("open");
  const box = menu.getBoundingClientRect ? menu.getBoundingClientRect() : { width: 180, height: 200 };
  const maxX = (window.innerWidth || 0) - box.width - 8;
  const maxY = (window.innerHeight || 0) - box.height - 8;
  menu.style.left = Math.max(8, Math.min(ev.clientX, maxX)) + "px";
  menu.style.top = Math.max(8, Math.min(ev.clientY, maxY)) + "px";
}

function closeRowMenu() {
  const menu = document.getElementById("rowMenu");
  if (menu) menu.classList.remove("open");
}

function rowMenuAction(kind) {
  closeRowMenu();
  if (kind === "launch") return batchLaunch();
  if (kind === "stop") return batchStop();
  if (kind === "delete") return batchDelete();
  // Selects what is currently visible, so a search filter narrows it rather
  // than quietly sweeping in rows the user cannot see.
  if (kind === "selectAll") return toggleAll(true);
  if (kind === "clear") return clearSelection();
}

function toggleGroup(name) {
  if (state.collapsedGroups.has(name)) state.collapsedGroups.delete(name);
  else state.collapsedGroups.add(name);
  render();
}

function updateNavBadges() {
  // Hidden windows stay out of the total, which would otherwise give them away.
  const total = state.profiles.filter(p => !p.hidden).length;
  const running = Object.values(state.running).filter(Boolean).length;
  document.getElementById("miniRunning").textContent = running;
  document.getElementById("miniTotal").textContent = total;
  // Nav items deliberately carry no count badges.
}

// Keeps the header's select-all box in step with the rows. The batch bar used
// to be updated here too; the context menu replaced it, so the selection now
// shows purely as row highlighting plus the count in the menu header.
//
// `list` is passed in by render() so the filter (which builds a haystack string
// per profile) isn't recomputed — it used to run twice per call.
function updateSelectAllBox(list) {
  const shown = (list || filteredProfiles()).length;
  const count = state.selected.size;
  const selAll = document.getElementById("selAll");
  if (selAll) selAll.checked = count > 0 && count === shown;
}

// Update just the affected row. A full render here rebuilt the entire table —
// including destroying and recreating the very checkbox that was clicked.
function toggleRow(id, checked) {
  if (checked) state.selected.add(id); else state.selected.delete(id);
  const cb = document.querySelector(`#tbody .row-check[data-id="${id}"]`);
  const tr = cb && cb.closest("tr");
  if (tr) tr.classList.toggle("selected", checked);
  updateSelectAllBox();
}
function toggleAll(checked) { if (checked) filteredProfiles().forEach(p => state.selected.add(p.id)); else state.selected.clear(); render(); }
function clearSelection() { state.selected.clear(); render(); }

// ---------- Create page ----------
async function populateProxySelect() {
  try {
    state.proxies = await api.getProxies() || [];
    const sel = document.getElementById("new_proxySelect");
    sel.innerHTML = `<option value="">${escapeHtml(t("sel.proxyNone"))}</option>` +
      state.proxies.map(p => `<option value="${escapeHtml(p.url)}" title="${escapeHtml(proxyOptionTitle(p))}">${escapeHtml(proxyPickerLabel(p))}</option>`).join("");
    // With no free-text field left, an empty pool is a dead end unless we say
    // where proxies come from.
    const hint = document.getElementById("createProxyHint");
    if (hint) hint.textContent = state.proxies.length ? "" : t("create.hint.noProxies");
    // A test result from a previous visit refers to a possibly different
    // selection — start each visit clean, like openEdit does for its modal.
    const out = document.getElementById("createProxyTestOut");
    if (out) { out.textContent = ""; out.title = ""; out.className = "hint"; }
    // state.proxies just changed and the manage table resolves its proxy
    // column against it (proxyLabel). goto() only flips CSS classes, so the
    // table keeps whatever HTML it had — re-render now, like refreshProxies.
    render();
    updateNavBadges();
  } catch (e) {}
}

function resetCreate() {
  ["new_name","new_group","new_userDataDir","new_startUrl"]
    .forEach(id => { const el = document.getElementById(id); if (el) el.value = ""; });
  document.getElementById("new_restoreTabs").checked = true; // the default
  document.getElementById("new_proxySelect").value = "";
  document.getElementById("osHint").value = "";
  systemPreview();   // reset means "back to this machine", not a fresh roll
}

function switchCreateTab(name) {
  document.querySelectorAll('.tabs .tab').forEach(t => t.classList.toggle('active', t.dataset.tab === name));
  document.querySelectorAll('.tab-pane').forEach(p => p.classList.toggle('active', p.dataset.tab === name));
  if (name === "fp") renderFpEditor();
}

// What only the renderer can see about this machine. The Go side adds the OS
// identity and kernel version.
function hostEnv() {
  let tz = "";
  try { tz = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) {}
  return {
    screenW: screen.width || 0,
    screenH: screen.height || 0,
    hwConcurrency: navigator.hardwareConcurrency || 0,
    // Not implemented everywhere; 0 tells Go to fall back rather than write a 0.
    deviceMemory: navigator.deviceMemory || 0,
    pixelRatio: window.devicePixelRatio || 0,
    language: navigator.language || "",
    timezone: tz,
  };
}

// The create page opens on a profile that matches this machine — every value
// mutually consistent because it is all real. Randomising is a deliberate click.
async function systemPreview() {
  try {
    state.preview = await api.previewSystem(hostEnv());
    state.deviceId = "";
    renderPreview();
    renderFpEditor();
  } catch (e) { toastFail("create.preview.title", e); }
}

async function rollPreview() {
  const osHint = document.getElementById("osHint").value;
  const langHint = navigator.language || "";
  try {
    state.preview = await api.preview(osHint, langHint);
    state.deviceId = "";
    renderPreview();
    renderFpEditor();
  } catch (e) { toastFail("create.rollFp", e); }
}

function renderPreview() {
  const p = state.preview;
  const el = document.getElementById("previewBody");
  if (!p) { el.innerHTML = ""; return; }
  const rows = [
    [t("create.preview.browser"),    `Chrome ${p.browserVersion}`],
    [t("create.preview.platform"),   `${p.uachPlatform || p.platform}`],
    [t("create.preview.resolution"), (p.screenW > 0 && p.screenH > 0) ? `${p.screenW} × ${p.screenH}` : t("res.custom")],
    [t("create.preview.cpu"),        `${p.hwConcurrency} · ${p.deviceMemory} GB`],
    [t("create.preview.lang"),       `${p.language}`],
    [t("create.preview.timezone"),   `${p.timezone}`],
    ["WebGL", `<span class="mono">${escapeHtml(p.webglRenderer || "-")}</span>`],
    ["UA",    `<span class="mono">${escapeHtml(p.userAgent || "-")}</span>`],
  ];
  el.innerHTML = rows.map(([k, v]) =>
    `<div class="preview-row"><div class="preview-label">${k}</div><div class="preview-value">${v}</div></div>`
  ).join("");
}

async function createAndMaybeLaunch(alsoLaunch) {
  if (!state.preview) { toast(t("ui.needFp"), "error"); return; }
  try {
    const p = { ...state.preview };
    p.name        = document.getElementById("new_name").value.trim() || p.name;
    p.group       = document.getElementById("new_group").value.trim();
    p.proxy       = document.getElementById("new_proxySelect").value;
    p.userDataDir = document.getElementById("new_userDataDir").value.trim();
    // empty tags/notes — removed from create form; keep edit-modal ability untouched
    p.tags  = [];
    p.notes = "";
    // Assign unconditionally: an empty start URL is a real choice ("open
    // nothing"), so it must be able to clear the generated default too.
    p.startUrl = document.getElementById("new_startUrl").value.trim();
    p.restoreTabs = document.getElementById("new_restoreTabs").checked;

    const saved = await api.createFull(p);
    toast(tf("ui.created", saved.name));
    resetCreate();
    // launch() reports its own failure: the window exists by now, so calling
    // that "create failed" would invite a duplicate.
    if (alsoLaunch) await launch(saved.id);
    else { await refresh(); goto("manage"); }
  } catch (e) { toastFail("btn.create", e); }
}

// t() is deliberately interpolation-free. tf() fills {0}, {1}… for the handful
// of strings that must embed a name or a count — building those by concatenating
// fragments produces different word order in every language.
function tf(key, ...args) {
  return t(key).replace(/\{(\d+)\}/g, (m, i) => (args[i] != null ? String(args[i]) : m));
}

// ---------- Confirm dialog ----------
// Replaces window.confirm(), which renders as an unstyled OS dialog. Returns a
// promise so callers keep reading like `if (!await askConfirm(...)) return;`.
let confirmResolver = null;

function askConfirm({ title, message, note = "", okText = t("btn.delete"), danger = true }) {
  const set = (id, text) => { const el = document.getElementById(id); if (el) el.textContent = text; };
  set("confirm_title", title);
  set("confirm_msg", message);
  set("confirm_note", note);
  document.getElementById("confirm_note").style.display = note ? "" : "none";
  const ok = document.getElementById("confirm_ok");
  ok.textContent = okText;
  ok.className = danger ? "danger" : "primary";
  document.getElementById("confirmBackdrop").classList.add("open");
  // Esc cancels, matching the native dialog it replaces.
  document.addEventListener("keydown", confirmKeyHandler);
  return new Promise(resolve => { confirmResolver = resolve; });
}

function confirmKeyHandler(e) {
  if (e.key === "Escape") resolveConfirm(false);
}

function resolveConfirm(answer) {
  document.getElementById("confirmBackdrop").classList.remove("open");
  document.removeEventListener("keydown", confirmKeyHandler);
  const r = confirmResolver;
  confirmResolver = null;
  if (r) r(answer);
}

// ---------- Password prompt ----------
// Resolves to the typed text, or null when cancelled.
let passwordResolver = null;

function askWindowPassword({ title, message }) {
  const set = (id, text) => { const el = document.getElementById(id); if (el) el.textContent = text; };
  set("askpass_title", title);
  set("askpass_msg", message);
  const input = document.getElementById("askpass_input");
  if (input) input.value = "";
  const box = document.getElementById("askPassBackdrop");
  if (box) box.classList.add("open");
  if (input && input.focus) setTimeout(() => input.focus(), 0);
  return new Promise(resolve => { passwordResolver = resolve; });
}

function resolvePassword(ok) {
  const box = document.getElementById("askPassBackdrop");
  if (box) box.classList.remove("open");
  const input = document.getElementById("askpass_input");
  const value = ok && input ? input.value : null;
  if (input) input.value = "";
  const r = passwordResolver;
  passwordResolver = null;
  if (r) r(value);
}

function askPassKey(e) {
  if (e.key === "Enter") resolvePassword(true);
  else if (e.key === "Escape") resolvePassword(false);
}

// ---------- Profile actions ----------
async function launch(id) {
  const p = state.profiles.find(x => x.id === id);
  let password = null;
  if (p && p.lockHash) {
    password = await askWindowPassword({ title: t("lock.ask.title"), message: tf("lock.ask.msg", p.name) });
    if (password === null) return;
  }
  try { if (await api.launch(id, password)) toast(t("ui.launched")); await refresh(); }
  catch (e) { toastFail("btn.launch", e); }
}
// A browser gets a few seconds to save its data before it is gone, so the rows
// say so in the meantime.
async function whileStopping(ids, work) {
  ids.forEach(id => state.stopping.add(id));
  render();
  try { return await work(); }
  finally { ids.forEach(id => state.stopping.delete(id)); await refresh(); }
}
async function stop(id) {
  try { await whileStopping([id], () => api.stop(id)); toast(t("status.stopped")); }
  catch (e) { toastFail("btn.stop", e); }
}
async function del(id) {
  const p = state.profiles.find(x => x.id === id);
  if (!await askConfirm({
    title: t("confirm.delProfile.title"),
    message: tf("confirm.delProfile.msg", p ? p.name : id),
    note: t("confirm.note.userData"),
  })) return;
  try {
    const r = await whileStopping([id], () => api.del(id));
    state.selected.delete(id);
    // A profile pointed at a directory outside the app's own data folder keeps
    // that folder — say so rather than implying everything was removed.
    toast(t(r && r.dataKept ? "ui.deletedKept" : "ui.deleted"));
    await refresh();
  } catch (e) { toastFail("btn.delete", e); }
}

// Windows with a launch password are left out of a batch: each needs its own
// password, and asking for several in a row is easy to get wrong.
async function batchLaunch() {
  const all = [...state.selected];
  const locked = all.filter(id => { const p = state.profiles.find(x => x.id === id); return p && p.lockHash; });
  const ids = all.filter(id => !locked.includes(id));
  const n = ids.length ? await api.launchMany(ids) : 0;
  if (n !== null) {
    let msg = tf("ui.launchedN", n, ids.length);
    if (locked.length) msg += " · " + tf("ui.lockedSkipped", locked.length);
    toast(msg);
  }
  await refresh();
}
async function batchStop()   { const ids = [...state.selected]; const n = await whileStopping(ids, () => api.stopMany(ids)); toast(tf("ui.stoppedN", n, ids.length)); }
async function batchDelete() {
  const ids = [...state.selected];
  if (!await askConfirm({
    title: t("confirm.delProfiles.title"),
    message: tf("confirm.delProfiles.msg", ids.length),
    note: t("confirm.note.userDataMany"),
  })) return;
  const r = await whileStopping(ids, () => api.delMany(ids));
  state.selected.clear();
  const kept = (r && r.dataKept) ? " · " + tf("ui.keptN", r.dataKept) : "";
  toast(tf("ui.deletedN", (r && r.deleted) || 0, ids.length) + kept);
  await refresh();
}
// ---------- Fingerprint editor (schema-driven, shared) --------------------
// FP_GROUPS is the single schema for fingerprint fields. It drives BOTH the
// create page's 指纹设置 tab and the edit modal — adding a field here is the
// only frontend change needed.
const LANG_OPTS = ["en-US","en-GB","zh-CN","zh-TW","ja-JP","ko-KR","de-DE","fr-FR","es-ES","pt-BR","ru-RU","it-IT","nl-NL","pl-PL","tr-TR","ar-SA","th-TH","vi-VN"];
const TZ_OPTS = ["UTC","America/New_York","America/Chicago","America/Denver","America/Los_Angeles","America/Toronto","America/Sao_Paulo","Europe/London","Europe/Paris","Europe/Berlin","Europe/Moscow","Africa/Cairo","Asia/Dubai","Asia/Kolkata","Asia/Bangkok","Asia/Shanghai","Asia/Hong_Kong","Asia/Singapore","Asia/Tokyo","Asia/Seoul","Australia/Sydney"];
const RES_PRESETS = [[1920,1080],[2560,1440],[3840,2160],[1536,864],[1366,768],[1440,900],[1680,1050],[1280,720]];
const PV_OPTS = {
  Windows: ["10.0.0","15.0.0"],
  macOS:   ["13.6.3","14.4.1","15.2.0"],
  Linux:   ["6.5.0","6.8.0"],
  Android: ["13.0.0","14.0.0","15.0.0"],
};

// FP_GROUPS drives the 指纹设置 tab. `derived: true` marks a field the kernel
// computes itself from the --fingerprint seed plus the platform — we show it so
// the profile is readable, but editing it would not change the running browser,
// so it renders locked. Only un-marked fields are actually sent as CLI flags.
// title / label / hint hold i18n keys; t() resolves them on render and passes a
// plain technical label ("User-Agent") through unchanged.
// Android is not offered: the desktop kernels ignore it. A profile that already
// has it keeps it, because fpFieldHTML adds any stored value missing from options.
const FP_GROUPS = [
  {
    title: "grp.identity",
    fields: [
      { key: "uachPlatform", label: "f.os", type: "select", options: ["Windows","macOS","Linux"],
        hint: "h.os", warn: true },
      { key: "__device", label: "f.device", type: "device",
        hint: "h.device" },
      { key: "userAgent", label: "User-Agent", full: true, derived: true,
        hint: "h.ua" },
      { key: "browserFullVersion", label: "f.chromeVer", warn: "version",
        hint: "h.chromeVer" },
      { key: "platformVersion", label: "f.osVer", type: "select", dynamicOptions: "pv" },
      { key: "architecture", label: "f.arch", derived: true, src: "kernel",
        hint: "h.arch" },
      { key: "bitness", label: "f.bits", derived: true, src: "kernel" },
    ],
  },
  {
    title: "grp.region",
    fields: [
      // Top row is the one-pick shortcut and what it produces; the row below is
      // the same thing spelled out, for anyone who wants to adjust it by hand.
      { key: "__country", label: "f.country", type: "country",
        hint: "h.country" },
      { key: "languages", label: "languages", csv: true, readonly: true, unlockable: true,
        hint: "h.languages" },
      { key: "timezone", label: "create.preview.timezone", type: "select", options: TZ_OPTS },
      { key: "language", label: "f.uiLang", type: "select", options: LANG_OPTS,
        hint: "h.uiLang" },
    ],
  },
  {
    title: "grp.hardware",
    fields: [
      // The resolution preset only sizes the WINDOW (screen.* can't be
      // spoofed). No separate width/height inputs: "custom" (the default)
      // means first launch opens maximized and Chromium itself remembers
      // whatever size the user drags to.
      // Label and hint depend on what the installed kernel can do: on a
      // patched kernel this really is screen.*, on the upstream release it is
      // only the window size. dynamicHint resolves at render time.
      { key: "__resolution", label: "f.res", type: "resolution", warn: "resolution",
        dynamicHint: "resolution", row: "sizing" },
      { key: "hwConcurrency", label: "f.cores", type: "select", num: true,
        options: ["2","4","6","8","10","12","16","20","24"], row: "sizing",
        hint: "h.cores" },
      // Only 2/4/8/16/32 are offered: Chrome rounds physical RAM to a power of
      // two and clamps it to [2,32], so those are the only values a real
      // browser reports. Needs our own kernel — the upstream release hard-codes
      // 8 for every profile and ignores the switch.
      { key: "deviceMemory", label: "f.mem", type: "select", num: true,
        options: ["2","4","8","16","32"], dynamicHint: "deviceMemory", row: "sizing" },
      { key: "pixelRatio", label: "f.dpr", derived: true, src: "host" },
      { key: "colorDepth", label: "f.depth", derived: true, src: "host" },
      { key: "maxTouchPoints", label: "f.touch", derived: true, src: "host" },
    ],
  },
  {
    title: "grp.features",
    fields: [
      { key: "webrtcMode", label: "f.webrtc", type: "select", row: "policy",
        options: ["disable", "proxy", "direct"],
        hint: "h.webrtc" },
      // GPU spoofing only swaps the WebGL vendor/renderer STRINGS; every
      // measurable capability still comes from the real driver, so "enable"
      // is only self-consistent on hosts with a real GPU (the launch probe
      // still forces it off on software rendering). Default is disable.
      { key: "gpuMode", label: "f.gpu", type: "select", row: "policy",
        options: ["disable", "enable"],
        hint: "h.gpu" },
      { key: "vendor", label: "navigator.vendor", derived: true, src: "host" },
      { key: "mobile", label: "f.mobile", derived: true, src: "kernel" },
      { key: "pdfViewerEnabled", label: "f.pdf", derived: true, src: "host" },
      { key: "doNotTrack", label: "Do Not Track", derived: true, src: "host" },
    ],
  },
  {
    title: "grp.graphics",
    fields: [
      { key: "webglVendor", label: "WebGL Vendor", full: true, derived: true, src: "kernel",
        hint: "h.webgl" },
      { key: "webglRenderer", label: "WebGL Renderer", full: true, derived: true, src: "kernel",
        hint: "h.webgl" },
    ],
  },
];
// No 诊断 group any more: spoofingOff had a free-text box here that should be
// empty in every normal profile. The field itself still exists and is still
// emitted as --disable-spoofing — it is now edited in profiles.json when
// actually diagnosing a broken site.

// Country -> BCP-47 tag. Every tag here has a timezone in the Go side's
// langToTZ map, so picking a country can fill language, languages and timezone
// in one go via the existing DefaultsForLang call — no second source of truth.
// 国家快捷选择：一次填好语言 / languages / 时区。
// 每一项的语言标签都必须在 Go 侧 langToTZ 里有对应时区，否则选了国家时区是空的。
const COUNTRY_OPTS = [
  "zh-CN", "ja-JP", "ko-KR", "hi-IN", "id-ID", "en-SG", "ms-MY", "km-KH",
  "en-US", "en-GB", "de-DE", "fr-FR", "es-ES", "it-IT", "nl-NL", "pl-PL",
  "ru-RU", "pt-BR", "tr-TR", "ar-SA", "th-TH", "vi-VN", "zh-TW",
];
function countryName(tag) {
  const region = tag.split("-")[1];
  if (region === "TW") return t("country.TW");
  try {
    return new Intl.DisplayNames([window.I18N.lang], { type: "region" }).of(region);
  } catch (e) { return region; }
}

// A proxy test reports the country as a code ("US"). Results saved by older
// versions already hold a name, which passes through unchanged.
function geoText(country, city) {
  const name = /^[A-Z]{2}$/.test(country || "") ? countryName("x-" + country) : country;
  return [name, city].filter(Boolean).join(" / ");
}
function savedGeoText(geo) {
  const [country, ...rest] = String(geo || "").split(" / ");
  return geoText(country, rest.join(" / "));
}

const UACH_TO_FAM = { Windows: "windows", macOS: "macos", Linux: "linux", Android: "android" };

// Two live instances of the FP_GROUPS editor can coexist in the DOM: the
// create page's tab (bound to state.preview) and the edit modal (bound to
// state.editDraft). Each context carries its own host element, id prefix (so
// element ids never collide) and change callback.
const fpCreateCtx = {
  hostId: "fpEditor",
  prefix: "fp_",
  get target() { return state.preview; },
  get deviceId() { return state.deviceId; },
  set deviceId(v) { state.deviceId = v; },
  onChange: () => renderPreview(),
};
const fpModalCtx = {
  hostId: "fpModalEditor",
  prefix: "fpm_",
  _deviceId: "",
  get target() { return state.editDraft; },
  get deviceId() { return this._deviceId; },
  set deviceId(v) { this._deviceId = v; },
  onChange: () => {},
  extraHTML: () => accessBlockHTML(),
  attachExtra: () => attachAccessBlock(),
};

// Launch password and "hidden", shown under the fingerprint groups of the edit
// modal only. The form is redrawn by cascades, so what is typed lives in
// state.editLock / state.editDraft and the inputs are filled from there.
function accessBlockHTML() {
  const d = state.editDraft;
  if (!d) return "";
  const has = !!d.lockHash;
  const lock = state.editLock || { on: has, pass: "" };
  return `<div class="fp-group"><h4 class="fp-group-title">${escapeHtml(t("grp.access"))}</h4>
    <div class="form-grid">
      <div class="check-row"><label class="check-label">
        <input type="checkbox" id="fpm_lockOn" ${lock.on ? "checked" : ""} />
        <span>${escapeHtml(t("f.lockPass"))}</span></label>
        <div class="field-hint">${escapeHtml(t("h.lockPass"))}</div></div>
      <div class="check-row"><label class="check-label">
        <input type="checkbox" id="fpm_hidden" ${d.hidden ? "checked" : ""} />
        <span>${escapeHtml(t("f.hidden"))}</span></label>
        <div class="field-hint">${escapeHtml(t("h.hidden"))}</div></div>
      <div id="fpm_lockPassRow" ${lock.on ? "" : 'style="display:none"'}>
        <input type="password" id="fpm_lockPass" autocomplete="new-password" value="${escapeHtml(lock.pass)}"
               placeholder="${escapeHtml(t(has ? "ph.lockPass.set" : "ph.lockPass.unset"))}" /></div>
    </div></div>`;
}

function attachAccessBlock() {
  const pass = document.getElementById("fpm_lockPass");
  if (pass) pass.oninput = () => { if (state.editLock) state.editLock.pass = pass.value; };
  const on = document.getElementById("fpm_lockOn");
  if (on) on.onchange = () => {
    if (state.editLock) state.editLock.on = on.checked;
    const row = document.getElementById("fpm_lockPassRow");
    if (row) row.style.display = on.checked ? "" : "none";
    if (on.checked && pass && pass.focus) pass.focus();
  };
  const hidden = document.getElementById("fpm_hidden");
  if (hidden) hidden.onchange = () => { if (state.editDraft) state.editDraft.hidden = hidden.checked; };
}

function deviceOptionsHTML(ctx) {
  const fam = UACH_TO_FAM[ctx.target && ctx.target.uachPlatform] || "";
  const list = (state.devices || []).filter(d => fam ? d.osFamily === fam : d.osFamily !== "android");
  const active = ctx.deviceId || "";
  let opts = `<option value="" ${active === "" ? "selected" : ""}>${escapeHtml(t("o.manual"))}</option>`;
  list.forEach(d => {
    opts += `<option value="${d.id}" ${d.id === active ? "selected" : ""}>${escapeHtml(d.name)}</option>`;
  });
  return opts;
}

function rebuildDeviceSelect(ctx) {
  // If the saved device doesn't belong to the current OS family, clear it
  const fam = UACH_TO_FAM[ctx.target && ctx.target.uachPlatform] || "";
  const active = (state.devices || []).find(d => d.id === ctx.deviceId);
  if (active && fam && active.osFamily !== fam) ctx.deviceId = "";
  const el = document.getElementById(ctx.prefix + "__device");
  if (el) el.innerHTML = deviceOptionsHTML(ctx);
}

// Kept as a zero-arg wrapper: i18n.js re-render hook and existing callers
// (rollPreview, switchCreateTab) refer to it by this name.
function renderFpEditor() { renderFpEditorCtx(fpCreateCtx); }

function renderFpEditorCtx(ctx) {
  const host = document.getElementById(ctx.hostId);
  if (!host) return;
  if (!ctx.target) {
    host.innerHTML = `<div class="empty">${escapeHtml(t("ui.needFp"))}</div>`;
    return;
  }
  const wasOpen = derivedIsOpen(ctx);
  // Only fields that actually take effect become controls. Derived ones go to
  // the read-only block below — half the schema is kernel-decided, and rendering
  // those as disabled inputs turned the form into a wall of padlocks.
  host.innerHTML = FP_GROUPS.map(g => {
    const editable = g.fields.filter(f => !f.derived);
    if (!editable.length) return "";
    return `<div class="fp-group"><h4 class="fp-group-title">${escapeHtml(t(g.title))}</h4>
     <div class="form-grid">${renderFpFields(ctx, editable)}</div></div>`;
  }).join("") + (ctx.extraHTML ? ctx.extraHTML() : "") + derivedBlockHTML(ctx, wasOpen);
  FP_GROUPS.forEach(g => g.fields.forEach(f => { if (!f.derived) attachFpField(ctx, f); }));
  if (ctx.attachExtra) ctx.attachExtra();
  // Values loaded from an existing profile can already be self-defeating, so
  // evaluate the warnings on render rather than only on edit.
  updateVersionWarning(ctx);
  updateResolutionWarning(ctx);
  updatePlatformWarning(ctx);
}

// Inline stroke icons (currentColor, 1em) — same visual language as the
// sidebar's SVGs. Emoji were replaced because they render as color glyphs that
// clash with the flat dark theme, and several had no glyph on Windows at all.
const ICON = {
  lock: '<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>',
  unlock: '<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="10" width="16" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 7.5-2"/></svg>',
  warn: '<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>',
  pencil: '<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4z"/></svg>',
};

// Where a derived field's value actually comes from. Verified against a live
// 148 kernel on 2026-08-03 — not guessed from the flag list.
const DERIVED_SRC_LABEL = {
  kernel: "d.kernel",
  host: "d.host",
};

function derivedFields() {
  return FP_GROUPS.reduce((acc, g) => acc.concat(g.fields.filter(f => f.derived)), []);
}

function derivedIsOpen(ctx) {
  const el = document.getElementById(ctx.prefix + "derived");
  return !!(el && el.open);
}

// Read-only summary of kernel-decided fields. Collapsed by default so the form
// stays about what the user can change; each row keeps its field-specific note
// as a tooltip instead of a permanent line of text.
function derivedBlockHTML(ctx, open) {
  const fields = derivedFields();
  if (!fields.length) return "";
  const rows = fields.map(f => {
    const tip = f.hint ? ` title="${escapeHtml(t(f.hint))}"` : "";
    // For fields the kernel or the host decides, printing the profile's stored
    // value would be a lie dressed as a prediction. Measured against a live 148
    // kernel: a macOS profile stores architecture "x86" while the browser
    // reports "arm", and deviceMemory is re-rolled from the seed regardless of
    // what we saved. Name the source instead — that part is true.
    const src = DERIVED_SRC_LABEL[f.src];
    if (src) {
      return `<div class="derived-row"${tip}><span class="derived-key">${escapeHtml(t(f.label))}</span>` +
        `<span class="derived-val from-src">${escapeHtml(t(src))}</span></div>`;
    }
    const raw = ctx.target[f.key];
    let val = f.csv ? (Array.isArray(raw) ? raw.join(",") : "") : raw;
    if (val === "" || val == null) val = "—";
    return `<div class="derived-row"${tip}><span class="derived-key">${escapeHtml(t(f.label))}</span>` +
      `<span class="derived-val">${escapeHtml(String(val))}</span></div>`;
  }).join("");
  return `<details class="fp-derived" id="${ctx.prefix}derived"${open ? " open" : ""}>` +
    `<summary>${ICON.lock}${escapeHtml(tf("d.summary", fields.length))}</summary>` +
    `<div class="derived-note">${escapeHtml(t("d.intro"))}</div>` +
    `<div class="derived-list">${rows}</div></details>`;
}

// Keeps the read-only block in step with cascades without redrawing the form
// (which would drop focus out of whatever input the user is typing in).
function renderDerivedBlock(ctx) {
  const el = document.getElementById(ctx.prefix + "derived");
  if (!el) return;
  el.outerHTML = derivedBlockHTML(ctx, el.open);
}

// Chrome's UA reduction: the UA string carries "<major>.0.0.0" and nothing
// finer. Mirrors fingerprint.UAVersion on the Go side — if the two disagree the
// UI ends up displaying a version string the browser never sends.
function uaVersion(full) {
  const s = String(full == null ? "" : full).trim();
  if (!s) return "";
  return s.split(".")[0] + ".0.0.0";
}

// Warning slot, rendered only for fields that can hold a self-defeating value.
// Kept separate from `hint`: a hint is always-true guidance, this fires on the
// specific value the user just chose.
function warnSlot(ctx, s) {
  return s.warn ? `<div class="field-warn" id="${ctx.prefix}${s.key}_warn" hidden></div>` : "";
}

function setFieldWarn(ctx, key, msg) {
  const el = document.getElementById(ctx.prefix + key + "_warn");
  if (!el) return;
  el.textContent = msg || "";
  el.hidden = !msg;
}

// The kernel builds the UA string from ITS OWN major version and takes only the
// client hints from --fingerprint-brand-version. Claiming a different major
// therefore ships a UA saying 148 next to hints saying 145 — a contradiction
// far louder than running an unfashionable version.
function updateVersionWarning(ctx) {
  const kMajor = String(state.kernelVersion || "").split(".")[0];
  const cMajor = String((ctx.target && ctx.target.browserFullVersion) || "").split(".")[0];
  setFieldWarn(ctx, "browserFullVersion", (kMajor && cMajor && kMajor !== cMajor)
    ? tf("w.version", kMajor, cMajor)
    : "");
}

// The OS the manager runs on — the browser windows run on it too, so their
// fonts, text rendering and GPU strings are this OS's whatever the profile says.
function hostUACHPlatform() {
  const nav = (typeof navigator !== "undefined" && navigator) || {};
  const p = String((nav.userAgentData && nav.userAgentData.platform) || nav.platform || "");
  if (/^win/i.test(p)) return "Windows";
  if (/^mac/i.test(p)) return "macOS";
  if (/linux|x11/i.test(p)) return "Linux";
  return "";
}

// Claiming another OS pairs one system's identity with another system's
// rendering — checks notice. Warned, never blocked, and existing profiles are
// never rewritten: changing the OS changes the fingerprint sites already know.
function platformMismatch(p) {
  const host = hostUACHPlatform();
  const claimed = (p && p.uachPlatform) || "";
  return !!(host && claimed && claimed !== host);
}

function updatePlatformWarning(ctx) {
  setFieldWarn(ctx, "uachPlatform", platformMismatch(ctx.target)
    ? tf("w.platform", hostUACHPlatform(), ctx.target.uachPlatform)
    : "");
}

// --window-size sizes the window; it cannot touch screen.*. Asking for more
// than the host display physically has means the window is clamped and
// window.outer* stops matching the resolution the profile claims.
function updateResolutionWarning(ctx) {
  const tgt = ctx.target;
  if (!tgt) return;
  const w = Number(tgt.screenW) || 0, h = Number(tgt.screenH) || 0;
  const hostW = (window.screen && window.screen.width) || 0;
  const hostH = (window.screen && window.screen.height) || 0;
  // 0×0 (custom mode) never overclaims: the window is whatever the user makes it.
  const over = w > 0 && h > 0 && ((hostW && w > hostW) || (hostH && h > hostH));
  // With a patched kernel this is no longer a conflict: screen.* really is the
  // claimed size, and the window is deliberately kept smaller than both it and
  // the physical display, so nothing gets clamped into an inconsistent state.
  setFieldWarn(ctx, "__resolution", (over && !state.kernelCaps.screenSpoofing)
    ? tf("w.res", hostW, hostH, w, h)
    : "");
}

// Hints that change with the installed kernel. Stating upstream's limitations
// unconditionally would be wrong on a self-built kernel — there screen.* is a
// real spoofed surface, not just a window size.
const DYNAMIC_HINTS = {
  deviceMemory: () => t(state.kernelCaps.deviceMemory ? "h.memOn" : "h.memOff"),
  resolution: () => t(state.kernelCaps.screenSpoofing ? "h.resOn" : "h.resOff"),
};

// Fields carrying the same `row` marker are laid out side by side in one
// full-width strip of equal columns, instead of flowing through the two-column
// grid. Resolution / cores / memory belong together — they describe the same
// thing (what machine this claims to be) and splitting them across rows made
// the form read as three unrelated settings.
function renderFpFields(ctx, fields) {
  let out = "";
  for (let i = 0; i < fields.length; i++) {
    const row = fields[i].row;
    if (!row) { out += fpFieldHTML(ctx, fields[i]); continue; }
    const group = [];
    while (i < fields.length && fields[i].row === row) group.push(fields[i++]);
    i--;
    out += `<div class="form-row" style="--cols:${group.length}">` +
      group.map(f => fpFieldHTML(ctx, f)).join("") + `</div>`;
  }
  return out;
}

function fpFieldHTML(ctx, s) {
  const cls = s.full ? "full" : "";
  const hintText = s.hint ? t(s.hint) : (s.dynamicHint && DYNAMIC_HINTS[s.dynamicHint] ? DYNAMIC_HINTS[s.dynamicHint]() : "");
  const hint = hintText ? `<div class="field-hint">${escapeHtml(hintText)}</div>` : "";

  // Special: device preset — filtered by current OS, sits on the right of the OS select
  if (s.type === "device") {
    return `<div><label>${escapeHtml(t(s.label))}</label><select id="${ctx.prefix}__device">${deviceOptionsHTML(ctx)}</select>${hint}</div>`;
  }

  // Special: country shortcut — shows whichever country matches the current
  // primary language, so it reflects the profile rather than sitting blank.
  if (s.type === "country") {
    const cur = (ctx.target && ctx.target.language) || "";
    const known = COUNTRY_OPTS.includes(cur);
    let opts = `<option value="" ${known ? "" : "selected"}>${escapeHtml(t("o.manual"))}</option>`;
    opts += COUNTRY_OPTS.map(tag =>
      `<option value="${tag}" ${tag === cur ? "selected" : ""}>${escapeHtml(countryName(tag))}</option>`).join("");
    return `<div class="${cls}"><label>${escapeHtml(t(s.label))}</label>` +
      `<select id="${ctx.prefix}${s.key}">${opts}</select>${hint}</div>`;
  }

  // Special: resolution preset — writes screenW/H. "0x0" is the custom mode:
  // no --window-size, first launch maximized, size remembered afterwards.
  if (s.type === "resolution") {
    const w = Number(ctx.target.screenW) || 0, h = Number(ctx.target.screenH) || 0;
    const custom = !(w > 0 && h > 0);
    const cur = `${w}x${h}`;
    let opts = [`<option value="0x0" ${custom ? "selected" : ""}>${escapeHtml(t("o.resCustom"))}</option>`];
    opts = opts.concat(RES_PRESETS.map(([pw, ph]) =>
      `<option value="${pw}x${ph}" ${!custom && cur === `${pw}x${ph}` ? "selected" : ""}>${pw} × ${ph}</option>`));
    // A stored non-standard size (e.g. from an old host-mirrored profile)
    // must stay representable, or opening the editor would silently lose it.
    if (!custom && !RES_PRESETS.some(([pw, ph]) => cur === `${pw}x${ph}`)) {
      opts.splice(1, 0, `<option value="${cur}" selected>${w} × ${h}</option>`);
    }
    // Half width unless asked otherwise, so the core-count select can sit
    // beside it on the same row.
    return `<div class="${cls}"><label>${escapeHtml(t(s.label))}</label><select id="${ctx.prefix}${s.key}">${opts.join("")}</select>${hint}${warnSlot(ctx, s)}</div>`;
  }

  const raw = ctx.target[s.key];
  const disp = s.csv ? (Array.isArray(raw) ? raw.join(",") : "") : (raw != null ? raw : "");
  // Derived fields lock hard: `readonly` has no effect on <select>, so those
  // need `disabled` instead, which also keeps the change listener from firing.
  const ro = (s.readonly || s.derived) ? "readonly" : "";
  let inner;

  if (s.type === "select") {
    const src = s.dynamicOptions === "pv" ? (PV_OPTS[ctx.target.uachPlatform] || []) : (s.options || []);
    let opts = [...src];
    const dstr = String(disp);
    if (dstr && !opts.includes(dstr)) opts.unshift(dstr);
    inner = `<select id="${ctx.prefix}${s.key}" ${s.derived ? "disabled" : ro}>` +
      opts.map(o => `<option ${o === dstr ? "selected" : ""}>${escapeHtml(o)}</option>`).join("") + `</select>`;
  } else if (s.type === "number") {
    inner = `<input id="${ctx.prefix}${s.key}" type="number" ${s.step ? `step="${s.step}"` : ""} value="${escapeHtml(disp)}" ${ro} />`;
  } else {
    inner = `<input id="${ctx.prefix}${s.key}" value="${escapeHtml(disp)}" ${ro} />`;
  }

  const unlock = s.unlockable
    ? ` <button class="ghost small unlock-btn with-ico" type="button" onclick="toggleFpUnlock('${ctx.prefix}', '${s.key}', this)">${ICON.pencil}<span>${escapeHtml(t("lock.unlock"))}</span></button>`
    : "";
  const block = unlock ? `<div class="with-unlock">${inner}${unlock}</div>` : inner;

  return `<div class="${cls}"><label>${escapeHtml(t(s.label))}</label>${block}${hint}${warnSlot(ctx, s)}</div>`;
}

function toggleFpUnlock(prefix, key, btn) {
  const el = document.getElementById(prefix + key);
  if (!el) return;
  // innerHTML, not textContent: the button holds an icon + label, and
  // textContent would flatten the SVG away on the first toggle.
  if (el.hasAttribute("readonly")) {
    el.removeAttribute("readonly");
    btn.innerHTML = ICON.lock + `<span>${escapeHtml(t("b.lock"))}</span>`;
    el.focus();
  } else {
    el.setAttribute("readonly", "");
    btn.innerHTML = ICON.pencil + `<span>${escapeHtml(t("lock.unlock"))}</span>`;
  }
}

function attachFpField(ctx, s) {
  const el = document.getElementById(ctx.prefix + s.key);
  if (!el) return;

  // Country shortcut — one pick fills primary language, languages and timezone.
  // It routes through the same DefaultsForLang the 主语言 cascade uses, so the
  // two can never disagree about what a language implies.
  if (s.type === "country") {
    el.addEventListener("input", async () => {
      const tag = el.value;
      if (!tag) return;   // "— 手动配置 —" leaves everything as it is
      try {
        const d = await api.defaultsForLang(tag);
        ctx.target.language = tag;
        ctx.target.locale = d.locale;
        ctx.target.languages = d.languages;
        if (d.timezone) ctx.target.timezone = d.timezone;
        syncFpInput(ctx, "language", tag);
        syncFpInput(ctx, "languages", (d.languages || []).join(","));
        if (d.timezone) syncFpInput(ctx, "timezone", d.timezone);
        renderDerivedBlock(ctx);
        ctx.onChange();
      } catch (e) {}
    });
    return;
  }

  // Device preset — bulk update then full redraw
  if (s.type === "device") {
    el.addEventListener("input", async () => {
      const id = el.value;
      if (!id) { ctx.deviceId = ""; return; }
      try {
        const b = await api.applyDevice(id, ctx.target.browserFullVersion || "");
        if (!b) return;
        ctx.deviceId = id;
        Object.assign(ctx.target, {
          platform: b.platform, uachPlatform: b.uachPlatform,
          platformVersion: b.platformVersion, architecture: b.architecture, bitness: b.bitness,
          userAgent: b.userAgent,
          screenW: b.screenW, screenH: b.screenH, pixelRatio: b.pixelRatio,
          hwConcurrency: b.hwConcurrency, deviceMemory: b.deviceMemory,
          maxTouchPoints: b.maxTouchPoints, mobile: b.mobile,
          webglVendor: b.webglVendor, webglRenderer: b.webglRenderer,
        });
        renderFpEditorCtx(ctx);
        ctx.onChange();
      } catch (e) {
        jsLog("[device] " + ((e && (e.stack || e.message)) || e));
      }
    });
    return;
  }

  el.addEventListener("input", async () => {
    // Resolution preset is a virtual key — writes W / H ("0x0" = custom mode).
    if (s.type === "resolution") {
      const [w, h] = el.value.split("x").map(Number);
      ctx.target.screenW = w || 0;
      ctx.target.screenH = h || 0;
      updateResolutionWarning(ctx);
      ctx.onChange();
      return;
    }

    let v = el.value;
    if (s.type === "number" || s.num) v = Number(v);
    else if (s.bool) v = v === "true";
    if (s.csv) v = v.split(",").map(x => x.trim()).filter(Boolean);
    ctx.target[s.key] = v;

    // languages follows the language, because the two cannot disagree without
    // being detectable: --accept-lang (from languages) drives
    // navigator.language, while --lang drives ICU's default locale, which
    // Intl.DateTimeFormat().resolvedOptions().locale reports. Measured with
    // ja-JP + zh-CN: navigator said zh-CN, Intl said ja. Scanners score that
    // contradiction.
    //
    // Timezone and the country select are still left alone — those are a
    // deliberate combination (a zh-CN profile on a Singapore proxy wants
    // Asia/Singapore), and only the country shortcut fills them.
    if (s.key === "language" && typeof v === "string" && v) {
      const idx = v.indexOf("-");
      const derived = idx > 0 ? [v, v.slice(0, idx)] : [v];
      ctx.target.languages = derived;
      syncFpInput(ctx, "languages", derived.join(","));
    }

    // Cascade: UA-CH Platform → UA / platform / OS-deps
    if (s.key === "uachPlatform" && typeof v === "string" && v) {
      try {
        const b = await api.defaultsForPlatform(v, ctx.target.browserFullVersion || "");
        if (b && b.userAgent) {
          Object.assign(ctx.target, {
            platform: b.platform, userAgent: b.userAgent,
            platformVersion: b.platformVersion, architecture: b.architecture,
            bitness: b.bitness, webglVendor: b.webglVendor, webglRenderer: b.webglRenderer,
            mobile: b.mobile, maxTouchPoints: b.maxTouchPoints, pixelRatio: b.pixelRatio,
          });
          syncFpInput(ctx, "userAgent",       b.userAgent);
          syncFpInput(ctx, "architecture",    b.architecture);
          syncFpInput(ctx, "bitness",         b.bitness);
          syncFpInput(ctx, "webglVendor",     b.webglVendor);
          syncFpInput(ctx, "webglRenderer",   b.webglRenderer);
          syncFpInput(ctx, "mobile",          String(b.mobile));
          syncFpInput(ctx, "maxTouchPoints",  b.maxTouchPoints);
          syncFpInput(ctx, "pixelRatio",      b.pixelRatio);
          const pvEl = document.getElementById(ctx.prefix + "platformVersion");
          if (pvEl) {
            const opts = [b.platformVersion, ...(PV_OPTS[v] || [])].filter((x, i, a) => a.indexOf(x) === i);
            pvEl.innerHTML = opts.map(o => `<option ${o === b.platformVersion ? "selected" : ""}>${escapeHtml(o)}</option>`).join("");
          }
          rebuildDeviceSelect(ctx);
        }
      } catch (e) {}
    }

    // Cascade: browserFullVersion → derive major + inject the REDUCED version
    // into the UA. Chrome zeroes everything after the major in the UA string
    // and keeps the full version only in the client hints, and the kernel does
    // the same, so writing the four-part version here would display a UA the
    // browser never sends.
    if (s.key === "browserFullVersion" && typeof v === "string" && /^\d+(\.\d+)*$/.test(v)) {
      ctx.target.browserVersion = v.split(".")[0];
      if (ctx.target.userAgent) {
        const newUA = ctx.target.userAgent.replace(/Chrome\/[\d.]+/, "Chrome/" + uaVersion(v));
        ctx.target.userAgent = newUA;
        syncFpInput(ctx, "userAgent", newUA);
      }
      updateVersionWarning(ctx);
    }

    // Cascades above rewrite kernel-decided values (UA, WebGL, DPR…), so refresh
    // the read-only block. Only that block — redrawing the form would yank focus
    // out of the input being typed in.
    renderDerivedBlock(ctx);
    updatePlatformWarning(ctx);   // the OS select and device presets both move it
    ctx.onChange();
  });
}

function syncFpInput(ctx, key, val) {
  const el = document.getElementById(ctx.prefix + key);
  if (!el) return;
  const sv = String(val);
  if (el.tagName === "SELECT" && sv && ![...el.options].some(o => o.value === sv)) {
    const opt = document.createElement("option");
    opt.value = sv; opt.textContent = sv;
    el.insertBefore(opt, el.firstChild);
  }
  el.value = sv;
}

// ---------- Edit modal ----------
// Fingerprint fields render from FP_GROUPS into #fpModalEditor (see
// fpModalCtx); only the non-fingerprint basics keep hand-written inputs.
// Edits go to a draft copy — nothing touches the stored profile until 保存.
// tags/notes are deliberately absent: their inputs were removed from the modal.
// They stay on the profile untouched — saveEdit starts from a copy of the draft
// and only overwrites the keys listed here, so existing values survive rather
// than being blanked by a form that no longer shows them.
const EDIT_BASIC_FIELDS = ["name", "proxy", "startUrl", "userDataDir", "group"];

function openEdit(id) {
  const p = state.profiles.find(x => x.id === id);
  if (!p) return;
  state.editDraft = JSON.parse(JSON.stringify(p));
  state.editLock = { on: !!p.lockHash, pass: "" };
  fpModalCtx.deviceId = "";
  EDIT_BASIC_FIELDS.forEach(k => {
    const el = document.getElementById("f_" + k);
    if (el) el.value = p[k] != null ? String(p[k]) : "";
  });
  // Checkbox, so it needs .checked rather than .value.
  document.getElementById("f_restoreTabs").checked = !!p.restoreTabs;
  fillEditProxySelect(p.proxy);
  // The pool may have gained entries since startup; refresh in the background
  // and refill, keeping whatever is currently chosen.
  Promise.resolve(api.getProxies()).then(list => {
    state.proxies = list || [];
    const sel = document.getElementById("f_proxy");
    fillEditProxySelect(sel ? sel.value : p.proxy);
  }).catch(() => {});
  const testOut = document.getElementById("proxyTestOut");
  testOut.textContent = "";
  testOut.title = "";
  testOut.className = "hint";
  renderFpEditorCtx(fpModalCtx);
  document.getElementById("editorBackdrop").classList.add("open");
}
function closeEdit() { document.getElementById("editorBackdrop").classList.remove("open"); }
async function saveEdit() {
  if (!state.editDraft) return;
  const body = { ...state.editDraft };
  EDIT_BASIC_FIELDS.forEach(k => {
    const el = document.getElementById("f_" + k);
    if (el) body[k] = el.value;
  });
  body.restoreTabs = document.getElementById("f_restoreTabs").checked;
  // The launch password is changed by its own call, before the rest is saved:
  // a wrong current password then leaves the form open with nothing written.
  // Unticking removes it; ticked with nothing typed keeps the one already set.
  const has = !!state.editDraft.lockHash;
  const lock = state.editLock || { on: has, pass: "" };
  if (lock.on && !has && lock.pass === "") { toast(t("lock.needPass")); return; }
  const next = lock.on ? lock.pass : "";
  const lockChange = lock.on ? lock.pass !== "" : has;
  let current = "";
  if (lockChange && has) {
    current = await askWindowPassword({ title: t("lock.ask.title"), message: t("lock.ask.current") });
    if (current === null) return;
  }
  try {
    if (lockChange) await api.setProfilePassword(body.id, current, next);
    await api.update(body); toast(t("ui.saved")); closeEdit(); await refresh();
  }
  catch (e) { toastFail("btn.save", e); }
}

// Fills the edit modal's proxy picker. A profile can point at a proxy that is
// no longer in the pool (deleted, or set back when the field was free text);
// that entry is added so switching to a <select> cannot silently drop it on the
// next save.
function fillEditProxySelect(current) {
  const sel = document.getElementById("f_proxy");
  if (!sel) return;
  const pool = state.proxies || [];
  let opts = `<option value="">${escapeHtml(t("sel.proxyNone"))}</option>`;
  opts += pool.map(p =>
    `<option value="${escapeHtml(p.url)}" title="${escapeHtml(proxyOptionTitle(p))}">${escapeHtml(proxyPickerLabel(p))}</option>`).join("");
  if (current && !pool.some(p => p.url === current)) {
    opts += `<option value="${escapeHtml(current)}">${escapeHtml(current)} (${escapeHtml(t("ui.notInPool"))})</option>`;
  }
  sel.innerHTML = opts;
  sel.value = current || "";
}

async function testEditProxy() {
  const out = document.getElementById("proxyTestOut");
  const url = document.getElementById("f_proxy").value.trim();
  // title mirrors the text: the line is clipped to stop the dialog reflowing,
  // so hovering is how a long error gets read in full.
  const show = (text, cls) => { out.textContent = text; out.title = text; out.className = cls; };

  if (!url) { show(t("ui.pickProxy"), "hint err"); return; }
  show(t("ui.testing"), "hint");
  const r = await api.testProxy(url);
  if (r.ok) show(`✓ ${r.ip} · ${geoText(r.country, r.city)} · ${r.ms}ms`, "hint ok");
  else show("✕ " + errText(r.error), "hint err");
}

// The create page's proxy test — same behaviour as the edit modal's button,
// just wired to the create page's select and output line.
async function testCreateProxy() {
  const out = document.getElementById("createProxyTestOut");
  const url = document.getElementById("new_proxySelect").value.trim();
  const show = (text, cls) => { out.textContent = text; out.title = text; out.className = cls; };

  if (!url) { show(t("ui.pickProxy"), "hint err"); return; }
  show(t("ui.testing"), "hint");
  const r = await api.testProxy(url);
  if (r.ok) show(`✓ ${r.ip} · ${geoText(r.country, r.city)} · ${r.ms}ms`, "hint ok");
  else show("✕ " + errText(r.error), "hint err");
}

// ---------- Device migration ----------
// Export sends whatever is selected (or everything when nothing is), because
// that matches how the batch bar already works elsewhere on this page.
async function openMigrate() {
  document.getElementById("mig_pass").value = "";
  const out = document.getElementById("migrateOut");
  out.textContent = state.selected.size > 0
    ? tf("ui.migSel", state.selected.size)
    : t("ui.migAll");
  out.className = "hint";
  document.getElementById("migrateBackdrop").classList.add("open");
  applyMigratePassWording();
  // The dialog can be the first thing a user opens, before the settings page
  // has ever populated state.pwEnabled, so confirm against the backend and
  // re-word if it disagrees.
  try {
    const s = await api.getSettings();
    state.pwEnabled = !!(s && s.passwordEnabled);
    applyMigratePassWording();
  } catch (e) {}
}

// The bundle is sealed with the access password when one exists, so the field
// has to name the secret it actually wants. Swapping data-i18n keys keeps every
// language working; setting textContent directly would be overwritten the next
// time I18N.apply() runs.
function applyMigratePassWording() {
  const useAccessPw = !!state.pwEnabled;
  const set = (id, key) => {
    const el = document.getElementById(id);
    if (el) el.dataset.i18n = key;
  };
  set("mig_passLabel", useAccessPw ? "migrate.field.passAccess" : "migrate.field.pass");
  set("mig_pass",      useAccessPw ? "migrate.ph.passAccess"    : "migrate.ph.pass");
  set("mig_passHint",  useAccessPw ? "migrate.hint.passAccess"  : "migrate.hint.pass");
  window.I18N.apply();
}
function closeMigrate() { document.getElementById("migrateBackdrop").classList.remove("open"); }

function migrateBusy(busy) {
  document.getElementById("migExportBtn").disabled = busy;
  document.getElementById("migImportBtn").disabled = busy;
}

async function doMigrateExport() {
  const pass = document.getElementById("mig_pass").value;
  const out = document.getElementById("migrateOut");
  // Empty is only a problem when an access password exists — the bundle rides
  // on it. Without one, empty means "don't encrypt", which is a valid choice.
  if (!pass && state.pwEnabled) {
    out.textContent = t("migrate.err.needAccessPw");
    out.className = "hint err";
    return;
  }
  out.textContent = t("ui.migPacking"); out.className = "hint";
  migrateBusy(true);
  try {
    const path = await api.exportBundle([...state.selected], pass);
    if (path) { toast(t("ui.migExported")); closeMigrate(); }
    else { out.textContent = ""; }   // user cancelled the file dialog
  } catch (e) {
    out.textContent = errText(e); out.className = "hint err";
  } finally { migrateBusy(false); }
}

async function doMigrateImport() {
  const pass = document.getElementById("mig_pass").value;
  const out = document.getElementById("migrateOut");
  // No pre-check: the bundle may have been exported without a password, and
  // only the file itself knows. If it turns out to be encrypted, Go returns
  // ErrPassphraseRequired and the message below asks for one.
  out.textContent = t("ui.migImporting"); out.className = "hint";
  migrateBusy(true);
  try {
    const r = await api.importBundle(pass);
    if (!r) { out.textContent = ""; return; }   // cancelled
    closeMigrate();
    // Be explicit about which profiles kept their logins rather than implying
    // all of them did.
    const note = r.keysMissing > 0
      ? tf("ui.migRelogin", r.keysMissing)
      : t("ui.migKept");
    toast(tf("ui.migImported", r.imported) + " · " + note);
    // The bundle carries the proxy pool too; without refreshing it the manage
    // table's proxy column falls back to raw URLs until the user visits the
    // proxy page. Load proxies first so refresh() renders with labels resolved.
    await refreshProxies();
    await refresh();
  } catch (e) {
    out.textContent = errText(e); out.className = "hint err";
  } finally { migrateBusy(false); }
}

// ---------- Clone ----------
function openClone(id) {
  state.cloneTargetId = id;
  const src = state.profiles.find(x => x.id === id);
  document.getElementById("clone_name").value = src ? src.name + " (copy)" : "";
  document.getElementById("cloneBackdrop").classList.add("open");
}
function closeClone() { document.getElementById("cloneBackdrop").classList.remove("open"); }
async function doClone() {
  const name = document.getElementById("clone_name").value.trim();
  try { await api.clone(state.cloneTargetId, name); toast(t("ui.cloned")); closeClone(); await refresh(); }
  catch (e) { toastFail("btn.clone", e); }
}

// ---------- Proxies page ----------
async function refreshProxies() {
  try {
    state.proxies = await api.getProxies() || [];
    renderProxies();
    render(); // re-render manage table so proxy labels update
    updateNavBadges();
  } catch (e) {
    toastFail("nav.proxy", e, 8000);
    console.error("[refreshProxies] failed:", e);
    jsLog("[refreshProxies] " + ((e && (e.stack || e.message)) || e));
  }
}

function renderProxies() {
  const tbody = document.getElementById("proxyTbody");
  tbody.innerHTML = "";
  if (!state.proxies.length) {
    tbody.innerHTML = `<tr><td colspan="7" class="empty">${escapeHtml(t("empty.proxies"))}</td></tr>`;
    return;
  }
  state.proxies.forEach(p => {
    const tr = document.createElement("tr");
    let status = `<span class="tag dim">${t("proxy.testNever")}</span>`;
    if (p.lastTested) {
      status = p.lastOk
        ? `<span class="tag ok">✓ ${relativeTime(p.lastTested)}</span>`
        : `<span class="tag err" title="${escapeHtml(errText(p.lastError))}">✕ ${relativeTime(p.lastTested)}</span>`;
    }
    tr.innerHTML = `
      <td title="${escapeHtml(p.name || p.url)}"><strong>${escapeHtml(p.name || p.url)}</strong></td>
      <td><span class="tag dim">${escapeHtml(p.type || "http")}</span></td>
      <td title="${escapeHtml(proxyDisplayURL(p.url))}" style="font-family: ui-monospace, Consolas, monospace; font-size: 12px; color: var(--muted)">${escapeHtml(proxyDisplayURL(p.url))}</td>
      <td>${status}</td>
      <td title="${escapeHtml((p.lastIp || "") + (p.lastGeo ? " · " + savedGeoText(p.lastGeo) : ""))}">${p.lastIp ? escapeHtml(p.lastIp) + (p.lastGeo ? `<div style="font-size:11px;color:var(--muted);overflow:hidden;text-overflow:ellipsis">${escapeHtml(savedGeoText(p.lastGeo))}</div>` : "") : "—"}</td>
      <td>${p.lastMs ? p.lastMs + " ms" : "—"}</td>
      <td class="actions">
        <button class="primary" onclick="testProxy('${p.id}')">${t("btn.test")}</button>
        <button class="ghost" onclick="openPxEdit('${p.id}')">${t("btn.edit")}</button>
        <button class="danger" onclick="deleteProxy('${p.id}')">${t("btn.delete")}</button>
      </td>`;
    tbody.appendChild(tr);
  });
}

async function addProxy() {
  const remark = document.getElementById("px_name").value.trim();
  let host     = document.getElementById("px_host").value.trim();
  // A share link pasted into the address field with another type selected is
  // still a node.
  let typ      = isXrayLink(host) ? "xray" : document.getElementById("px_type").value;
  const user   = document.getElementById("px_user").value;
  const pass   = document.getElementById("px_pass").value;
  try {
    if (typ === "xray" && !isXrayLink(host)) host = await xrayLinkFromForm("px", remark);
    if (!host) { toast(t("ui.needHost"), "error"); return; }
    await api.addProxyParts(remark, typ, host, user, pass);
    ["px_name","px_host","px_user","px_pass"].forEach(id => { const el = document.getElementById(id); if (el) el.value = ""; });
    xrayResetForm("px");
    syncPxType("px");
    toast(t("ui.added"));
    await refreshProxies();
  } catch (e) { toastFail("btn.add", e); }
}

async function testProxy(id) {
  toast(t("ui.testing"));
  const r = await api.testProxyID(id);
  if (r.ok) toast(`✓ ${r.ip} · ${geoText(r.country)} · ${r.ms}ms`);
  else toast("✕ " + errText(r.error), "error");
  await refreshProxies();
}

// The proxy list shows URLs in the same address-first shorthand the bulk
// import takes (1.2.3.4:1080@user:pass). Only the display is reordered — the
// stored value stays a real URL, which is what the launcher and bridge need.
// Label for a pool entry: "备注 - host:port". The remark alone is ambiguous —
// several proxies routinely share one (same vendor / same tag), so the picker
// and the manage table would otherwise show identical-looking rows. The address
// disambiguates them, and the port is part of it: a local client (Clash,
// v2rayN) exposes every exit on 127.0.0.1 and tells them apart by port alone.
// Scheme and credentials are left out (credentials would sit in plain sight in
// a <select>).
function proxyOptionLabel(p) {
  const host = parseProxyURL(p.url).host;
  const remark = (p.name || "").trim();
  if (!remark) return host || p.url;
  return host ? remark + " - " + host : remark;
}

// Picker label: proxyOptionLabel plus the windows already on that proxy —
// "备注 - host | 浏览器1, 浏览器2". Which windows share an exit IP is exactly what
// the choice hinges on, and it is otherwise only discoverable by scanning the
// manage table. The list is capped so one heavily-reused proxy can't stretch the
// <select> past the dialog; the full list stays available via the row's title.
const PROXY_USER_LIST_MAX = 5;
function proxyPickerLabel(p) {
  const base = proxyOptionLabel(p);
  const users = proxyUsers(p.url);
  if (!users.length) return base;
  const shown = users.slice(0, PROXY_USER_LIST_MAX).join(", ");
  const more = users.length > PROXY_USER_LIST_MAX ? ` +${users.length - PROXY_USER_LIST_MAX}` : "";
  return `${base} | ${shown}${more}`;
}

// Hover text for a picker row: the untruncated user list.
function proxyOptionTitle(p) {
  const users = proxyUsers(p.url);
  return users.length ? `${proxyOptionLabel(p)} | ${users.join(", ")}` : proxyOptionLabel(p);
}

// Names of the profiles pointing at this proxy URL, in table order.
function proxyUsers(url) {
  if (!url) return [];
  return (state.profiles || []).filter(x => x.proxy === url).map(x => x.name || x.id);
}

// ---- Xray nodes ----
// A node is stored as its share link (vless:// vmess:// trojan:// ss://), which
// is a credential from end to end. Nothing below ever displays it whole outside
// the edit form: lists and pickers get the protocol and the server only.
const XRAY_LINK_RE = /^(vless|vmess|trojan|ss):\/\//i;
function isXrayLink(s) { return XRAY_LINK_RE.test(String(s || "").trim()); }

function b64Text(s) {
  return atob(String(s).trim().replace(/-/g, "+").replace(/_/g, "/").replace(/=+$/, ""));
}

// { proto, host } of a share link; host is "server:port", or "" when the link
// cannot be read here (the backend is what validates it).
function xrayInfo(link) {
  const s = String(link || "").trim();
  const m = XRAY_LINK_RE.exec(s);
  if (!m) return null;
  const proto = m[1].toLowerCase();
  let host = "";
  try {
    if (proto === "vmess") {
      const j = JSON.parse(b64Text(s.slice(m[0].length)));
      if (j.add) host = j.add + ":" + j.port;
    } else {
      let body = s.slice(m[0].length).split("#")[0].split("?")[0].replace(/\/+$/, "");
      if (proto === "ss" && !body.includes("@")) body = b64Text(body);
      host = body.slice(body.lastIndexOf("@") + 1);
    }
  } catch (e) { host = ""; }
  return { proto, host };
}

// For xray the address and credential fields give way to the node form.
function syncPxType(prefix) {
  const el = id => document.getElementById(prefix + "_" + id);
  const type = el("type");
  if (!type) return;
  const on = type.value === "xray";
  ["hostWrap", "userWrap", "passWrap"].forEach(id => { const w = el(id); if (w) w.style.display = on ? "none" : ""; });
  const block = el("xray");
  if (block) block.style.display = on ? "" : "none";
  if (on) syncXrayForm(prefix);
}

// ---- The node form ----
// Inputs are "<prefix>_x<name>"; XRAY_INPUTS maps them to the fields the
// backend takes (xray.Fields). The stored form of a node is its share link:
// the backend turns the form into one (api.xrayLink) and back (api.xrayFields).
const XRAY_INPUTS = {
  protocol: "protocol", address: "address", port: "port", id: "id", method: "method", flow: "flow",
  network: "network", host: "host", path: "path", security: "security", sni: "sni", fp: "fingerprint",
  alpn: "alpn", pbk: "publicKey", sid: "shortId", spx: "spiderX",
  encryption: "encryption", pqv: "mldsa65Verify",
};
const XRAY_METHODS = {
  vmess: ["auto", "aes-128-gcm", "chacha20-poly1305", "none", "zero"],
  ss: ["aes-256-gcm", "aes-128-gcm", "chacha20-ietf-poly1305", "xchacha20-ietf-poly1305",
       "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"],
};
// What a link held that the form has no input for, kept so that opening a node
// and saving it again does not drop a parameter.
const xrayExtra = { px: {}, pxe: {} };

function xrayEl(prefix, name) { return document.getElementById(prefix + "_x" + name); }

// A <select> can only hold a value it has an option for; a link may carry one
// the list does not know.
function setSelectValue(sel, value) {
  if (!sel) return;
  value = value == null ? "" : String(value);
  if (sel.options && value && ![...sel.options].some(o => o.value === value)) {
    sel.insertAdjacentHTML("beforeend", `<option>${escapeHtml(value)}</option>`);
  }
  sel.value = value;
}

function xrayMethodOptions(prefix, protocol, current) {
  const sel = xrayEl(prefix, "method");
  if (!sel) return;
  const list = XRAY_METHODS[protocol] || [];
  const value = list.includes(current) || (current && list.length) ? current : (list[0] || "");
  const all = value && !list.includes(value) ? list.concat(value) : list;
  sel.innerHTML = all.map(m => `<option>${escapeHtml(m)}</option>`).join("");
  sel.value = value;
}

// Shows the inputs that mean something for the chosen protocol, transport and
// security. Hidden inputs keep their values and still travel with the node —
// a plain-TCP node with an HTTP camouflage header has a host and a path.
function syncXrayForm(prefix) {
  const val = name => { const e = xrayEl(prefix, name); return e ? e.value : ""; };
  const show = (name, on) => { const w = xrayEl(prefix, name + "Wrap"); if (w) w.style.display = on ? "" : "none"; };
  const link = val("mode") === "link";
  show("link", link);
  const manual = xrayEl(prefix, "manual");
  if (manual) manual.style.display = link ? "none" : "";
  const proto = val("protocol") || "vless", net = val("network") || "tcp", sec = val("security") || "none";
  const ss = proto === "ss";
  const idLabel = xrayEl(prefix, "idLabel");
  if (idLabel) idLabel.textContent = proto === "vless" || proto === "vmess" ? "UUID" : t("proxy.field.pass");
  const methodEl = xrayEl(prefix, "method");
  if (methodEl && methodEl.dataset.proto !== proto) {
    xrayMethodOptions(prefix, proto, methodEl.dataset.proto ? "" : methodEl.value);
    methodEl.dataset.proto = proto;
  }
  show("method", ss || proto === "vmess");
  show("flow", proto === "vless");
  show("encryption", proto === "vless");
  show("network", !ss);
  show("security", !ss);
  show("host", !ss && net !== "tcp" && net !== "grpc");
  show("path", !ss && net !== "tcp");
  const pathLabel = xrayEl(prefix, "pathLabel");
  if (pathLabel) pathLabel.textContent = net === "grpc" ? "serviceName" : "Path";
  show("sni", !ss && sec !== "none");
  show("fp", !ss && sec !== "none");
  show("alpn", !ss && sec === "tls");
  ["pbk", "sid", "spx", "pqv"].forEach(n => show(n, !ss && sec === "reality"));
}

function xrayFormValues(prefix, remark) {
  const f = { name: remark || "", extra: xrayExtra[prefix] || {} };
  Object.keys(XRAY_INPUTS).forEach(name => {
    const e = xrayEl(prefix, name);
    f[XRAY_INPUTS[name]] = e ? String(e.value || "").trim() : "";
  });
  f.port = parseInt(f.port, 10) || 0;
  return f;
}

function xraySetForm(prefix, f) {
  f = f || {};
  xrayExtra[prefix] = f.extra || {};
  const proto = f.protocol || "vless";
  setSelectValue(xrayEl(prefix, "protocol"), proto);
  const methodEl = xrayEl(prefix, "method");
  if (methodEl) { xrayMethodOptions(prefix, proto, f.method || ""); methodEl.dataset.proto = proto; }
  Object.keys(XRAY_INPUTS).forEach(name => {
    if (name === "protocol" || name === "method") return;
    const e = xrayEl(prefix, name);
    if (!e) return;
    let v = f[XRAY_INPUTS[name]];
    if (name === "port") v = v ? String(v) : "";
    if (name === "network") v = v || "tcp";
    if (name === "security") v = v || (proto === "trojan" ? "tls" : "none");
    if (e.tagName === "SELECT") setSelectValue(e, v); else e.value = v == null ? "" : v;
  });
  syncXrayForm(prefix);
}

function xraySetMode(prefix, mode) {
  const sel = xrayEl(prefix, "mode");
  if (sel) sel.value = mode;
  syncXrayForm(prefix);
}

function xrayResetForm(prefix) {
  const link = xrayEl(prefix, "link");
  if (link) link.value = "";
  xraySetForm(prefix, {});
  xraySetMode(prefix, "manual");
}

// Puts a stored node into the form: the link at once, the fields as soon as
// the backend has read it. A link the backend cannot read stays editable as a
// link.
async function xrayLoadLink(prefix, link) {
  const input = xrayEl(prefix, "link");
  if (input) input.value = link || "";
  xraySetForm(prefix, {});
  xraySetMode(prefix, "link");
  if (!link) { xraySetMode(prefix, "manual"); return; }
  try {
    const f = await api.xrayFields(link);
    if (input && input.value !== link) return; // another node was opened meanwhile
    xraySetForm(prefix, f);
    xraySetMode(prefix, "manual");
  } catch (e) { /* stays in link mode */ }
}

// Switching between the two ways of writing a node carries it over. A form
// that does not make a node yet, or a link that cannot be read, stays where it
// is rather than being thrown away.
async function xrayModeChanged(prefix) {
  const sel = xrayEl(prefix, "mode"), input = xrayEl(prefix, "link");
  const toLink = sel.value === "link";
  try {
    if (toLink) {
      const f = xrayFormValues(prefix, "");
      if (f.address || f.id) input.value = await api.xrayLink(f);
    } else if (input.value.trim()) {
      xraySetForm(prefix, await api.xrayFields(input.value.trim()));
    }
  } catch (e) {
    sel.value = toLink ? "manual" : "link";
    toast(errText(e), "error");
  }
  syncXrayForm(prefix);
}

// The link to save for whatever the node form currently holds.
async function xrayLinkFromForm(prefix, remark) {
  const mode = xrayEl(prefix, "mode");
  if (mode && mode.value === "link") return xrayEl(prefix, "link").value.trim();
  return api.xrayLink(xrayFormValues(prefix, remark));
}

function proxyDisplayURL(url) {
  const x = xrayInfo(url);
  if (x) return x.proto + "://" + (x.host || "…");
  const p = parseProxyURL(url);
  return composePxQuickLine({ remark: "", typ: p.type, host: p.host, user: p.user, pass: p.pass });
}

// Parse a stored proxy URL back into parts so the edit modal can show them.
function parseProxyURL(s) {
  const x = xrayInfo(s);
  if (x) return { type: "xray", host: x.host, user: "", pass: "" };
  try {
    const u = new URL(s);
    return {
      type: (u.protocol || "http:").replace(":", ""),
      host: u.host,
      user: decodeURIComponent(u.username || ""),
      pass: decodeURIComponent(u.password || ""),
    };
  } catch (e) { return { type: "http", host: s, user: "", pass: "" }; }
}

// ---- Quick edit: one line in the bulk-import format ----
// composePxQuickLine / parsePxQuickLine are pure inverses of each other so the
// checkbox can flip between the field grid and the line without losing data.
// The line format mirrors ImportProxiesBulk: address first
// ("host:port@user:pass"), scheme prefix only when it isn't http, optional
// " {remark}" suffix.
function composePxQuickLine(f) {
  // A node's line is its share link, as the bulk import takes it.
  if (f.typ === "xray") return f.host + (f.remark ? " {" + f.remark + "}" : "");
  let line = (f.typ && f.typ !== "http" ? f.typ + "://" : "") + f.host;
  if (f.user || f.pass) line += "@" + f.user + ":" + f.pass;
  if (f.remark) line += " {" + f.remark + "}";
  return line;
}

function parsePxQuickLine(line) {
  line = String(line || "").trim();
  if (!line) return null;
  let remark = "";
  const lb = line.indexOf("{"), rb = line.lastIndexOf("}");
  if (lb >= 0 && rb > lb) {
    remark = line.slice(lb + 1, rb).trim();
    line = line.slice(0, lb).trim();
  }
  if (isXrayLink(line)) return { remark, typ: "xray", host: line, user: "", pass: "" };
  let typ = "http";
  const m = line.match(/^(https?|socks5h?|socks):\/\//i);
  if (m) { typ = m[1].toLowerCase(); line = line.slice(m[0].length); }
  const isHostPort = s => /^[^:@\s]+:\d+$/.test(s);
  let host = line, user = "", pass = "";
  const at = line.indexOf("@");
  if (at >= 0) {
    const left = line.slice(0, at), right = line.slice(at + 1);
    // Address-first is our format; the URL order is still accepted.
    const cred = isHostPort(left) ? (host = left, right) : (isHostPort(right) ? (host = right, left) : null);
    if (cred === null) return null;
    const c = cred.split(":");
    user = c.shift() || "";
    pass = c.join(":");
  }
  if (!isHostPort(host)) return null;
  return { remark, typ, host, user, pass };
}

function pxFieldValues() {
  return {
    remark: document.getElementById("pxe_name").value.trim(),
    typ:    document.getElementById("pxe_type").value,
    host:   document.getElementById("pxe_host").value.trim(),
    user:   document.getElementById("pxe_user").value,
    pass:   document.getElementById("pxe_pass").value,
  };
}

function pxSetFields(f) {
  document.getElementById("pxe_name").value = f.remark;
  document.getElementById("pxe_type").value = f.typ;
  document.getElementById("pxe_host").value = f.host;
  document.getElementById("pxe_user").value = f.user;
  document.getElementById("pxe_pass").value = f.pass;
  // For a node, f.host is its share link.
  if (f.typ === "xray") { document.getElementById("pxe_host").value = ""; xrayLoadLink("pxe", f.host); }
  syncPxType("pxe");
}

async function togglePxQuick(on) {
  const quick = document.getElementById("pxe_quick");
  if (on) {
    const f = pxFieldValues();
    if (f.typ === "xray") {
      try { f.host = await xrayLinkFromForm("pxe", ""); }
      catch (e) {
        toast(errText(e), "error");
        document.getElementById("pxe_quickToggle").checked = false;
        return;
      }
    }
    quick.value = composePxQuickLine(f);
  } else {
    // Leaving quick mode writes the line back into the fields. An unparseable
    // line would silently lose the edit, so stay in quick mode instead.
    const f = parsePxQuickLine(quick.value);
    if (!f) {
      toast(tf("ui.badLine", "1.2.3.4:1080@user:pass {note}"), "error");
      document.getElementById("pxe_quickToggle").checked = true;
      return;
    }
    pxSetFields(f);
  }
  document.getElementById("pxe_fields").style.display = on ? "none" : "";
  document.getElementById("pxe_quickWrap").style.display = on ? "" : "none";
  if (on) quick.focus();
}

function openPxEdit(id) {
  const p = state.proxies.find(x => x.id === id);
  if (!p) return;
  const parts = parseProxyURL(p.url);
  document.getElementById("pxe_id").value = p.id;
  pxSetFields({
    remark: p.name || "",
    typ:    p.type || parts.type || "http",
    // The edit form is the one place a node's link is shown whole: it is the
    // thing being edited.
    host:   parts.type === "xray" ? p.url : parts.host,
    user:   parts.user,
    pass:   parts.pass,
  });
  // Always open in field mode; quick mode is an explicit per-open choice.
  document.getElementById("pxe_quickToggle").checked = false;
  document.getElementById("pxe_fields").style.display = "";
  document.getElementById("pxe_quickWrap").style.display = "none";
  document.getElementById("pxEditBackdrop").classList.add("open");
}
function closePxEdit() { document.getElementById("pxEditBackdrop").classList.remove("open"); }

async function savePxEdit() {
  const id = document.getElementById("pxe_id").value;
  let f;
  if (document.getElementById("pxe_quickToggle").checked) {
    f = parsePxQuickLine(document.getElementById("pxe_quick").value);
    if (!f) { toast(tf("ui.badLine", "1.2.3.4:1080@user:pass {note}"), "error"); return; }
  } else {
    f = pxFieldValues();
  }
  try {
    if (f.typ === "xray" && !isXrayLink(f.host)) f.host = await xrayLinkFromForm("pxe", f.remark);
    if (!f.host) { toast(t("ui.needHost"), "error"); return; }
    const r = await api.updateProxyParts(id, f.remark, f.typ, f.host, f.user, f.pass);
    closePxEdit();
    // Profiles store the proxy URL, so the backend repoints the ones that used
    // the old address. Reload profiles as well — refreshProxies re-renders the
    // manage table from state.profiles, which is stale after that rewrite.
    await Promise.all([refreshProxies(), refresh()]);
    const synced = (r && r.synced) || 0;
    const running = (r && r.running) || 0;
    if (synced && running) {
      toast(tf("ui.savedSyncRunning", synced, running), "success", 6000);
    } else if (synced) {
      toast(tf("ui.savedSync", synced));
    } else {
      toast(t("ui.saved"));
    }
  } catch (e) { toastFail("btn.save", e); }
}

async function deleteProxy(id) {
  const px = state.proxies.find(x => x.id === id);
  if (!await askConfirm({
    title: t("confirm.delProxy.title"),
    message: tf("confirm.delProxy.msg", px ? (px.name || px.url) : id),
    note: t("confirm.note.proxyInUse"),
  })) return;
  try { await api.delProxy(id); toast(t("ui.deleted")); await refreshProxies(); }
  catch (e) { toastFail("btn.delete", e); }
}

function openBulkImport() { document.getElementById("bulk_text").value = ""; document.getElementById("bulkBackdrop").classList.add("open"); }
function copyBulkSample() {
  const ta = document.getElementById("bulk_text");
  ta.value = document.getElementById("bulkSample").textContent;
  ta.focus();
  toast(t("ui.sampleFilled"));
}
function closeBulk()      { document.getElementById("bulkBackdrop").classList.remove("open"); }
async function doBulkImport() {
  const text = document.getElementById("bulk_text").value;
  try {
    const r = await api.bulkProxies(text);
    toast(tf("ui.importedProxies", r.added, r.skipped));
    closeBulk();
    await refreshProxies();
  } catch (e) { toastFail("btn.import", e); }
}

// ---------- helpers ----------
// proxyLabel: manage-table cell — same "备注 - host:port" form as the pickers, so a
// row can be matched against the proxy the user picked. Falls back to the raw
// URL when the proxy is no longer in the pool.
function proxyLabel(url) {
  if (!url) return "";
  const hit = state.proxies.find(x => x.url === url);
  if (hit) return proxyOptionLabel(hit);
  return isXrayLink(url) ? proxyDisplayURL(url) : url;
}
function escapeHtml(s) { return String(s || "").replace(/[&<>"']/g, c => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c])); }
function extractBrowser(ua) { const m = /Chrome\/(\d+)/.exec(ua || ""); return m ? `Chrome ${m[1]}` : "Browser"; }
function relativeTime(unixSec) {
  const diff = Math.floor(Date.now() / 1000 - unixSec);
  const fmt = new Intl.RelativeTimeFormat(window.I18N.lang, { style: "short" });
  if (diff < 60) return fmt.format(-diff, "second");
  if (diff < 3600) return fmt.format(-Math.floor(diff / 60), "minute");
  if (diff < 86400) return fmt.format(-Math.floor(diff / 3600), "hour");
  return fmt.format(-Math.floor(diff / 86400), "day");
}

// ---------- FP-Chromium install flow --------------------------------------
let fpInstalling = false;

// checkFpStatus queries backend, updates banner visibility, returns status.
async function checkFpStatus() {
  try {
    const s = await api.fpStatus();
    // Remember the kernel version: the UA's major is pinned to it, so the
    // version field needs it to tell a coherent choice from a contradictory one.
    if (s && s.version) state.kernelVersion = s.version;
    if (s && s.caps) state.kernelCaps = s.caps;
    updateFpBanner(s);
    return s;
  } catch (e) {
    jsLog("[fpStatus] " + ((e && e.message) || e));
    return { installed: false };
  }
}

// The profile being composed on the create page lives only here, so the backend
// cannot bring it in line after a kernel change the way it does saved ones.
function syncPreviewVersion() {
  const p = state.preview, full = state.kernelVersion;
  if (!p || !full || p.browserFullVersion === full) return;
  p.browserFullVersion = full;
  p.browserVersion = full.split(".")[0];
  p.userAgent = (p.userAgent || "").replace(/Chrome\/[\d.]+/, "Chrome/" + uaVersion(full));
  renderPreview();
  renderFpEditor();
}

// The banner asks for a kernel when there is none, and warns about one known to
// freeze pages. It never replaces that kernel: doing so locks its windows out.
function updateFpBanner(status) {
  const missing = !(status && status.installed);
  const freezing = !missing && !!status.mayFreeze;
  const shown = missing || freezing;
  state.bannerTo = freezing ? "settings" : "install";
  document.getElementById("fpBannerText").textContent = freezing
    ? tf("kern.freezeBanner", status.version, status.recommended) : t("fp.banner.notInstalled");
  document.getElementById("fpBannerBtn").textContent = t(freezing ? "kern.freezeAction" : "fp.banner.action");
  document.getElementById("fpBanner").style.display = shown ? "flex" : "none";
  document.body.classList.toggle("has-fp-banner", shown);
}

function onFpBanner() {
  if (state.bannerTo === "settings") goto("settings"); else openFpInstall();
}

// ensureFPInstalled checks status fresh; if not installed, opens the modal
// and returns false so the caller aborts its launch attempt.
async function ensureFPInstalled() {
  const s = await checkFpStatus();
  if (!s.installed) { openFpInstall(); return false; }
  return true;
}

// The official kernel the install dialog is offering.
let fpInstallTarget = null;

const megabytes = bytes => Math.round(bytes / 1e6);

// Offers one tested kernel. Without an argument — the banner, or a launch with
// nothing installed — that is the chosen version, else the recommended one.
async function openFpInstall(kernel) {
  if (fpInstalling) return;
  if (!kernel) {
    await loadKernels();
    const offered = state.kernels.filter(k => k.tested);
    kernel = offered.find(k => k.selected && !k.present) || offered.find(k => k.recommended);
    if (!kernel) return;
  }
  fpInstallTarget = kernel;
  const conflict = await conflictText(kernel);
  const note = document.getElementById("fpInstallNote");
  note.textContent = conflict;
  note.style.display = conflict ? "" : "none";
  document.getElementById("fpInstallDesc").textContent = tf("fp.modal.desc", kernel.version, megabytes(kernel.size));
  document.getElementById("fpProgress").style.display = "none";
  document.getElementById("fpInstallGo").disabled = false;
  document.getElementById("fpInstallBackdrop").classList.add("open");
}
function closeFpInstall() {
  if (fpInstalling) return;   // a stray click must not end a download
  document.getElementById("fpInstallBackdrop").classList.remove("open");
  renderKernelSelect();       // the list still shows the version that was declined
}
// The dialog stays until the backend has really stopped.
function cancelFpInstall() {
  if (fpInstalling) api.cancelInstall(); else closeFpInstall();
}

async function doFpInstall() {
  if (fpInstalling || !fpInstallTarget) return;
  fpInstalling = true;
  document.getElementById("fpInstallGo").disabled = true;
  document.getElementById("fpProgress").style.display = "block";
  document.getElementById("fpProgressFill").style.width = "0";
  document.getElementById("fpSize").textContent = "";
  document.getElementById("fpPhase").textContent = t("fp.phase.download");
  try {
    await api.installKernel(fpInstallTarget.version);
    await afterKernelChange();
    toast(t("fp.toast.installed"), "success");
    fpInstalling = false;
    closeFpInstall();
  } catch (e) {
    fpInstalling = false;
    if (String((e && e.message) || e) === "err.kernelCancelled") {
      toast(errText(e), "success");
      closeFpInstall();
      return;
    }
    toast(t("fp.toast.installFailed") + ": " + errText(e).slice(0, 200), "error", 6000);
    jsLog("[installKernel] " + errText(e));
    document.getElementById("fpProgress").style.display = "none";
    document.getElementById("fpInstallGo").disabled = false;
  }
}

// ---------- event bus ----------
if (window.runtime && window.runtime.EventsOn) {
  window.runtime.EventsOn("profile:launched", () => refresh());
  window.runtime.EventsOn("profile:stopped", () => refresh());
  window.runtime.EventsOn("fp:progress", (payload) => {
    if (kernelUrlBusy) {
      const p = payload || {};
      return kernelUrlProgress(p.phase, p.done || 0, p.total || 0);
    }
    const phaseEl = document.getElementById("fpPhase");
    const fillEl  = document.getElementById("fpProgressFill");
    const sizeEl  = document.getElementById("fpSize");
    if (!phaseEl || !fillEl || !sizeEl) return;
    const { phase, done = 0, total = 0 } = payload || {};
    const label = t("fp.phase." + phase);
    phaseEl.textContent = label && label !== "fp.phase." + phase ? label : phase;
    if (phase === "download" && total > 0) {
      const pct = Math.min(100, Math.floor(done / total * 100));
      fillEl.style.width = pct + "%";
      sizeEl.textContent = `${megabytes(done)} / ${megabytes(total)} MB  (${pct}%)`;
    } else if (phase === "done") {
      fillEl.style.width = "100%";
      sizeEl.textContent = "";
    } else {
      sizeEl.textContent = "";
    }
  });
}
// Running-status poll. Two things keep this cheap: it does nothing while the
// window is hidden (pure IPC plus a table rebuild nobody can see), and it
// compares against a cached serialization instead of re-stringifying both sides
// every tick.
let lastRunningJSON = "";
setInterval(async () => {
  if (document.hidden) return;
  try {
    const r = await api.runningMap();
    const s = JSON.stringify(r);
    if (s === lastRunningJSON) return;
    lastRunningJSON = s;
    state.running = r;
    render();
    updateNavBadges();
  } catch (e) {}
}, 3000);

// ---------- System settings ----------
async function refreshSettings() {
  try {
    const s = await api.getSettings();
    state.pwEnabled = !!(s && s.passwordEnabled);
    state.logEnabled = !!(s && s.logEnabled);
    state.lockWindowSize = !!(s && s.lockWindowSize);
  } catch (e) { state.pwEnabled = false; state.logEnabled = false; }
  await loadKernels();
  renderSettings();
}

async function loadKernels() {
  try { state.kernels = await api.kernelChoices() || []; } catch (e) { state.kernels = []; }
}

// Official kernels go by version, the user's own by path.
const kernelKey = k => k.kind === "official" ? "v:" + k.version : "p:" + k.path;

// Options carry their version and state so the choice can be made on what a
// build is, not on a path the user has to remember.
function kernelLabel(k) {
  const own = k.kind !== "official";
  const bits = [t(k.kind === "path" ? "settings.kernel.pathLabel" : "kern." + k.kind) + (k.version ? " " + k.version : "")];
  if (k.size) bits.push(megabytes(k.size) + " MB");
  if (k.recommended) bits.push(t("kern.recommended"));
  if (!own && !k.tested) bits.push(t("kern.untested"));
  if (k.mayFreeze) bits.push(t("kern.mayFreeze"));
  if (k.caps && k.caps.translate) bits.push(t("kern.translate"));
  if (!k.present) bits.push(t(own ? "kern.missing" : "kern.notDownloaded"));
  else if (k.selected) bits.push(t("kern.inUse"));
  else if (!own) bits.push(t("kern.downloaded"));
  return bits.join(" · ");
}

function renderKernelSelect() {
  const sel = document.getElementById("set_kernel");
  if (!sel) return;
  const list = state.kernels || [];
  sel.innerHTML = list.map(k =>
    `<option value="${escapeHtml(kernelKey(k))}" ${k.selected ? "selected" : ""}>${escapeHtml(kernelLabel(k))}</option>`
  ).join("") + `<option value="__custom__">${escapeHtml(t("kern.customOpt"))}</option>`;

  const cur = list.find(k => k.selected);
  const out = document.getElementById("set_kernelOut");
  if (out) {
    const bad = cur && !cur.present;
    out.textContent = bad ? t("kern.noExe") : "";
    out.className = bad ? "hint err" : "hint";
  }
  // A download in progress keeps its form (and its cancel button) on screen
  // through whatever re-renders the page meanwhile.
  const wrap = document.getElementById("set_kernelCustomWrap");
  if (wrap) wrap.style.display = kernelUrlBusy ? "" : "none";
  if (kernelUrlBusy) sel.value = "__custom__";
}

// ---- A kernel from a download address ----
let kernelUrlBusy = false;

function setKernelUrlBusy(on) {
  kernelUrlBusy = on;
  const el = id => document.getElementById(id);
  ["set_kernelUrl", "set_kernel"].forEach(id => { const e = el(id); if (e) e.disabled = on; });
  if (el("set_kernelUrlGo")) el("set_kernelUrlGo").style.display = on ? "none" : "";
  if (el("set_kernelUrlCancel")) el("set_kernelUrlCancel").style.display = on ? "" : "none";
  if (el("set_kernelBar")) el("set_kernelBar").style.display = on ? "" : "none";
  if (el("set_kernelBarFill")) el("set_kernelBarFill").style.width = "0";
}

function kernelOut(text, cls) {
  const out = document.getElementById("set_kernelOut");
  if (out) { out.textContent = text; out.className = cls || "hint"; }
}

// The SHA-256 of the last downloaded archive. Its own line, because the status
// line next to it is rewritten by the switch that follows the download.
function kernelShaOut(sha) {
  const out = document.getElementById("set_kernelShaOut");
  if (!out) return;
  out.textContent = sha ? tf("kern.sha", sha) : "";
  out.style.display = sha ? "" : "none";
}

function cancelKernelUrl() { if (kernelUrlBusy) api.cancelInstall(); }

// Downloads and unpacks, then offers the result like any other kernel: the
// switch itself goes through chooseKernel, which first says which windows the
// new kernel could not open.
async function downloadKernelUrl() {
  if (kernelUrlBusy || fpInstalling) return;
  const urlEl = document.getElementById("set_kernelUrl");
  const url = (urlEl.value || "").trim();
  if (!url) { kernelOut(errText("err.kernelUrl"), "hint err"); return; }
  kernelShaOut("");
  setKernelUrlBusy(true);
  kernelOut(t("fp.phase.download"));
  let k;
  try {
    k = await api.installKernelUrl(url);
  } catch (e) {
    setKernelUrlBusy(false);
    const cancelled = String((e && e.message) || e) === "err.kernelCancelled";
    kernelOut(errText(e), cancelled ? "hint" : "hint err");
    if (!cancelled) jsLog("[installKernelUrl] " + errText(e));
    return;
  }
  setKernelUrlBusy(false);
  urlEl.value = "";
  // Nothing was asked for to check the download against, so say what arrived:
  // the user compares it with the value the kernel's publisher gives.
  kernelShaOut(k.sha256);
  await loadKernels();
  renderKernelSelect();
  await chooseKernel({ kind: "custom", path: k.path, version: k.version, present: true });
}

function kernelUrlProgress(phase, done, total) {
  const label = t("fp.phase." + phase);
  const fill = document.getElementById("set_kernelBarFill");
  if (phase === "download" && total > 0) {
    const pct = Math.min(100, Math.floor(done / total * 100));
    if (fill) fill.style.width = pct + "%";
    kernelOut(`${label} ${megabytes(done)} / ${megabytes(total)} MB  (${pct}%)`);
  } else if (phase === "download") {
    kernelOut(done ? `${label} ${megabytes(done)} MB` : label);
  } else {
    if (fill) fill.style.width = "100%";
    kernelOut(label);
  }
}

function onKernelSelect() {
  const sel = document.getElementById("set_kernel");
  const wrap = document.getElementById("set_kernelCustomWrap");
  if (!sel) return;
  if (sel.value === "__custom__") { if (wrap) wrap.style.display = ""; return; }
  const k = state.kernels.find(x => kernelKey(x) === sel.value);
  if (k) return chooseKernel(k);
}

// Says which windows the kernel could not open, or "" when it opens them all.
async function conflictText(k) {
  const names = await api.kernelConflicts(k.path || "", k.version) || [];
  if (!names.length) return "";
  const shown = names.slice(0, 10).join(", ") + (names.length > 10 ? " …" : "");
  return tf("kern.conflict", names.length, shown);
}

async function chooseKernel(k) {
  // Only a listed version can be downloaded; for anything else that is missing,
  // selecting it reports that it is not there.
  if (k.tested && !k.present) return openFpInstall(k);
  const conflict = await conflictText(k);
  if (conflict && !await askConfirm({
    title: t("kern.switchTitle"), message: conflict, okText: t("kern.switchAnyway"),
  })) return renderKernelSelect();
  let text = t("kern.switched"), cls = "hint ok";
  try {
    if (k.kind === "official") await api.selectKernel(k.version);
    else await api.setKernelPath(k.path);
    await afterKernelChange();
  } catch (e) {
    renderKernelSelect();
    text = errText(e); cls = "hint err";
  }
  const cur = state.kernels.find(x => x.selected);
  if (cls === "hint ok" && cur && !cur.present) return; // renderKernelSelect said so
  const out = document.getElementById("set_kernelOut");
  if (out) { out.textContent = text; out.className = cls; }
}

// The claimed Chrome version follows the kernel, so the window list, the
// fingerprint editor and its version warning all have to be re-read.
async function afterKernelChange() {
  await refreshSettings();
  await checkFpStatus();
  syncPreviewVersion();
  await refresh();
}

// The checkbox reflects the saved state; the editor below it is what actually
// commits a change, so toggling alone never enables or disables anything.
function renderSettings() {
  const on = !!state.pwEnabled;
  document.getElementById("set_pwEnabled").checked = on;
  document.getElementById("set_pwActive").style.display = on ? "" : "none";
  document.getElementById("set_pwFields").style.display = "none";
  document.getElementById("set_pwOut").textContent = "";
  const logEl = document.getElementById("set_logEnabled");
  if (logEl) logEl.checked = !!state.logEnabled;
  const lockEl = document.getElementById("set_lockWindowSize");
  if (lockEl) lockEl.checked = !!state.lockWindowSize;
  renderKernelSelect();
}

// Unlike the password, this commits on toggle: there is nothing to confirm and
// it takes effect immediately, so the next launch is already captured.
async function onToggleLog() {
  const el = document.getElementById("set_logEnabled");
  const want = el.checked;
  try {
    await api.setLogEnabled(want);
    state.logEnabled = want;
    toast(t(want ? "settings.log.on" : "settings.log.off"));
  } catch (e) {
    el.checked = !!state.logEnabled;   // revert to the state that actually holds
    toast(errText(e), "error");
  }
}

// Same commit-on-toggle shape as the log switch: the window frame changes as
// the checkbox moves, so a confirm step would only get in the way.
async function onToggleWindowLock() {
  const el = document.getElementById("set_lockWindowSize");
  const want = el.checked;
  try {
    await api.setLockWindowSize(want);
    state.lockWindowSize = want;
    toast(t(want ? "settings.win.locked" : "settings.win.unlocked"));
  } catch (e) {
    // The preference is saved even when the live style change fails, so the
    // window is right after a restart — say that rather than reverting the box.
    state.lockWindowSize = want;
    toast(t("settings.win.restart"), "error");
  }
}

function showPasswordEditor(needCurrent) {
  document.getElementById("set_currentWrap").style.display = needCurrent ? "" : "none";
  ["set_pwCurrent", "set_pwNew", "set_pwRepeat"].forEach(id => { document.getElementById(id).value = ""; });
  document.getElementById("set_pwOut").textContent = "";
  document.getElementById("set_pwFields").style.display = "";
}

async function onTogglePassword() {
  const want = document.getElementById("set_pwEnabled").checked;
  if (want && !state.pwEnabled) { showPasswordEditor(false); return; }
  if (!want && state.pwEnabled) {
    // Turning it off needs the current password, so ask via the styled prompt
    // rather than silently disabling.
    const pw = await askPassword(t("settings.pw.confirmDisable"));
    if (pw === null) { renderSettings(); return; }
    try {
      await api.disablePassword(pw);
      state.pwEnabled = false;
      toast(t("settings.pw.disabled"));
    } catch (e) {
      toast(errText(e), "error");
    }
    renderSettings();
  }
}

function startChangePassword() { showPasswordEditor(true); }
function cancelPasswordEdit() { renderSettings(); }

async function savePassword() {
  const cur = document.getElementById("set_pwCurrent").value;
  const next = document.getElementById("set_pwNew").value;
  const again = document.getElementById("set_pwRepeat").value;
  const out = document.getElementById("set_pwOut");
  if (!next) { out.textContent = t("settings.pw.empty"); out.className = "hint err"; return; }
  if (next !== again) { out.textContent = t("settings.pw.mismatch"); out.className = "hint err"; return; }
  out.textContent = t("settings.pw.working"); out.className = "hint";
  try {
    await api.setPassword(cur, next);
    state.pwEnabled = true;
    renderSettings();
    toast(t("settings.pw.saved"));
  } catch (e) {
    out.textContent = errText(e); out.className = "hint err";
  }
}

// Minimal password prompt built on the confirm dialog's markup.
function askPassword(title) {
  return new Promise(resolve => {
    const el = document.getElementById("lock_pw");
    // Reuse the lock screen as a modal prompt: same visual, no extra markup.
    const box = document.getElementById("lockBackdrop");
    document.querySelector("#lockBackdrop .lock-sub").textContent = title;
    document.getElementById("lock_out").textContent = "";
    el.value = "";
    box.classList.add("open", "as-prompt");
    lockPromptResolve = resolve;
    setTimeout(() => el.focus(), 50);
  });
}
let lockPromptResolve = null;

// ---------- Startup lock ----------
async function doUnlock() {
  const el = document.getElementById("lock_pw");
  const out = document.getElementById("lock_out");
  const pw = el.value;
  // Prompt mode (used by settings) just hands the value back.
  if (lockPromptResolve) {
    const r = lockPromptResolve; lockPromptResolve = null;
    document.getElementById("lockBackdrop").classList.remove("open", "as-prompt");
    r(pw);
    return;
  }
  if (!pw) { out.textContent = t("lock.empty"); return; }
  out.textContent = "";
  try {
    await api.unlock(pw);
    document.getElementById("lockBackdrop").classList.remove("open");
    await startApp();
  } catch (e) {
    out.textContent = errText(e);
    el.value = "";
    el.focus();
  }
}

async function startApp() {
  bindTableEvents();
  goto("manage");
  await refresh();
  await refreshProxies();
  checkFpStatus();
  refreshSettings();
  try { state.devices = await api.listDevices() || []; } catch (e) {}
}

// ---------- init ----------
// Nothing loads until the app is unlocked: while locked the stores are not even
// open on the Go side, so there is no data to render.
(async () => {
  let locked = false;
  try { locked = await api.isLocked(); } catch (e) {}
  if (locked) {
    document.getElementById("lockBackdrop").classList.add("open");
    setTimeout(() => document.getElementById("lock_pw").focus(), 80);
    return;
  }
  await startApp();
})();
