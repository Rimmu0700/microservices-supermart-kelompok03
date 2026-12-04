#!/usr/bin/env python3
"""
gen_jwk.py - membuat gateway/symmetric-key.json (JWK simetris HS256) dari JWT_SECRET, tanpa menaruh rahasia di Git.
  python3 gateway/gen_jwk.py            # membaca JWT_SECRET dari lingkungan, atau dari ./.env
Berkas hasil di-mount read-only ke KrakenD (/etc/krakend/symmetric-key.json) dan masuk .gitignore.
"""
import base64, json, os, re
ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
secret = os.environ.get("JWT_SECRET")
if not secret and os.path.exists(os.path.join(ROOT, ".env")):
    m = re.search(r"^JWT_SECRET=(.+)$", open(os.path.join(ROOT, ".env"), encoding="utf-8").read(), re.M)
    secret = m.group(1).strip() if m else None
if not secret:
    raise SystemExit("JWT_SECRET tidak ditemukan (isi .env atau variabel lingkungan)")
k = base64.urlsafe_b64encode(secret.encode()).rstrip(b"=").decode()
out = os.path.join(ROOT, "gateway", "symmetric-key.json")
json.dump({"keys": [{"kty": "oct", "alg": "HS256", "use": "sig", "k": k}]}, open(out, "w"), indent=2); open(out, "a").write("\n")
print("[OK] gateway/symmetric-key.json dibuat dari JWT_SECRET")
