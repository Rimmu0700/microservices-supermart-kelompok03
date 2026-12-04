#!/usr/bin/env python3
"""
gen_security_from_routers.py - membangun kerangka gateway/security.json (Tugas 6) dari middleware pada router Go.
Dipakai sekali untuk menyalin kebijakan yang SUDAH berlaku di tiap service ke gateway, lalu dirawat manual.
  python3 gateway/tools/gen_security_from_routers.py
Zona: public (tanpa token) | authenticated (token valid, semua peran) | customer (hanya CUSTOMER) | privileged (peran admin/staf).
"""
import glob, json, os, re
ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
rules = {}
for rt in sorted(glob.glob(os.path.join(ROOT, "services", "*-service", "internal", "*", "router.go"))):
    src = open(rt, encoding="utf-8").read()
    groups = dict((v, p) for v, p in re.findall(r'(\w+)\s*:=\s*router\.Group\("([^"]+)"\)', src))
    mids = {}
    for name, fn, args in re.findall(r'(\w+)\s*:=\s*middleware\.(RolesRequired|StrictRolesRequired)\(([^)]*)\)', src):
        mids[name] = re.findall(r'"([^"]+)"', args)
    for g, m, path, rest in re.findall(r'(\w+)\.(Get|Post|Put|Delete|Patch)\("([^"]*)",\s*([^\n]*)\)\s*$', src, re.M):
        if g not in groups: continue
        full = "/api/v1" + groups[g] + ("" if path in ("", "/") else path)
        full = re.sub(r":(\w+)", r"{\1}", full)
        used = [x.strip() for x in rest.split(",")][1:]
        roles = None
        for u in used:
            if u in mids: roles = mids[u]
        if "authRequired" not in used: rule = {"zone": "public"}
        elif roles is None: rule = {"zone": "authenticated"}
        elif roles == ["CUSTOMER"]: rule = {"zone": "customer", "roles": roles}
        else: rule = {"zone": "privileged", "roles": roles}
        rules[f"{m.upper()} {full}"] = rule
# alias dan agregasi pada gateway (tidak ada di router service)
rules.update({
    "GET /api/v1/health": {"zone": "public"},
    "GET /api/v1/storefront": {"zone": "public"},
    "GET /api/v1/products/{id}": {"zone": "public"},
    "GET /api/v1/order-summary/{order_id}": {"zone": "authenticated"},
    "GET /api/v1/invoices/{order_id}": {"zone": "authenticated"},
})
jwt = {"alg": "HS256", "jwk_local_path": "/etc/krakend/symmetric-key.json", "disable_jwk_security": True, "roles_key": "role",
       "propagate_claims": [["sub", "X-User-ID"], ["role", "X-User-Role"]]}
sd = os.path.join(ROOT, "gateway", "security"); os.makedirs(sd, exist_ok=True)
json.dump({"_catatan": "Pengaturan JWT bersama. Aturan per rute ada di security/<domain>.json (fail-closed di build_krakend.py).", "jwt": jwt},
          open(os.path.join(sd, "base.json"), "w", encoding="utf-8"), indent=2, ensure_ascii=False)
for name in ["gateway", "identity", "catalog", "inventory", "order"]:
    rp = os.path.join(ROOT, "gateway", "routes", name + ".json")
    keys = [f'{e["method"]} {e["endpoint"]}' for e in json.load(open(rp, encoding="utf-8"))["endpoints"]]
    json.dump({"rules": {k: rules[k] for k in keys}}, open(os.path.join(sd, name + ".json"), "w", encoding="utf-8"), indent=2, ensure_ascii=False)
from collections import Counter
print("[OK]", len(rules), "aturan", dict(Counter(r["zone"] for r in rules.values())))
