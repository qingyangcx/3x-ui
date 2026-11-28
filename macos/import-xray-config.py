#!/usr/bin/env python3
"""Import inbounds from a standalone Xray config.json into a running 3x-ui panel.

Reads the config read-only, logs in to the panel's REST API and creates one
panel inbound per selected source inbound with the same protocol, clients
(id/email/flow), stream settings, decryption and listen address.
Secrets are never printed: dry-run output masks ids, passwords, keys, seeds,
shortIds and the WebSocket/HTTP path (first 2 chars + ****), and the final
report shows email + sha256(id)[:12] per client.  Python 3.9+, stdlib only.
"""
import argparse
import getpass
import hashlib
import http.cookiejar
import json
import os
import secrets
import ssl
import sys
import urllib.error
import urllib.parse
import urllib.request

# The ws/httpupgrade/xhttp path is a shared secret when the server is fronted
# by a tunnel, so it is masked like a key.
SECRET_KEYS = {"id", "password", "pass", "key", "privateKey", "secret", "psk", "auth", "preSharedKey",
               "path", "shortIds", "shortId", "seed", "mldsa65Seed", "subId"}


def mask(value):
    text = str(value)
    return text[:2] + "****" if len(text) > 2 else "****"


def masked_value(value):
    if isinstance(value, str):
        return mask(value) if value else value
    if isinstance(value, list):
        return [masked_value(v) for v in value]
    return value


def masked_copy(obj):
    if isinstance(obj, dict):
        return {k: (masked_value(v) if k in SECRET_KEYS else masked_copy(v)) for k, v in obj.items()}
    if isinstance(obj, list):
        return [masked_copy(v) for v in obj]
    return obj


def client_secret(protocol, client):
    if protocol in ("trojan", "masque"):
        return client.get("password", "")
    if protocol == "hysteria":
        return client.get("auth", "")
    return client.get("id", "")


def digest(value):
    return hashlib.sha256(value.encode()).hexdigest()[:12]


class Panel:
    def __init__(self, base_url, web_base_path, insecure):
        self.base = base_url.rstrip("/") + web_base_path
        self.jar = http.cookiejar.CookieJar()
        handlers = [urllib.request.HTTPCookieProcessor(self.jar)]
        if insecure:
            ctx = ssl.create_default_context()
            ctx.check_hostname = False
            ctx.verify_mode = ssl.CERT_NONE
            handlers.append(urllib.request.HTTPSHandler(context=ctx))
        self.opener = urllib.request.build_opener(*handlers)
        self.csrf = ""

    def request(self, method, path, body=None):
        url = self.base + path.lstrip("/")
        data = None
        headers = {"Accept": "application/json"}
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        if self.csrf:
            headers["X-CSRF-Token"] = self.csrf
        req = urllib.request.Request(url, data=data, method=method, headers=headers)
        try:
            with self.opener.open(req, timeout=30) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as err:
            raise SystemExit(f"{method} {path}: HTTP {err.code} {err.reason}") from None
        except urllib.error.URLError as err:
            raise SystemExit(f"{method} {path}: {err.reason}") from None
        try:
            return json.loads(raw)
        except ValueError:
            raise SystemExit(f"{method} {path}: non-JSON response (wrong base URL or web base path?)") from None

    def refresh_csrf(self):
        reply = self.request("GET", "csrf-token")
        if not reply.get("success"):
            raise SystemExit("csrf-token: " + str(reply.get("msg")))
        self.csrf = reply["obj"]

    def login(self, username, password, two_factor):
        self.refresh_csrf()
        form = {"username": username, "password": password}
        if two_factor:
            form["twoFactorCode"] = two_factor
        reply = self.request("POST", "login", form)
        if not reply.get("success"):
            raise SystemExit("login failed: " + str(reply.get("msg")))
        self.refresh_csrf()

    def inbounds(self):
        reply = self.request("GET", "panel/api/inbounds/list")
        if not reply.get("success"):
            raise SystemExit("inbound list: " + str(reply.get("msg")))
        return reply.get("obj") or []

    def add_inbound(self, payload):
        return self.request("POST", "panel/api/inbounds/add", payload)

    def delete_inbound(self, inbound_id):
        return self.request("POST", f"panel/api/inbounds/del/{inbound_id}")


def load_json_field(value):
    if isinstance(value, str):
        return json.loads(value) if value.strip() else {}
    return value or {}


def select_inbounds(config, args):
    inbounds = config.get("inbounds") or []
    chosen = []
    for index, inbound in enumerate(inbounds):
        stream = inbound.get("streamSettings") or {}
        network = stream.get("network", "tcp")
        protocol = inbound.get("protocol", "")
        if args.tag:
            if inbound.get("tag") in args.tag:
                chosen.append(inbound)
            continue
        if args.index is not None:
            if index == args.index:
                chosen.append(inbound)
            continue
        if protocol == args.protocol and (args.network == "any" or network == args.network):
            chosen.append(inbound)
    return chosen


