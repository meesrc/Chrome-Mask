"""Try kernel-patches/<version>/ on another Chromium version without a full source tree.

Downloads only the files our patches touch, applies the ungoogled-chromium
patches for those files, then ours one by one, and reports how each landed.
It needs git and patch on PATH (Git Bash has both) and compiles nothing.

    python scripts/try_kernel_patches.py 159.0.8154.58 <empty work dir> [patch dir]
    # [patch dir] defaults to the newest version folder under kernel-patches/
    CM_UGC=<repo url>#<branch> python scripts/try_kernel_patches.py ...   # untagged update

"F0" is an exact match. "F2"/"F3" means patch guessed: read where the code went,
because it can land in the wrong function and still compile (this moved the
navigator.platform code into cookieEnabled() on 159). "CONFLICT" needs a manual
port. The result is left in <work dir>/src, one git commit per patch.
"""
import concurrent.futures as cf, os, re, shutil, subprocess, sys, urllib.request

ver, work = sys.argv[1], os.path.abspath(sys.argv[2])
root = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'kernel-patches')
ours = sys.argv[3] if len(sys.argv) > 3 else os.path.join(root, max((d for d in os.listdir(root) if d.isdigit()), key=int))
if os.path.isdir(work) and os.listdir(work):
    sys.exit('work dir must be empty: ' + work)
patch = shutil.which('patch') or sys.exit('patch not found; run from Git Bash')
src, ugc = os.path.join(work, 'src'), os.path.join(work, 'ugc')
os.makedirs(src)

def sections(text):
    for p in re.split(r'(?m)^(?=--- \S+.*\n\+\+\+ \S+)', text)[1:]:
        a, b = re.match(r'--- (\S+).*\n\+\+\+ (\S+)', p).groups()
        name = re.sub(r'^[ab]/', '', b if b != '/dev/null' else a)
        yield name, a == '/dev/null', re.split(r'(?m)^diff --git ', p)[0]

def read(*p):
    with open(os.path.join(*p), encoding='utf8', newline='') as f:
        return f.read()

def get(url):
    for attempt in range(4):
        try:
            return urllib.request.urlopen(url, timeout=60).read()
        except urllib.error.HTTPError as e:
            if e.code == 404:
                return None
            err = e
        except OSError as e:
            err = e
    raise err

def git(*a, cwd=src):
    return subprocess.run(['git', '-c', 'core.autocrlf=false', '-c', 'user.name=t', '-c', 'user.email=t@localhost', *a],
                          cwd=cwd, check=True, capture_output=True)

def apply(text, fuzz, dry):
    r = subprocess.run([patch, '-p1', '--no-backup-if-mismatch', '-r', '-', '-N', '--binary', f'-F{fuzz}']
                       + (['--dry-run'] if dry else []), cwd=src, input=text.encode(), capture_output=True)
    return r.returncode, (r.stdout + r.stderr).decode(errors='replace')

names = [l.strip().split('/')[-1] for l in read(ours, 'series').splitlines() if l.strip()]
texts = {n: read(ours, n) for n in names}
files = {f for t in texts.values() for f, _, _ in sections(t)}

# Line endings must stay LF: a converted clone makes every base patch fail.
# CM_UGC=<repo url>#<branch> tries an ungoogled-chromium update that is not
# tagged yet, such as an open pull request.
ugc_repo, _, ugc_ref = os.environ.get('CM_UGC', '').partition('#')
git('clone', '-q', '--depth', '1', '-b', ugc_ref or ver + '-1',
    ugc_repo or 'https://github.com/ungoogled-software/ungoogled-chromium.git', ugc, cwd=work)
raw = 'https://raw.githubusercontent.com/'
deps = get(f'{raw}chromium/chromium/{ver}/DEPS') or sys.exit('no such Chromium version')
v8 = re.search(r"'v8_revision': '([0-9a-f]+)'", deps.decode()).group(1)

def fetch(f):
    data = get(f'{raw}v8/v8/{v8}/{f[3:]}' if f.startswith('v8/') else f'{raw}chromium/chromium/{ver}/{f}')
    if data is not None:
        os.makedirs(os.path.dirname(os.path.join(src, f)), exist_ok=True)
        with open(os.path.join(src, f), 'wb') as out:
            out.write(data)

with cf.ThreadPoolExecutor(6) as ex:
    list(ex.map(fetch, sorted(files)))
git('init', '-q', '.')
git('add', '-A'); git('commit', '-qm', 'vanilla')

bad = 0
for line in read(ugc, 'patches', 'series').splitlines():
    line = line.split('#')[0].strip()
    for f, _, p in sections(read(ugc, 'patches', line)) if line else ():
        if f in files:
            rc, out = apply(p, 2, False)
            if rc:
                bad += 1
                print('BASE PATCH FAILED', line, f, out)
git('add', '-A'); git('commit', '-qm', 'base', '--allow-empty')

for n in names:
    notes = []
    for f, _, p in sections(texts[n]):
        for fuzz in (0, 2, 3):
            if apply(p, fuzz, True)[0] == 0:
                apply(p, fuzz, False)
                if fuzz:
                    notes.append(f'{f}: F{fuzz}, check where it landed')
                break
        else:
            apply(p, 2, False)
            notes.append(f'{f}: CONFLICT')
    bad += bool(notes)
    print(n, 'F0' if not notes else '')
    for x in notes:
        print('    ' + x)
    git('add', '-A'); git('commit', '-qm', n, '--allow-empty')
sys.exit(1 if bad else 0)
