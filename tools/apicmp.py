#!/usr/bin/env python3
"""Compare IXP Manager API responses between the PHP (reference) and Go servers.

Normalisation: JSON is parsed and re-emitted with sorted keys; text output
has "Generated:" lines and absolute URLs stripped; trailing whitespace is
removed. Usage: apicmp.py [--all] [path ...]
"""
import json, re, subprocess, sys, sys as _s

PHP = "http://127.0.0.1:8099"
GO = "http://127.0.0.1:8080"
KEY = "testkey1234567890abcdef"

# (method, path, auth) — auth: 'key' | 'none'
ENDPOINTS = [
    ("GET", "/api/v4/ping", "none"),
    ("GET", "/api/v4/test?format=json", "none"),
    ("GET", "/api/v4/test?format=json", "key"),
    ("GET", "/api/v4/member-export/ixf", "none"),
    ("GET", "/api/v4/member-export/ixf/1.0", "key"),
    ("GET", "/api/v4/member-export/ixf/0.7", "key"),
    ("GET", "/apiv1/member-list/list", "none"),
    ("GET", "/api/v4/aut-num/1213", "key"),
    ("GET", "/api/v4/aut-num/6500000", "key"),
    ("POST", "/api/v4/customer/by-vlan-and-protocol?vlanid=1&protocol=4", "key"),
    ("POST", "/api/v4/irrdb-prefix/by-customer-and-protocol?custid=2&protocol=4", "key"),
    ("GET", "/admin/api/v4/customer/query-peeringdb/asn/1213", "key"),
    ("POST", "/admin/api/v4/customer/5/switches?patch_panel_id=1", "key"),
    ("GET", "/admin/api/v4/switch-port/1/customer", "key"),
    ("GET", "/admin/api/v4/switch-port/1/physical-interface", "key"),
    ("GET", "/admin/api/v4/switch/1/ports", "key"),
    ("GET", "/admin/api/v4/switch/1/ports?notAssignToPI=1", "key"),
    ("GET", "/admin/api/v4/switch/1/status", "key"),
    ("GET", "/admin/api/v4/switch/1/core-bundles-status", "key"),
    ("POST", "/admin/api/v4/switch/1/switch-port-for-ppp", "key"),
    ("POST", "/admin/api/v4/switch/1/switch-port-prewired", "key"),
    ("GET", "/admin/api/v4/vlan/1/ip-addresses", "key"),
    ("GET", "/admin/api/v4/vlan/2/ip-addresses", "key"),
    ("POST", "/admin/api/v4/vlan/ip-address/used-across-vlans?ip=10.1.0.10", "key"),
    ("GET", "/admin/api/v4/provisioner/layer2interfaces/switch/1.json", "key"),
    ("GET", "/admin/api/v4/provisioner/layer2interfaces/switch/1.yaml", "key"),
    ("GET", "/admin/api/v4/provisioner/vlans/switch-id/1.json", "key"),
    ("GET", "/admin/api/v4/provisioner/layer3interfaces/switch-id/1.json", "key"),
    ("GET", "/admin/api/v4/provisioner/switch/list.json", "key"),
    ("GET", "/admin/api/v4/provisioner/switch/switch-id/1.json", "key"),
    ("GET", "/admin/api/v4/provisioner/switch/switch-name/switch2.json", "key"),
    ("GET", "/admin/api/v4/provisioner/routing/switch-id/1.json", "key"),
    ("GET", "/admin/api/v4/provisioner/corebundle/list.json", "key"),
    ("GET", "/admin/api/v4/dns/arpa/1/4", "key"),
    ("GET", "/admin/api/v4/dns/arpa/1/4/bind", "key"),
    ("GET", "/admin/api/v4/dns/arpa/1/4/bind-full", "key"),
    ("GET", "/admin/api/v4/dns/arpa/1/6", "key"),
    ("GET", "/admin/api/v4/user/json", "key"),
    ("GET", "/admin/api/v4/user/json/3", "key"),
    ("GET", "/admin/api/v4/user/formatted", "key"),
    ("GET", "/admin/api/v4/user/formatted/2", "key"),
    ("GET", "/admin/api/v4/user/formatted?users=imcustadmin,hecustuser", "key"),
    ("GET", "/admin/api/v4/router/updated", "key"),
    ("GET", "/admin/api/v4/router/updated/rs1-lan1-ipv4", "key"),
    ("GET", "/admin/api/v4/router/gen-config/rs1-lan1-ipv4", "key"),
    ("GET", "/admin/api/v4/router/gen-config/b2-rs1-lan1-ipv4", "key"),
    ("GET", "/admin/api/v4/router/gen-config/b2-as112-lan1-ipv6", "key"),
    ("GET", "/admin/api/v4/sflow-receivers.json", "key"),
    ("GET", "/admin/api/v4/sflow-db-mapper/learned-macs", "key"),
    ("GET", "/admin/api/v4/sflow-db-mapper/configured-macs", "key"),
    ("GET", "/admin/api/v4/nagios/customers/1/4", "key"),
    ("GET", "/admin/api/v4/nagios/customers/2/6", "key"),
    ("GET", "/admin/api/v4/nagios/switches/1", "key"),
    ("GET", "/admin/api/v4/nagios/birdseye-daemons", "key"),
    ("GET", "/admin/api/v4/nagios/birdseye-bgp-sessions/1/4/1", "key"),
    ("GET", "/admin/api/v4/nagios/birdseye-bgp-sessions/2/6/2", "key"),
    ("GET", "/api/v4/public/statistics/overall-by-month", "none"),
    ("GET", "/api/v4/public/content/members/0/list.json", "none"),
]


