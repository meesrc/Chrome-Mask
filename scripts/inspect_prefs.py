import json, os, sqlite3, sys

base = sys.argv[1] if len(sys.argv) > 1 else '/tmp/fp-seed/Default'

for name in ['Preferences', 'Secure Preferences']:
    p = os.path.join(base, name)
    if not os.path.exists(p): continue
    print(f"=== {name} ===")
    try:
        d = json.load(open(p, encoding='utf-8'))
    except Exception as e:
        print('read err:', e); continue
    print('top keys:', list(d.keys())[:30])
    if 'default_search_provider' in d:
        print('default_search_provider:', json.dumps(d['default_search_provider'], indent=2)[:800])
    if 'default_search_provider_data' in d:
        print('default_search_provider_data:', json.dumps(d['default_search_provider_data'], indent=2)[:800])

for pname in ['Web Data', 'Account Web Data']:
    p = os.path.join(base, pname)
    if not os.path.exists(p): continue
    print(f"\n=== {pname} ===")
    c = sqlite3.connect(p)
    tabs = [r[0] for r in c.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()]
    print('tables:', sorted([t for t in tabs if 'key' in t.lower() or t == 'meta']))
    if 'keywords' in tabs:
        cols = [r[1] for r in c.execute("PRAGMA table_info(keywords)").fetchall()]
        print('keywords cols:', cols)
        rows = c.execute("SELECT * FROM keywords LIMIT 5").fetchall()
        print('keywords count:', len(rows))
        for r in rows:
            d = dict(zip(cols, r))
            print('  short_name=', d.get('short_name'), '| url=', d.get('url'))
