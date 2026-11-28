#!/usr/bin/env python3
"""org.kde.StatusNotifierWatcher host for the desktop bench and the release gate.

A bare X session (Xvfb + dbus-run-session) has no tray host, so Wails' GTK backend
cannot register its StatusNotifierItem and the tray never exists. This claims the
watcher name and acknowledges RegisterStatusNotifierItem, which is the whole of what a
StatusNotifier host must do for the tray to register: the desktop's own code then runs
its real path.

Prints one line per registered item and one on exit. `--timeout SECONDS` ends it, so a
gate can never leave a host behind on the session bus.

    python3 desktop-sni-watcher.py --timeout 60 > tray.log &
"""
import sys
import threading

import dbus
import dbus.service
from dbus.mainloop.glib import DBusGMainLoop
from gi.repository import GLib

BUS_NAME = "org.kde.StatusNotifierWatcher"
OBJ_PATH = "/StatusNotifierWatcher"
IFACE = "org.kde.StatusNotifierWatcher"
PROPS = "org.freedesktop.DBus.Properties"


class Watcher(dbus.service.Object):
    def __init__(self, bus):
        super().__init__(bus, OBJ_PATH)
        self.items = []

    @dbus.service.method(IFACE, in_signature="s", out_signature="")
    def RegisterStatusNotifierItem(self, service):
        self.items.append(str(service))
        print("registered: %s" % service, flush=True)
        self.StatusNotifierItemRegistered(str(service))

    @dbus.service.method(IFACE, in_signature="s", out_signature="")
    def RegisterStatusNotifierHost(self, service):
        print("host: %s" % service, flush=True)

    @dbus.service.signal(IFACE, signature="s")
    def StatusNotifierItemRegistered(self, service):
        pass

    @dbus.service.method(PROPS, in_signature="ss", out_signature="v")
    def Get(self, interface, prop):
        return self.GetAll(interface).get(prop, dbus.Boolean(True))

    @dbus.service.method(PROPS, in_signature="s", out_signature="a{sv}")
    def GetAll(self, interface):
        return {
            "RegisteredStatusNotifierItems": dbus.Array(self.items, signature="s"),
            "IsStatusNotifierHostRegistered": dbus.Boolean(True),
            "ProtocolVersion": dbus.Int32(0),
        }


def main():
    timeout = 0
    if "--timeout" in sys.argv:
        timeout = int(sys.argv[sys.argv.index("--timeout") + 1])

    DBusGMainLoop(set_as_default=True)
    bus = dbus.SessionBus()
    watcher = Watcher(bus)
    # The BusName must be held for the whole run: a claim whose object is garbage
    # collected is released, and the desktop then sees no host at all.
    watcher.name = dbus.service.BusName(BUS_NAME, bus=bus)
    if not bus.name_has_owner(BUS_NAME):
        print("watcher: the name claim did not take", file=sys.stderr, flush=True)
        return 1
    print("watcher: %s ready" % BUS_NAME, flush=True)

    loop = GLib.MainLoop()
    if timeout:
        timer = threading.Timer(timeout, loop.quit)
        timer.daemon = True
        timer.start()
    loop.run()
    print("watcher: %d item(s) registered" % len(watcher.items), flush=True)


if __name__ == "__main__":
    sys.exit(main())