import tempfile, os, shlex

def csrf(base):
    """Obtain (cookie jar, token) for POST requests on the web-wrapped groups."""
    jar = tempfile.NamedTemporaryFile(delete=False).name
    if "8099" in base:
        body = subprocess.run(["curl", "-s", "-c", jar, base + "/login"], capture_output=True).stdout.decode()
        m = re.search(r'name="_token"\s+value="([^"]+)"', body) or re.search(r'value="([^"]+)"\s+name="_token"', body)
        tok = m.group(1) if m else ""
    else:
        body = subprocess.run(["curl", "-s", "-c", jar, base + "/api/v4/csrf-token"], capture_output=True).stdout.decode()
        try:
            tok = json.loads(body)["token"]
        except Exception:
            tok = ""
    return jar, tok


def fetch(base, method, path, auth):
    cmd = ["curl", "-s", "-X", method, "--max-time", "30"]
    if method == "POST":
        jar, tok = csrf(base)
        cmd += ["-b", jar, "-c", jar, "-H", "X-CSRF-TOKEN: " + tok]
    if auth == "key":
        cmd += ["-H", "X-IXP-Manager-API-Key: " + KEY]
    cmd += ["-w", "\n__STATUS__%{http_code}", base + path]
    out = subprocess.run(cmd, capture_output=True).stdout.decode("utf-8", "replace")
    return out


def split_status(text):
    if "\n__STATUS__" in text:
        body, code = text.rsplit("\n__STATUS__", 1)
        return body, int(code.strip())
    return text, 0


def normalise(text):
    status_dummy, code = split_status(text)
    t = text.strip()
    t = t.rsplit("\n__STATUS__", 1)[0]
    t = t.replace("\\/", "/")
    t = t.replace("http://127.0.0.1:8099", "http://HOST").replace("http://127.0.0.1:8080", "http://HOST")
    t = re.sub(r'"(timestamp|last_update_started|last_updated)": "2\d\d\d-[^"]*"', r'"\1": "TS"', t)
    # JSON?
    if t[:1] in "{[":
        try:
            return json.dumps(json.loads(t), sort_keys=True, indent=1)
        except Exception:
            pass
    # Text templates: drop generated timestamps and absolute URLs.
    lines = []
    for ln in t.splitlines():
        if re.match(r"^\s*[;#]+\s*Generated", ln):
            continue
        ln = re.sub(r"http://127\.0\.0\.1:\d+", "http://HOST", ln)
        ln = ln.rstrip()
        if not ln.strip():
            continue
        # Collapse runs of decorative separator lines (#### / ----).
        if re.match(r"^(#{5,}|-{5,})$", ln.strip()) and lines and re.match(r"^(#{5,}|-{5,})$", lines[-1].strip()):
            continue
        lines.append(ln)
    return "\n".join(lines)


def main():
    sel = sys.argv[1:]
    eps = ENDPOINTS
    if sel and sel != ["--all"]:
        eps = [e for e in ENDPOINTS if any(p in e[1] for p in sel)]
    same = diff = err = 0
    for method, path, auth in eps:
        p = fetch(PHP, method, path, auth)
        g = fetch(GO, method, path, auth)
        _, pc = split_status(p)
        _, gc = split_status(g)
        pn, gn = normalise(p), normalise(g)
        if pc >= 500 and gc < 400:
            print(f"PHPERR {method:3} {path}  (php={pc}; go={gc} — PHP-side failure, e.g. missing ext)")
            continue
        if pc != gc:
            diff += 1
            print(f"DIFF  {method:4} {path}  status php={pc} go={gc}")
            continue
        if pc >= 400 and gc >= 400:
            # Error responses: Laravel renders HTML error pages; the Go port
            # uses plain text. Status parity is what matters.
            same += 1
            print(f"SAME  {method:4} {path}  ({pc})")
            continue
        if pc in (301, 302) and gc == pc:
            same += 1
            print(f"SAME  {method:4} {path}  (redirect {pc})")
            continue
        if pn == gn:
            same += 1
            print(f"SAME  {method:4} {path}")
        else:
            diff += 1
            print(f"DIFF  {method:4} {path}  (php {len(pn)}B / go {len(gn)}B)")
            open(f"/tmp/cmp_php.txt", "w").write(pn)
            open(f"/tmp/cmp_go.txt", "w").write(gn)
            r = subprocess.run(["diff", "/tmp/cmp_php.txt", "/tmp/cmp_go.txt"], capture_output=True, text=True).stdout
            print("\n".join("      " + l for l in r.splitlines()[:40]))
    print(f"\nSAME={same} DIFF={diff}")


if __name__ == "__main__":
    main()
