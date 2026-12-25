//go:build linux && !android

package linux

import "os"

// x11SupportsNetWMHint reports whether GDK's active X11 display has an EWMH
// window manager advertising hint in _NET_SUPPORTED.
func x11SupportsNetWMHint(gdk uintptr, hint string) bool {
	if gdk == 0 || !bindX11Desktops() || gTypeIsA(gdk, gdkX11DisplayGetType()) == 0 {
		return false
	}
	screen := gdkX11DisplayGetScreen(gdk)
	if screen == 0 {
		return false
	}
	return gdkX11ScreenSupportsNetWMHint(screen, cstr(hint)) != 0
}

// ProbeCompositorCapabilities inspects the active Linux GTK display, Wayland
// registry globals, X11 extensions/EWMH hints, and session D-Bus/portal
// services to produce the deterministic per-compositor capability matrix.
// Must be called on the GTK main thread.
func ProbeCompositorCapabilities(appID string) CompositorCapabilities {
	probe := CompositorProbe{
		GDKBackend:        displayServer(),
		WaylandDisplay:    os.Getenv("WAYLAND_DISPLAY"),
		XDGSessionType:    os.Getenv("XDG_SESSION_TYPE"),
		XDGCurrentDesktop: os.Getenv("XDG_CURRENT_DESKTOP"),
		XDGSessionDesktop: os.Getenv("XDG_SESSION_DESKTOP"),
		DesktopSession:    os.Getenv("DESKTOP_SESSION"),
		SwaySock:          os.Getenv("SWAYSOCK"),
		HyprlandSignature: os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"),
		GDKWaylandDisable: os.Getenv("GDK_WAYLAND_DISABLE"),
	}
	if gtkGetMinorVersion != nil {
		probe.GTKMinorVersion = gtkGetMinorVersion()
	}

	gdk := gdkDisplayGetDefault()
	if gdk != 0 {
		probe.DisplayComposited = displayComposites()
	}

	switch probe.GDKBackend {
	case "wayland":
		probe.WaylandGlobals = probeWaylandGlobals()
		loaded := loadLayerShell()
		probe.LayerShellLoaded = loaded.api != nil && loaded.api.supported() != 0
	case "x11":
		probe.X11NetActiveWindow = x11SupportsNetWMHint(gdk, "_NET_ACTIVE_WINDOW")
		probe.X11NetWMDesktop = x11SupportsNetWMHint(gdk, "_NET_WM_DESKTOP")
		probe.X11FrameControl = bindX11Frames()
		probe.X11SkipTaskbarHint = skipTaskbarHint()
		probe.X11ScreenSaverExt = x11HasScreenSaver()
		probe.X11Input2Ext = xPointerDisplay() != nil
		bindX11HotKeys()
		probe.X11GrabKeyReady = x11HotKeysReady
	}

	probe.DBusMutterIdleMonitor = dbusHasMutterIdle()
	probe.DBusScreenSaverIdle = dbusHasScreenSaverIdle()
	probe.DBusStatusNotifier = dbusHasStatusNotifierWatcher()
	probe.DBusGlobalShortcuts, probe.PortalScreenshotVer = probeSessionPortals(appID)

	return DeriveCompositorCapabilities(probe)
}

func dbusHasStatusNotifierWatcher() bool {
	bindInputSources()
	bus := sessionBus()
	if bus == 0 {
		return false
	}
	return hasNameOwner(bus, trayWatcher) || hasNameOwner(bus, trayWatcherAlt)
}

func probeSessionPortals(appID string) (globalShortcuts bool, screenshotVer uint32) {
	bindScreenColor()
	bus := portalBus(appID)
	if bus == 0 {
		return false, 0
	}
	if ver, ok := queryPortalInterfaceVersion(bus, globalShortcutIface); ok && ver >= 1 {
		globalShortcuts = true
	}
	if ver, ok := queryScreenshotPortalVersion(bus); ok {
		screenshotVer = ver
	}
	return globalShortcuts, screenshotVer
}

func queryPortalInterfaceVersion(bus uintptr, iface string) (uint32, bool) {
	reply := portalCallTimeout(bus, globalShortcutPath, dbusPropertiesIface, "Get", screenshotPortalProbeMillis,
		gVariantNewString(cstr(iface)), gVariantNewString(cstr("version")))
	if reply == 0 {
		return 0, false
	}
	defer gVariantUnref(reply)
	return portalPropertyUint32(reply)
}