def build_payload(src, args, generated):
    protocol = src["protocol"]
    settings = dict(src.get("settings") or {})
    src_clients = settings.pop("clients", None) or []
    clients = []
    for client in src_clients:
        out = dict(client)
        if not out.get("email"):
            out["email"] = f"imported-{digest(client_secret(protocol, client) or secrets.token_hex(4))[:8]}"
            generated.append(out["email"])
        out.setdefault("flow", "")
        out.update({"enable": True, "limitIp": 0, "totalGB": 0, "expiryTime": 0,
                    "tgId": 0, "subId": secrets.token_hex(8), "comment": "", "reset": 0})
        clients.append(out)
    settings["clients"] = clients
    if protocol == "vless":
        settings.setdefault("decryption", "none")
    stream = src.get("streamSettings") or {}
    network = stream.get("network", "tcp")
    port = args.port if args.port else src.get("port")
    remark = args.remark or src.get("tag") or f"{protocol}-{network}-{port}"
    listen = src.get("listen", "") if args.listen is None else args.listen
    sniffing = src.get("sniffing") or {"enabled": False, "destOverride": []}
    return {
        "enable": not args.disabled,
        "remark": remark,
        "listen": listen,
        "port": int(port),
        "protocol": protocol,
        "expiryTime": 0,
        "total": 0,
        "up": 0,
        "down": 0,
        "settings": settings,
        "streamSettings": stream,
        "sniffing": sniffing,
    }


def existing_matches(existing, payload):
    return [e for e in existing if e.get("port") == payload["port"] or e.get("remark") == payload["remark"]]


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--config", default="/opt/homebrew/etc/xray/config.json", help="Xray config.json (read-only)")
    ap.add_argument("--base-url", default=os.environ.get("XUI_BASE_URL", "http://127.0.0.1:2053"),
                    help="panel URL, env XUI_BASE_URL")
    ap.add_argument("--web-base-path", default=os.environ.get("XUI_WEB_BASE_PATH", "/"),
                    help="panel web base path, env XUI_WEB_BASE_PATH")
    ap.add_argument("--username", default=os.environ.get("XUI_USERNAME"), help="env XUI_USERNAME")
    ap.add_argument("--password", default=os.environ.get("XUI_PASSWORD"), help="env XUI_PASSWORD (prompted if unset)")
    ap.add_argument("--two-factor", default=os.environ.get("XUI_TWO_FACTOR"), help="TOTP code if 2FA is enabled")
    ap.add_argument("--insecure", action="store_true", help="skip TLS certificate verification")
    sel = ap.add_argument_group("source selection (default: --protocol vless --network ws)")
    sel.add_argument("--tag", action="append", help="select source inbound(s) by tag (repeatable)")
    sel.add_argument("--index", type=int, help="select the N-th inbound (0-based)")
    sel.add_argument("--protocol", default="vless")
    sel.add_argument("--network", default="ws", help="streamSettings.network to match, or 'any'")
    out = ap.add_argument_group("target overrides (apply to a single selected inbound)")
    out.add_argument("--listen", help="override listen address, e.g. 127.0.0.1")
    out.add_argument("--port", type=int, help="override port, e.g. 20000")
    out.add_argument("--remark", help="override remark (default: source tag)")
    out.add_argument("--disabled", action="store_true", help="create the inbound disabled")
    ap.add_argument("--replace", action="store_true", help="delete an existing inbound with the same port/remark first")
    ap.add_argument("--dry-run", action="store_true", help="print the planned inbound (secrets masked) and exit")
    args = ap.parse_args()

    web_base_path = "/" + args.web_base_path.strip("/")
    web_base_path = web_base_path if web_base_path.endswith("/") else web_base_path + "/"

    with open(args.config, "r", encoding="utf-8") as fh:
        config = json.load(fh)
    sources = select_inbounds(config, args)
    if not sources:
        raise SystemExit("no source inbound matched; use --tag/--index or --protocol/--network")
    if len(sources) > 1 and (args.port or args.remark or args.listen is not None):
        raise SystemExit(f"{len(sources)} inbounds matched; --port/--remark/--listen need exactly one (use --tag)")

    generated = []
    payloads = [build_payload(src, args, generated) for src in sources]
    for payload in payloads:
        stream = payload["streamSettings"]
        if stream.get("security") == "tls":
            print(f"note: {payload['remark']} uses TLS; the panel's Xray must be able to read its certificate files",
                  file=sys.stderr)
    if generated:
        print("note: generated emails for clients without one: " + ", ".join(generated), file=sys.stderr)

    if args.dry_run:
        for payload in payloads:
            print(json.dumps(masked_copy(payload), indent=2, ensure_ascii=False))
        report(payloads)
        return

    if not args.username:
        raise SystemExit("--username (or XUI_USERNAME) is required")
    password = args.password or getpass.getpass("panel password: ")
    panel = Panel(args.base_url, web_base_path, args.insecure)
    panel.login(args.username, password, args.two_factor)
    existing = panel.inbounds()

    for payload in payloads:
        clashes = existing_matches(existing, payload)
        if clashes and not args.replace:
            names = ", ".join(f"#{e.get('id')} {e.get('remark')!r} port {e.get('port')}" for e in clashes)
            print(f"skip {payload['remark']!r} port {payload['port']}: already present ({names}); use --replace")
            continue
        for clash in clashes:
            reply = panel.delete_inbound(clash["id"])
            if not reply.get("success"):
                raise SystemExit(f"delete inbound #{clash['id']}: {reply.get('msg')}")
            print(f"deleted existing inbound #{clash['id']} {clash.get('remark')!r}")
        reply = panel.add_inbound(payload)
        if not reply.get("success"):
            raise SystemExit(f"add inbound {payload['remark']!r}: {reply.get('msg')}")
        created = reply.get("obj") or {}
        print(f"created inbound #{created.get('id')} {payload['remark']!r} "
              f"{payload['protocol']}/{payload['streamSettings'].get('network', 'tcp')} "
              f"listen={payload['listen'] or '*'} port={payload['port']}")
    report(payloads)


def report(payloads):
    print("clients (email  sha256(id)[:12]):")
    for payload in payloads:
        for client in payload["settings"].get("clients", []):
            print(f"  {client['email']}  {digest(client_secret(payload['protocol'], client))}")


if __name__ == "__main__":
    main()
