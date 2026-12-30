"""Drives an installed Berth through the demo projects and takes the pictures.

WebKitGTK has no remote control of its own, so this finds buttons and texts in
the accessibility tree (AT-SPI), as a screen reader does, waits for them, and
clicks them with xdotool. prepare.sh sets up what Berth shows; run.sh starts
the display and this script.
"""

import faulthandler
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, GLib  # noqa: E402

OUT = sys.argv[1]
DEBUG = os.path.join(OUT, "debug")
PROJECTS = os.path.expanduser("~/projects")
WIDTH, HEIGHT = 1280, 800
# An empty part of the header, away from anything that reacts to the pointer.
NEUTRAL = (760, 26)


def run(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE).stdout.strip()


def compose(project, *args):
    return ["docker", "compose", "--project-directory", f"{PROJECTS}/{project}", "--progress", "quiet", *args]


class Node:
    """An element of the page: its text and its place on the screen.

    The role is for the dumps only: WebKitGTK 2.50 and the AT-SPI of 22.04
    number the newer roles differently, so a link reads as a form.
    """

    def __init__(self, acc, depth):
        self.acc = acc
        self.depth = depth
        self.role = acc.get_role_name() or ""
        self.text = " ".join((acc.get_name() or own_text(acc)).split())

    @property
    def box(self):
        r = self.acc.get_extents(Atspi.CoordType.SCREEN)
        return r.x, r.y, r.width, r.height

    @property
    def centre(self):
        x, y, w, h = self.box
        return x + w // 2, y + h // 2

    @property
    def visible(self):
        x, y = self.centre
        _, _, w, h = self.box
        return w > 0 and h > 0 and 0 <= x < WIDTH and 0 <= y < HEIGHT


def own_text(acc):
    try:
        if not acc.get_text_iface():
            return ""
        return Atspi.Text.get_text(acc, 0, Atspi.Text.get_character_count(acc)) or ""
    except GLib.Error:
        return ""


def nodes():
    """Everything Berth shows, read anew; what goes away meanwhile is left out."""

    def walk(acc, depth):
        try:
            yield Node(acc, depth)
            children = [acc.get_child_at_index(i) for i in range(acc.get_child_count())]
        except GLib.Error:
            return
        for child in children:
            if child is not None:
                yield from walk(child, depth + 1)

    # A call that never returns ends the script, and says where it was.
    faulthandler.dump_traceback_later(120, exit=True)
    desktop = Atspi.get_desktop(0)
    for i in range(desktop.get_child_count()):
        app = desktop.get_child_at_index(i)
        if app is not None and (app.get_name() or "").lower() == "berth":
            # What the last walk read is out of date.
            app.clear_cache()
            yield from walk(app, 0)


def wait(what, check, timeout=30.0):
    """Returns the first true result of check, or fails after timeout."""
    end = time.monotonic() + timeout
    while True:
        try:
            result = check()
        except GLib.Error:
            result = None
        if result:
            return result
        if time.monotonic() > end:
            raise TimeoutError(f"no {what} after {timeout:.0f} s")
        time.sleep(0.25)


def wait_text(text, timeout=30.0):
    return wait(f"text {text!r}", lambda: next((n for n in nodes() if text in n.text and n.visible), None), timeout)


def control(name, beside=None, prefix=False):
    """The control called name; with several, the one on the line of beside, or the first."""

    def check():
        found = [
            n
            for n in nodes()
            if (n.text.startswith(name) if prefix else n.text == name) and n.visible
        ]
        if not found:
            return None
        if beside is None:
            return found[0]
        y = control(beside).centre[1]
        return min(found, key=lambda n: abs(n.centre[1] - y))

    return wait(f"control {name!r}", check)


def click_at(x, y):
    run("xdotool", "mousemove", str(x), str(y), "click", "1")
    # Off the control again, so that nothing stays highlighted.
    run("xdotool", "mousemove", *map(str, NEUTRAL))


def click(name, **kw):
    click_at(*control(name, **kw).centre)


def key(name):
    run("xdotool", "key", name)


def capture(path):
    run("import", "-window", "root", "-strip", path)


def dump(name):
    with open(os.path.join(DEBUG, f"{name}.txt"), "w", encoding="utf-8") as f:
        for n in nodes():
            try:
                f.write(f"{'  ' * n.depth}{n.role} {n.text!r} {n.box}\n")
            except GLib.Error:
                pass


def shoot(name):
    # The page has time to finish its transitions.
    time.sleep(1.5)
    capture(os.path.join(OUT, f"{name}.png"))
    dump(name)
    print(f"took {name}", flush=True)


def inspect(container, fmt):
    r = subprocess.run(["docker", "inspect", "-f", fmt, container], text=True, capture_output=True)
    return r.stdout.strip()


def start():
    log = open(os.path.join(DEBUG, "berth.log"), "w")
    berth = subprocess.Popen(["berth"], stdout=log, stderr=log, env={**os.environ, "BERTH_NO_UPDATE_CHECK": "1"})
    wait("Berth window", lambda: subprocess.run(
        ["xdotool", "search", "--onlyvisible", "--name", "^Berth$"], capture_output=True).stdout)
    # The page has to load before it can be asked for its elements.
    time.sleep(5)
    wait_text("Docker Engine")
    return berth


def winter_off():
    version = run("berth", "--version").split()[1]
    click(f"Berth {version}")
    click("Winter look")
    click_at(*NEUTRAL)


