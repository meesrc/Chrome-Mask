import re, subprocess, os
SRC = '/home/build/cmkernel/build/src'
P = '/home/build/ugc-windows/patches/ungoogled-chromium/windows/windows-fix-unsupported-llvm-flags.patch'
f = SRC + '/build/config/sanitizers/BUILD.gn'
if 'typefunchashpointersplit' not in open(f).read():
    r = subprocess.run(['patch', '-p1', '-R', '--forward', '-F0', '--ignore-whitespace', '--no-backup-if-mismatch', '-r', '-', '-i', P],
                       cwd=SRC, capture_output=True, text=True)
    print(r.stdout)
assert 'typefunchashpointersplit' in open(f).read()
for rej in ('build/config/compiler/BUILD.gn.rej',):
    if os.path.exists(os.path.join(SRC, rej)):
        os.remove(os.path.join(SRC, rej))

p = SRC + '/build/toolchain/win/tool_wrapper.py'
s = open(p).read()
old = """
        if sys.platform == 'win32':
            rc_exe_exit_code = subprocess.call(args, shell=True, env=env)
            return rc_exe_exit_code
        else:
            raise RuntimeError('Must run on Windows.')
"""
new = """        rcpy_args = args[:]
        rcpy_args[0:1] = [sys.executable, os.path.join(BASE_DIR, 'rc', 'rc.py')]
        rcpy_args.append('/showIncludes')
        return subprocess.call(rcpy_args, env=env)
"""
if old in s:
    open(p, 'w').write(s.replace(old, new))
assert "'rc', 'rc.py'" in open(p).read() and 'Must run on Windows' not in open(p).read()
compile(open(p).read(), p, 'exec')
print('FIX_OK')
