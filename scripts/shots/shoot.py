#!/usr/bin/env python3
"""Screenshots of the window's page, without a desktop (make shots).

Runs inside the parkland-shots image under xvfb-run: serves the page's
assets/ with runtime.js standing in for the Wails runtime, loads each shot
in a WebKitGTK 6 web view and saves what it shows as a PNG.

  shoot.py ASSETS DATA OUT SHOTS.json [APPDIR...]

DATA holds sets of --dump output, one directory each (list.json and one
<key with / as _>.json per page), APPDIR are
Flatpak app directories (…/flatpak/app) to take icons from, read-only.
SHOTS.json is a list of {"name", "data", "lang", "start", "dark", "js",
"width", "height"}: data is the set (default host), start is a row key, "global", "settings" or "intro"; js runs on the page
before the picture is taken (to open a section, a dialog, scroll).
"""
import base64
import functools
import glob
import http.server
import json
import os
import sys
import threading
import urllib.parse

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import Gio, GLib, Gtk, WebKit  # noqa: E402

ASSETS, DATA, OUT, SHOTS = sys.argv[1:5]
APPDIRS = sys.argv[5:]
HERE = os.path.dirname(os.path.abspath(__file__))


def icon(app_id):
    """The app's exported icon as a data: URL, the largest PNG or the SVG."""
    best = None
    for d in APPDIRS:
        root = os.path.join(d, app_id, "current", "active", "export", "share", "icons", "hicolor")
        svg = glob.glob(os.path.join(root, "scalable", "apps", app_id + ".svg"))
        if svg:
            best = ("image/svg+xml", svg[0])
            break
        sizes = []
        for p in glob.glob(os.path.join(root, "*", "apps", app_id + ".png")):
            try:
                sizes.append((int(p.split(os.sep)[-3].split("x")[0]), p))
            except ValueError:
                pass
        if sizes:
            best = ("image/png", max(sizes)[1])
            break
    if not best:
        return None
    with open(best[1], "rb") as f:
        return "data:%s;base64,%s" % (best[0], base64.b64encode(f.read()).decode())


class Handler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send_file(self, path, ctype):
        try:
            with open(path, "rb") as f:
                body = f.read()
        except OSError:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        path = urllib.parse.urlparse(self.path).path
        types = {".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".svg": "image/svg+xml",
                 ".json": "application/json"}
        if path == "/wails/runtime.js":
            return self.send_file(os.path.join(HERE, "runtime.js"), types[".js"])
        if path.startswith("/data/"):
            parts = path.split("/")
            if len(parts) != 4 or parts[2].startswith("."):
                return self.send_error(404)
            return self.send_file(os.path.join(DATA, parts[2], os.path.basename(parts[3])), types[".json"])
        if path.startswith("/icon/"):
            u = icon(urllib.parse.unquote(path[6:]))
            if not u:
                return self.send_error(404)
            body = u.encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        name = os.path.basename(path) or "index.html"
        ext = os.path.splitext(name)[1]
        return self.send_file(os.path.join(ASSETS, name), types.get(ext, "application/octet-stream"))


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
threading.Thread(target=server.serve_forever, daemon=True).start()
PORT = server.server_address[1]

with open(SHOTS) as f:
    shots = json.load(f)
os.makedirs(OUT, exist_ok=True)
# No application id: nothing is registered on a session bus (there is none).
app = Gtk.Application(flags=Gio.ApplicationFlags.NON_UNIQUE)
failed = []


def run(window, view, i):
    if i == len(shots):
        app.quit()
        return
    s = shots[i]
    Gtk.Settings.get_default().props.gtk_application_prefer_dark_theme = bool(s.get("dark"))
    window.set_default_size(s.get("width", 1180), s.get("height", 780))
    qs = urllib.parse.urlencode({"data": s.get("data", "host"), "lang": s.get("lang", "zh"),
                                 "start": s.get("start", "")})
    view.load_uri("http://127.0.0.1:%d/index.html?%s" % (PORT, qs))

    def snap():
        def done(v, res):
            try:
                v.get_snapshot_finish(res).save_to_png(os.path.join(OUT, s["name"] + ".png"))
                print("shot", s["name"])
            except GLib.Error as e:
                failed.append(s["name"])
                print("FAILED", s["name"], e.message, file=sys.stderr)
            run(window, view, i + 1)
        view.get_snapshot(WebKit.SnapshotRegion.VISIBLE, WebKit.SnapshotOptions.NONE, None, done)
        return False

    def after_js():
        GLib.timeout_add(600, snap)
        return False

    def ready():
        js = s.get("js")
        if js:
            view.evaluate_javascript(js, -1, None, None, None, lambda *a: after_js())
        else:
            after_js()
        return False

    GLib.timeout_add(1500, ready)


def watchdog():
    print("FAILED: no picture after 60 s, giving up", file=sys.stderr)
    os._exit(2)


def activate(a):
    GLib.timeout_add_seconds(60 * max(1, len(shots)), watchdog)
    window = Gtk.ApplicationWindow(application=a)
    view = WebKit.WebView()
    view.get_settings().set_enable_developer_extras(True)
    window.set_child(view)
    window.present()
    run(window, view, 0)


app.connect("activate", activate)
app.run([])
sys.exit(1 if failed else 0)
