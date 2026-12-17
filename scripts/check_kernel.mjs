// node scripts/check_kernel.mjs <path to chrome.exe> [runs]
//
// Opens a window per run, each with a different fingerprint seed, and reads a
// coloured canvas and a WebGL frame back the way fingerprint scripts do. Official
// 150.0.7871.186 freezes here every time, yet passes a check that only looks at
// the user agent. It also checks that reading WebGL pixels leaves the memory after
// the page's buffer alone; 144, 148 and our 151 do not.
// Part of docs/kernel-release-checklist.md.
import http from 'node:http';
import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const [exe, runs = '8'] = process.argv.slice(2);
if (!exe || !fs.existsSync(exe)) { console.error('usage: node scripts/check_kernel.mjs <path to chrome.exe> [runs]'); process.exit(2); }

// The version the app reads from the executable and passes on. Left out, the
// kernel makes one up from the seed.
const version = execFileSync('powershell', ['-NoProfile', '-Command',
  '(Get-Item -LiteralPath $env:CM_EXE).VersionInfo.ProductVersion'], { env: { ...process.env, CM_EXE: exe } }).toString().trim();

const PAGE = `<script>(async () => {
const say = (step, data) => fetch('/', { method: 'POST', body: JSON.stringify({ step, ...data }) });
await say('started');
const cv = document.createElement('canvas'); cv.width = 240; cv.height = 60;
const x = cv.getContext('2d');
x.fillStyle = '#f60'; x.fillRect(100, 1, 62, 20);
x.fillStyle = '#069'; x.font = '11pt Arial'; x.fillText('Cwm fjordbank gly', 2, 15);
const url = cv.toDataURL(); x.getImageData(0, 0, 240, 60);
await say('canvas');
const gl = document.createElement('canvas').getContext('webgl');
if (gl) { gl.clearColor(0.2, 0.4, 0.6, 1); gl.clear(gl.COLOR_BUFFER_BIT); gl.readPixels(0, 0, 8, 8, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(256)); }
// R8 has one byte per pixel. The view is a small window in a larger buffer, so a
// kernel that writes too far only hits our own padding, where it can be counted.
let past = null;
const g2 = document.createElement('canvas').getContext('webgl2');
if (g2) {
  const W = 64, need = W * W, all = new Uint8Array(need * 16);
  for (let i = need; i < all.length; i++) all[i] = 40 + (i * 91 % 150);
  const before = all.slice();
  g2.bindTexture(g2.TEXTURE_2D, g2.createTexture());
  g2.texImage2D(g2.TEXTURE_2D, 0, g2.R8, W, W, 0, g2.RED, g2.UNSIGNED_BYTE, new Uint8Array(need).fill(255));
  g2.bindFramebuffer(g2.FRAMEBUFFER, g2.createFramebuffer());
  g2.framebufferTexture2D(g2.FRAMEBUFFER, g2.COLOR_ATTACHMENT0, g2.TEXTURE_2D, g2.getParameter(g2.TEXTURE_BINDING_2D), 0);
  g2.readPixels(0, 0, W, W, g2.RED, g2.UNSIGNED_BYTE, new Uint8Array(all.buffer, 0, need));
  if (g2.getError() === 0) past = all.filter((v, i) => i >= need && v !== before[i]).length;
}
const full = (await navigator.userAgentData.getHighEntropyValues(['uaFullVersion'])).uaFullVersion;
await say('done', { webgl: !!gl, past, full, ua: navigator.userAgent, canvas: url });
})()</script>`;

let onStep = () => {};
const server = http.createServer((q, r) => {
  if (q.method !== 'POST') { r.writeHead(200, { 'content-type': 'text/html' }); return r.end(PAGE); }
  let body = '';
  q.on('data', (c) => { body += c; });
  q.on('end', () => { r.end(); onStep(JSON.parse(body)); });
});
await new Promise((ok) => server.listen(0, '127.0.0.1', ok));

async function once(seed, extra = []) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cm-kernel-check-'));
  const p = spawn(exe, ['--user-data-dir=' + dir, '--no-first-run', '--no-default-browser-check',
    '--fingerprint=' + seed, '--fingerprint-platform=windows', '--fingerprint-brand=Chrome', '--fingerprint-brand-version=' + version, ...extra, `http://127.0.0.1:${server.address().port}/`]);
  let last = { step: 'nothing loaded' };
  await new Promise((ok) => {
    const timer = setTimeout(ok, 15000);
    onStep = (s) => { last = s; if (s.step === 'done') { clearTimeout(timer); ok(); } };
  });
  onStep = () => {};
  try { execFileSync('taskkill', ['/F', '/T', '/PID', String(p.pid)], { stdio: 'ignore' }); } catch {}
  await new Promise((ok) => setTimeout(ok, 800));
  try { fs.rmSync(dir, { recursive: true, force: true }); } catch {}
  return last;
}

const results = [];
for (let i = 0; i < +runs; i++) results.push(await once(1000 + i * 7919));
// Software rendering stands in on a machine without a usable GPU.
const mem = results.find((r) => typeof r.past === 'number') || await once(1, ['--use-angle=swiftshader', '--enable-unsafe-swiftshader']);
const good = results.filter((r) => r.step === 'done');
for (const r of results) if (r.step !== 'done') console.log('FROZE after:', r.step);
const problems = [];
if (good.length < results.length) problems.push(`${results.length - good.length} of ${results.length} windows froze or crashed`);
if (good.some((r) => r.full !== version || !r.ua.includes(`Chrome/${version.split('.')[0]}.`))) problems.push('a page sees a version other than the kernel\'s own');
if (typeof mem.past !== 'number') problems.push('could not check WebGL memory writes');
else if (mem.past) problems.push(`reading WebGL pixels changed ${mem.past} bytes past the end of the page's buffer`);
if (good.length > 1 && new Set(good.map((r) => r.canvas)).size === 1) problems.push('every seed produced the same canvas');
if (good.length) console.log(`version ${version}, WebGL ${good[0].webgl ? 'read back' : 'NOT CHECKED: this machine has none'}`);
console.log(problems.length ? 'FAILED: ' + problems.join('; ') : `passed ${results.length} runs`);
process.exit(problems.length ? 1 : 0);
