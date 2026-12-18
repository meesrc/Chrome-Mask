"""Pack a release: python scripts/package_release.py <version>

Takes what buildwindows.bat left in build/bin and writes
build/dist/Chrome-Mask-<version>-windows-x64.zip:

    Chrome-Mask-<version>/
      chrome-mask.exe  LICENSE  NOTICE  THIRD_PARTY_NOTICES.md
      chrome-mask-data/xray/xray.exe  LICENSE

Xray is the unmodified program from the official Xray-core release, taken from
build/bin/chrome-mask-data/xray. It is refused unless it is exactly the file
below, so a patched or stray xray.exe never ships. After an Xray upgrade put the
new version and digest here, and update the Xray section in gen_notices.go.
"""
import hashlib, os, sys, zipfile

XRAY_VERSION = "26.11.9"
XRAY_SHA256 = "1ca7a2cf61ba2c5d20b21a80d405b57933939751081cb289f07bd8ddf7cc3185"  # xray.exe in Xray-windows-64.zip


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


if len(sys.argv) != 2:
    sys.exit(__doc__)
version = sys.argv[1]
root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
bin_dir = os.path.join(root, "build", "bin")
xray_dir = os.path.join(bin_dir, "chrome-mask-data", "xray")

files = [(os.path.join(bin_dir, n), n) for n in ("chrome-mask.exe", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md")]
files += [(os.path.join(xray_dir, n), "chrome-mask-data/xray/" + n) for n in ("xray.exe", "LICENSE")]
for path, _ in files:
    if not os.path.isfile(path):
        sys.exit("missing: " + path)
got = sha256(os.path.join(xray_dir, "xray.exe"))
if got != XRAY_SHA256:
    sys.exit("xray.exe is not the official %s build (sha256 %s)" % (XRAY_VERSION, got))

out_dir = os.path.join(root, "build", "dist")
os.makedirs(out_dir, exist_ok=True)
out = os.path.join(out_dir, "Chrome-Mask-%s-windows-x64.zip" % version)
if os.path.exists(out):
    os.remove(out)
top = "Chrome-Mask-%s/" % version
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for path, name in files:
        z.write(path, top + name)
print(sha256(out), os.path.getsize(out), os.path.normpath(out))
print(sha256(files[0][0]), os.path.getsize(files[0][0]), "chrome-mask.exe")