def dependencies():
    click("Projects")
    click("More actions for shop")
    click("Dependencies")
    wait_text("Dependencies · shop")
    wait_text("no container")
    # Takes the focus ring off the Close button.
    click("Dependencies · shop")
    up = subprocess.Popen(compose("shop", "up", "-d"))
    wait_text("waiting for health")
    wait_text("completed (exit 0)")
    shoot("dependencies")
    if up.wait() != 0:
        raise RuntimeError("docker compose up of shop failed")
    click("Close")


def bring_up():
    """What the other pictures show, done so that each step is a notification."""
    # Left over from a project that is gone.
    run("docker", "run", "--rm", "-v", "wiki_pages:/data", "alpine:3.20",
        "sh", "-c", "head -c 3500000 /dev/zero > /data/pages.db")
    click("Projects")
    click("Folder")
    click("Build & Run", beside="More actions for thumbnails")
    wait_text("Done", 120)
    click("Close")
    print("built thumbnails", flush=True)
    run("docker", "update", "--cpus", "0.25", "thumbnails-app-1")

    run(*compose("warehouse", "up", "-d"))
    wait("failed importer", lambda: inspect("warehouse-importer-1", "{{.State.Status}}") == "exited")
    wait("unhealthy scheduler", lambda: inspect("warehouse-scheduler-1", "{{.State.Health.Status}}") == "unhealthy", 60)

    click("Containers")
    click("Notifications", prefix=True)
    for text in ("warehouse-scheduler-1 is unhealthy", "warehouse-importer-1 failed", "warehouse: 3 containers",
                 "thumbnails: built and started", "shop: "):
        wait_text(text, 45)
    # After its project's entry, which would wait for it to start.
    run(*compose("shop", "--profile", "jobs", "create", "worker"))
    # They are read now, so the bell has no badge in the other pictures.
    click_at(*NEUTRAL)
    # The messages in the corner go after 6 s.
    time.sleep(7)


def open_containers():
    click("Containers")
    # The tooltip of its CPU. The cell itself reads 25% or 26%.
    wait_text("Near its limit: 0.25 of 0.25 cores")
    # The uptimes are those of the last visit until the next stats, every 5 s.
    time.sleep(6)


def group_menu():
    open_containers()
    click("More actions for shop")
    wait_text("Storefront")
    shoot("group-menu")
    click("Hide stopped")


def containers():
    open_containers()
    control("Show 2 stopped containers of shop")
    shoot("containers")


def notifications():
    open_containers()
    click("Notifications", prefix=True)
    wait_text("Desktop notifications")
    shoot("notifications")
    click_at(*NEUTRAL)


def details_logs():
    click("Containers")
    click("shop-api-1")
    wait_text("Export .log")
    # The CPU line fills up while the screen is open.
    time.sleep(45)
    shoot("details-logs")


def project_logs():
    click("Containers")
    click("More actions for shop")
    click("Logs")
    wait_text("Export saves the whole logs of the services shown")
    # Visitors, so that web writes between the lines of api.
    for path in ("/", "/", "/favicon.ico", "/", "/robots.txt", "/", "/", "/favicon.ico"):
        request = urllib.request.Request(f"http://localhost:8080{path}", headers={"User-Agent": "Mozilla/5.0"})
        try:
            urllib.request.urlopen(request, timeout=5).close()
        except urllib.error.HTTPError:
            pass  # The page is not there; web logs that too.
        time.sleep(2)
    shoot("project-logs")
    # Gives the notifications an entry that leads to the file.
    click("Export .log")
    wait_text("Saved to")
    # Its message in the corner goes after 6 s.
    time.sleep(7)


def projects():
    click("Projects")
    wait_text("wiki-search")
    shoot("projects")


def build_run():
    click("Projects")
    click("Open…")
    dialog = wait("file dialog", lambda: subprocess.run(
        ["xdotool", "search", "--onlyvisible", "--name", "Open|Dockerfile|compose"], text=True, capture_output=True).stdout.split())
    run("xdotool", "windowfocus", "--sync", dialog[-1])
    # A slash opens the dialog's field for a path, which loses keys until it is there.
    key("slash")
    time.sleep(1)
    run("xdotool", "type", "--delay", "30", f"{PROJECTS}/shop/services/proxy/Dockerfile".removeprefix("/"))
    time.sleep(1)
    capture(os.path.join(DEBUG, "file-dialog.png"))
    key("Return")
    wait_text("Run a Dockerfile")
    click("Advanced")
    click("Use ", prefix=True)
    wait_text("PAYMENTS_API_KEY")
    shoot("build-run")
    # Not with Escape: after a key the page shows where the focus is.
    form = control("Run a Dockerfile").centre
    run("xdotool", "mousemove", *map(str, form), "click", "--repeat", "30", "5")
    click("Cancel")


def images():
    click("Images")
    wait_text(" images · ")
    shoot("images")


def volumes():
    click("Volumes")
    # Sizes take Docker a moment.
    wait_text("Remove unused · ")
    shoot("volumes")


def main():
    os.makedirs(DEBUG, exist_ok=True)
    berth = start()
    failed = []
    # A step that fails leaves its picture out and the rest goes on, so that
    # one run shows all that is wrong.
    # The lists come last, when their containers have run for a few minutes.
    for step in (winter_off, dependencies, bring_up, details_logs, project_logs, projects, build_run, images, volumes,
                 group_menu, containers, notifications):
        try:
            step()
        except Exception as err:  # noqa: BLE001
            print(f"::error::{step.__name__}: {err}", flush=True)
            failed.append(step.__name__)
            capture(os.path.join(DEBUG, f"failed-{step.__name__}.png"))
            dump(f"failed-{step.__name__}")
            key("Escape")
    berth.terminate()
    sys.exit(1 if failed else 0)


main()
