package linux

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

// Wayland protocol interface names and minimum advertised versions required by
// NSGo's Linux backend.
const (
	ProtoWlrForeignToplevelManager      = "zwlr_foreign_toplevel_manager_v1"
	MinVersionWlrForeignToplevelManager = uint32(2) // Fullscreen state was introduced in v2.
	ProtoExtForeignToplevelList         = "ext_foreign_toplevel_list_v1"
	MinVersionExtForeignToplevelList    = uint32(1)
	ProtoKDEPlasmaWindowManagement      = "org_kde_plasma_window_management"
	MinVersionKDEPlasmaWindowManagement = uint32(1)
	ProtoExtIdleNotifier                = "ext_idle_notifier_v1"
	MinVersionExtIdleNotifier           = uint32(1)
	ProtoWPColorManager                 = "wp_color_manager_v1"
	MinVersionWPColorManager            = uint32(1)
	ProtoExtBackgroundEffect            = "ext_background_effect_manager_v1"
	MinVersionExtBackgroundEffect       = uint32(1)
	ProtoWlrLayerShell                  = "zwlr_layer_shell_v1"
	MinVersionWlrLayerShell             = uint32(1)
	ProtoRelativePointerManager         = "zwp_relative_pointer_manager_v1"
	MinVersionRelativePointerManager    = uint32(1)
	ProtoPointerConstraints             = "zwp_pointer_constraints_v1"
	MinVersionPointerConstraints        = uint32(1)
	ProtoXdgExporterV2                  = "zxdg_exporter_v2"
	MinVersionXdgExporterV2             = uint32(1)
	ProtoXdgExporterV1                  = "zxdg_exporter_v1"
	MinVersionXdgExporterV1             = uint32(1)
	minGTKMinorForBackdropFilter        = uint32(22)
	minGTKMinorForBackdropEffect        = uint32(24)
)

// DisplayBackend identifies the active GDK display server and session pairing.
// XWayland is distinguished from native X11 because Xwayland cannot observe
// native Wayland clients' focus, idle input, global hotkeys, or global pointer.
type DisplayBackend uint8

const (
	DisplayBackendUnknown DisplayBackend = iota
	DisplayBackendX11
	DisplayBackendXWayland
	DisplayBackendWayland
)

func (b DisplayBackend) String() string {
	switch b {
	case DisplayBackendX11:
		return "x11"
	case DisplayBackendXWayland:
		return "xwayland"
	case DisplayBackendWayland:
		return "wayland"
	default:
		return "unknown"
	}
}

// CompositorFamily classifies the desktop compositor or windowing stack.
type CompositorFamily uint8

const (
	CompositorOther CompositorFamily = iota
	CompositorGNOME
	CompositorKDE
	CompositorWlroots
	CompositorX11
)

func (c CompositorFamily) String() string {
	switch c {
	case CompositorGNOME:
		return "gnome"
	case CompositorKDE:
		return "kde"
	case CompositorWlroots:
		return "wlroots"
	case CompositorX11:
		return "x11"
	default:
		return "other"
	}
}

// CapabilityState reports whether a Linux desktop capability is fully
// supported, partially supported with documented protocol limits, or
// unsupported on the active compositor/backend.
type CapabilityState uint8

const (
	CapabilityUnsupported CapabilityState = iota
	CapabilityPartial
	CapabilitySupported
)

func (s CapabilityState) String() string {
	switch s {
	case CapabilitySupported:
		return "supported"
	case CapabilityPartial:
		return "partial"
	default:
		return "unsupported"
	}
}

// CapabilityStatus describes the exact runtime status and protocol backing a
// desktop capability without ever synthesizing fallback values when absent.
type CapabilityStatus struct {
	State    CapabilityState
	Protocol string
	Version  uint32
	Reason   string
}

// Available reports whether the capability can be used (fully or partially).
func (s CapabilityStatus) Available() bool {
	return s.State == CapabilitySupported || s.State == CapabilityPartial
}

// Supported reports whether the capability is fully supported without protocol
// omissions.
func (s CapabilityStatus) Supported() bool {
	return s.State == CapabilitySupported
}

// CapabilityError is returned when a requested Linux desktop capability is not
// supported by the active compositor or display backend. It wraps
// errors.ErrUnsupported.
type CapabilityError struct {
	Capability string
	Backend    DisplayBackend
	Compositor CompositorFamily
	Reason     string
}

func (e *CapabilityError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return fmt.Sprintf("linux/%s (%s): %s unsupported: %s", e.Backend, e.Compositor, e.Capability, e.Reason)
	}
	return fmt.Sprintf("linux/%s (%s): %s unsupported", e.Backend, e.Compositor, e.Capability)
}

func (e *CapabilityError) Unwrap() error { return errors.ErrUnsupported }

// CompositorProbe captures raw display, environment, Wayland registry, X11,
// GTK, and D-Bus observations used to derive deterministic capabilities.
type CompositorProbe struct {
	// Display & session environment
	GDKBackend        string // "wayland", "x11", or ""
	WaylandDisplay    string // WAYLAND_DISPLAY
	XDGSessionType    string // XDG_SESSION_TYPE
	XDGCurrentDesktop string // XDG_CURRENT_DESKTOP
	XDGSessionDesktop string // XDG_SESSION_DESKTOP
	DesktopSession    string // DESKTOP_SESSION
	SwaySock          string // SWAYSOCK
	HyprlandSignature string // HYPRLAND_INSTANCE_SIGNATURE
	GDKWaylandDisable string // GDK_WAYLAND_DISABLE

	// GTK and display facts
	GTKMinorVersion   uint32
	DisplayComposited bool // gdk_display_is_composited && gdk_display_is_rgba
	LayerShellLoaded  bool // libgtk4-layer-shell loaded before libwayland and gtk_layer_is_supported

	// Advertised Wayland registry globals (interface -> max advertised version)
	WaylandGlobals map[string]uint32

	// X11 / EWMH / extension facts (only relevant when GDKBackend == "x11")
	X11NetActiveWindow bool // _NET_ACTIVE_WINDOW listed in _NET_SUPPORTED
	X11NetWMDesktop    bool // _NET_WM_DESKTOP listed in _NET_SUPPORTED
	X11FrameControl    bool // libX11 frame move/translate bindings available
	X11SkipTaskbarHint bool // gdk_x11_surface_set_skip_taskbar_hint available
	X11ScreenSaverExt  bool // MIT-SCREEN-SAVER (libXss) available
	X11Input2Ext       bool // XInput2 extension available
	X11GrabKeyReady    bool // libX11 XGrabKey bindings available

	// D-Bus session services & XDG Desktop Portals
	DBusMutterIdleMonitor bool   // org.gnome.Mutter.IdleMonitor owned
	DBusScreenSaverIdle   bool   // org.freedesktop.ScreenSaver.GetSessionIdleTime responds
	DBusGlobalShortcuts   bool   // org.freedesktop.portal.GlobalShortcuts available
	DBusStatusNotifier    bool   // org.kde.StatusNotifierWatcher (or freedesktop alt) owned
	PortalScreenshotVer   uint32 // org.freedesktop.portal.Screenshot version (>= 2 for PickColor)
}

// CompositorCapabilities is the deterministic capability matrix derived for
// the active Linux display server and compositor.
type CompositorCapabilities struct {
	Backend        DisplayBackend
	Compositor     CompositorFamily
	WaylandGlobals map[string]uint32

	FrontmostApp      CapabilityStatus
	IdleTime          CapabilityStatus
	IdleNotify        CapabilityStatus
	WindowPosition    CapabilityStatus
	WindowLevel       CapabilityStatus
	WindowWorkspaces  CapabilityStatus
	SkipTaskbar       CapabilityStatus
	PanelDock         CapabilityStatus
	TransparentWindow CapabilityStatus
	BackdropBlur      CapabilityStatus
	HDR               CapabilityStatus
	GlobalShortcuts   CapabilityStatus
	PointerLock       CapabilityStatus
	GlobalPointer     CapabilityStatus
	PortalParent      CapabilityStatus
	Tray              CapabilityStatus
	ScreenColor       CapabilityStatus
	MaxWindowSize     CapabilityStatus
}

// WaylandProtocolVersion returns the advertised version of iface in the
// Wayland registry snapshot, or 0 when absent or not on Wayland.
func (c CompositorCapabilities) WaylandProtocolVersion(iface string) uint32 {
	if c.Backend != DisplayBackendWayland {
		return 0
	}
	return c.WaylandGlobals[iface]
}

// HasWaylandProtocol reports whether the Wayland compositor advertises iface
// at minVersion or higher.
func (c CompositorCapabilities) HasWaylandProtocol(iface string, minVersion uint32) bool {
	if minVersion == 0 {
		minVersion = 1
	}
	return c.WaylandProtocolVersion(iface) >= minVersion
}

// Require returns nil if status is available (Supported or Partial), or a
// *CapabilityError wrapping errors.ErrUnsupported otherwise.
func (c CompositorCapabilities) Require(capability string, status CapabilityStatus) error {
	if status.Available() {
		return nil
	}
	return &CapabilityError{
		Capability: capability,
		Backend:    c.Backend,
		Compositor: c.Compositor,
		Reason:     status.Reason,
	}
}

// Summary returns every capability status keyed by its stable identifier.
func (c CompositorCapabilities) Summary() map[string]CapabilityStatus {
	return map[string]CapabilityStatus{
		"frontmost_app":      c.FrontmostApp,
		"idle_time":          c.IdleTime,
		"idle_notify":        c.IdleNotify,
		"window_position":    c.WindowPosition,
		"window_level":       c.WindowLevel,
		"window_workspaces":  c.WindowWorkspaces,
		"skip_taskbar":       c.SkipTaskbar,
		"panel_dock":         c.PanelDock,
		"transparent_window": c.TransparentWindow,
		"backdrop_blur":      c.BackdropBlur,
		"hdr":                c.HDR,
		"global_shortcuts":   c.GlobalShortcuts,
		"pointer_lock":       c.PointerLock,
		"global_pointer":     c.GlobalPointer,
		"portal_parent":      c.PortalParent,
		"tray":               c.Tray,
		"screen_color":       c.ScreenColor,
		"max_window_size":    c.MaxWindowSize,
	}
}

// DetectDisplayBackend classifies the active display server from GDK's backend
// and session environment variables.
func DetectDisplayBackend(p CompositorProbe) DisplayBackend {
	switch strings.ToLower(strings.TrimSpace(p.GDKBackend)) {
	case "wayland":
		return DisplayBackendWayland
	case "x11":
		if p.WaylandDisplay != "" || strings.EqualFold(strings.TrimSpace(p.XDGSessionType), "wayland") {
			return DisplayBackendXWayland
		}
		return DisplayBackendX11
	default:
		return DisplayBackendUnknown
	}
}

// DetectCompositorFamily identifies the compositor family from session
// environment variables and advertised Wayland protocol globals.
func DetectCompositorFamily(p CompositorProbe, backend DisplayBackend) CompositorFamily {
	switch backend {
	case DisplayBackendX11:
		return CompositorX11
	case DisplayBackendUnknown:
		return CompositorOther
	}
	if p.SwaySock != "" || p.HyprlandSignature != "" {
		return CompositorWlroots
	}
	for _, raw := range []string{p.XDGCurrentDesktop, p.XDGSessionDesktop, p.DesktopSession} {
		for token := range strings.SplitSeq(raw, ":") {
			switch strings.ToLower(strings.TrimSpace(token)) {
			case "gnome", "ubuntu", "mutter", "pantheon", "budgie":
				return CompositorGNOME
			case "kde", "plasma", "kwin":
				return CompositorKDE
			case "sway", "hyprland", "wlroots", "river", "wayfire", "labwc", "niri":
				return CompositorWlroots
			}
		}
	}
	if backend == DisplayBackendWayland {
		if p.WaylandGlobals[ProtoKDEPlasmaWindowManagement] > 0 {
			return CompositorKDE
		}
		if p.WaylandGlobals[ProtoWlrForeignToplevelManager] > 0 || p.WaylandGlobals[ProtoWlrLayerShell] > 0 {
			return CompositorWlroots
		}
	}
	return CompositorOther
}

// DeriveCompositorCapabilities deterministically maps raw session, registry,
// X11, GTK, and D-Bus probes into explicit Supported, Partial, or Unsupported
// capability statuses. It never synthesizes placeholder capabilities.
func DeriveCompositorCapabilities(p CompositorProbe) CompositorCapabilities {
	backend := DetectDisplayBackend(p)
	compositor := DetectCompositorFamily(p, backend)

	var globals map[string]uint32
	if backend == DisplayBackendWayland && len(p.WaylandGlobals) > 0 {
		globals = maps.Clone(p.WaylandGlobals)
	}

	return CompositorCapabilities{
		Backend:           backend,
		Compositor:        compositor,
		WaylandGlobals:    globals,
		FrontmostApp:      deriveFrontmostCap(p, backend),
		IdleTime:          deriveIdleTimeCap(p, backend),
		IdleNotify:        deriveIdleNotifyCap(p, backend),
		WindowPosition:    deriveWindowPositionCap(p, backend),
		WindowLevel:       deriveWindowLevelCap(backend),
		WindowWorkspaces:  deriveWindowWorkspacesCap(p, backend),
		SkipTaskbar:       deriveSkipTaskbarCap(p, backend),
		PanelDock:         derivePanelDockCap(p, backend),
		TransparentWindow: deriveTransparentCap(p, backend),
		BackdropBlur:      deriveBackdropBlurCap(p, backend),
		HDR:               deriveHDRCap(p, backend),
		GlobalShortcuts:   deriveGlobalShortcutsCap(p, backend),
		PointerLock:       derivePointerLockCap(p, backend),
		GlobalPointer:     deriveGlobalPointerCap(p, backend),
		PortalParent:      derivePortalParentCap(p, backend),
		Tray:              deriveTrayCap(p, compositor),
		ScreenColor:       deriveScreenColorCap(p),
		MaxWindowSize:     deriveMaxWindowSizeCap(backend),
	}
}

func deriveFrontmostCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11:
		if p.X11NetActiveWindow {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "ewmh:_NET_ACTIVE_WINDOW",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "X11 window manager does not advertise EWMH _NET_ACTIVE_WINDOW",
		}
	case DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Xwayland cannot observe native Wayland clients; frontmost tracking requires native X11 or Wayland zwlr_foreign_toplevel_manager_v1 v2+",
		}
	case DisplayBackendWayland:
		if v := p.WaylandGlobals[ProtoWlrForeignToplevelManager]; v >= MinVersionWlrForeignToplevelManager {
			return CapabilityStatus{
				State:    CapabilityPartial,
				Protocol: ProtoWlrForeignToplevelManager,
				Version:  v,
				Reason:   "reports application ID and fullscreen state, but zwlr_foreign_toplevel_manager_v1 does not expose process IDs",
			}
		} else if v > 0 {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: fmt.Sprintf("%s v%d is below required v%d (fullscreen state requires v2)", ProtoWlrForeignToplevelManager, v, MinVersionWlrForeignToplevelManager),
			}
		}
		if p.WaylandGlobals[ProtoKDEPlasmaWindowManagement] > 0 {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "compositor advertises org_kde_plasma_window_management without zwlr_foreign_toplevel_manager_v1 v2+; KDE Plasma window management is not bound",
			}
		}
		if p.WaylandGlobals[ProtoExtForeignToplevelList] > 0 {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "ext_foreign_toplevel_list_v1 lists toplevels without active/focus state; zwlr_foreign_toplevel_manager_v1 v2+ is required",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise zwlr_foreign_toplevel_manager_v1 v2+",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveIdleTimeCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	if p.DBusMutterIdleMonitor {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "dbus:org.gnome.Mutter.IdleMonitor",
		}
	}
	if backend == DisplayBackendX11 && p.X11ScreenSaverExt {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "x11:MIT-SCREEN-SAVER",
		}
	}
	if p.DBusScreenSaverIdle {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "dbus:org.freedesktop.ScreenSaver",
		}
	}
	switch backend {
	case DisplayBackendWayland:
		if p.WaylandGlobals[ProtoExtIdleNotifier] >= MinVersionExtIdleNotifier {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "compositor exposes only ext_idle_notifier_v1 (fixed-timeout notifications) without org.gnome.Mutter.IdleMonitor or org.freedesktop.ScreenSaver; elapsed idle duration is not synthesized",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no D-Bus idle service (org.gnome.Mutter.IdleMonitor or org.freedesktop.ScreenSaver) is available on this Wayland session",
		}
	case DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Xwayland MIT-SCREEN-SAVER observes only X11 clients and no D-Bus idle service (org.gnome.Mutter.IdleMonitor or org.freedesktop.ScreenSaver) responded",
		}
	case DisplayBackendX11:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "neither MIT-SCREEN-SAVER nor a D-Bus idle service (org.gnome.Mutter.IdleMonitor or org.freedesktop.ScreenSaver) is available",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server or D-Bus idle service is available",
		}
	}
}

func deriveIdleNotifyCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendWayland:
		if v := p.WaylandGlobals[ProtoExtIdleNotifier]; v >= MinVersionExtIdleNotifier {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoExtIdleNotifier,
				Version:  v,
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise ext_idle_notifier_v1",
		}
	case DisplayBackendX11:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "ext_idle_notifier_v1 is Wayland-only; use IdleTime on X11",
		}
	case DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Xwayland backend has no direct Wayland registry connection for ext_idle_notifier_v1",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no Wayland display server is active",
		}
	}
}

func deriveWindowPositionCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		if p.X11FrameControl {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "x11:XMoveWindow",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "libX11 frame positioning bindings are unavailable",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Wayland compositors own ordinary toplevel placement and do not expose global window coordinates",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveWindowLevelCap(backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "ewmh:_NET_WM_STATE",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Wayland has no standard protocol to set floating or desktop stacking order on ordinary toplevels",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveWindowWorkspacesCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		if p.X11NetWMDesktop {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "ewmh:_NET_WM_DESKTOP",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "X11 window manager does not advertise EWMH _NET_WM_DESKTOP",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Wayland has no standard protocol to place an ordinary toplevel on all workspaces",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveSkipTaskbarCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		if p.X11SkipTaskbarHint {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "ewmh:_NET_WM_STATE_SKIP_TASKBAR",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "GDK X11 skip-taskbar hint symbol is unavailable",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Wayland has no standard protocol to omit a toplevel from the task list",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func derivePanelDockCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "x11:override-redirect",
		}
	case DisplayBackendWayland:
		v := p.WaylandGlobals[ProtoWlrLayerShell]
		if v >= MinVersionWlrLayerShell && p.LayerShellLoaded {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoWlrLayerShell,
				Version:  v,
			}
		}
		if v >= MinVersionWlrLayerShell {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "compositor advertises zwlr_layer_shell_v1, but libgtk4-layer-shell is not loaded before libwayland-client",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise zwlr_layer_shell_v1",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveTransparentCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	if backend == DisplayBackendUnknown {
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
	if !p.DisplayComposited {
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "display is not composited or lacks an RGBA visual",
		}
	}
	if backend == DisplayBackendWayland {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "wayland:alpha-surface",
		}
	}
	return CapabilityStatus{
		State:    CapabilitySupported,
		Protocol: "x11:composited-rgba",
	}
}

// waylandProtocolDisabled reports whether GDK_WAYLAND_DISABLE disables proto
// (either explicitly or via "all").
func waylandProtocolDisabled(disableEnv, proto string) bool {
	if disableEnv == "" || proto == "" {
		return false
	}
	for _, tok := range strings.FieldsFunc(disableEnv, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		if tok == "all" || tok == proto {
			return true
		}
	}
	return false
}

// supportsBackdropBlur reports whether the display can blur behind a window:
// a composited Wayland display advertising ext_background_effect_manager_v1
// v1+ under GTK 4.24+ (which forwards CSS backdrop-filter blur regions to the
// Wayland compositor), unless GDK_WAYLAND_DISABLE disables that protocol.
func supportsBackdropBlur(backend DisplayBackend, composited bool, gtkMinor, effectVersion uint32, gdkWaylandDisable string) bool {
	return backend == DisplayBackendWayland && composited &&
		gtkMinor >= minGTKMinorForBackdropEffect &&
		effectVersion >= MinVersionExtBackgroundEffect &&
		!waylandProtocolDisabled(gdkWaylandDisable, ProtoExtBackgroundEffect)
}

func deriveBackdropBlurCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendWayland:
		if !p.DisplayComposited {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "display is not composited",
			}
		}
		if waylandProtocolDisabled(p.GDKWaylandDisable, ProtoExtBackgroundEffect) {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: fmt.Sprintf("GDK_WAYLAND_DISABLE disables %s (window material stays opaque)", ProtoExtBackgroundEffect),
			}
		}
		v := p.WaylandGlobals[ProtoExtBackgroundEffect]
		if supportsBackdropBlur(backend, p.DisplayComposited, p.GTKMinorVersion, v, p.GDKWaylandDisable) {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoExtBackgroundEffect,
				Version:  v,
			}
		}
		if v >= MinVersionExtBackgroundEffect {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: fmt.Sprintf("compositor advertises %s v%d, but GTK 4.%d+ is required for CSS backdrop-filter forwarding", ProtoExtBackgroundEffect, v, minGTKMinorForBackdropEffect),
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise ext_background_effect_manager_v1 (window material stays opaque without behind-window blur)",
		}
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "X11 has no compositor backdrop-blur protocol wired (window material stays opaque)",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveHDRCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendWayland:
		if v := p.WaylandGlobals[ProtoWPColorManager]; v >= MinVersionWPColorManager {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoWPColorManager,
				Version:  v,
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise wp_color_manager_v1",
		}
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "HDR output luminance and wide color spaces require Wayland wp_color_manager_v1",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveGlobalShortcutsCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	if backend == DisplayBackendX11 && p.X11GrabKeyReady {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "x11:XGrabKey",
		}
	}
	if p.DBusGlobalShortcuts {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "portal:org.freedesktop.portal.GlobalShortcuts",
		}
	}
	switch backend {
	case DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Xwayland cannot grab global keys across native Wayland apps and org.freedesktop.portal.GlobalShortcuts is unavailable",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "org.freedesktop.portal.GlobalShortcuts is unavailable on this session",
		}
	case DisplayBackendX11:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "X11 XGrabKey bindings and org.freedesktop.portal.GlobalShortcuts are both unavailable",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server or GlobalShortcuts portal is available",
		}
	}
}

func derivePointerLockCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		if p.X11Input2Ext {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "x11:XInput2",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "XInput2 extension is unavailable",
		}
	case DisplayBackendWayland:
		rel := p.WaylandGlobals[ProtoRelativePointerManager]
		con := p.WaylandGlobals[ProtoPointerConstraints]
		if rel >= MinVersionRelativePointerManager && con >= MinVersionPointerConstraints {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoRelativePointerManager + "+" + ProtoPointerConstraints,
				Version:  min(rel, con),
			}
		}
		if rel < MinVersionRelativePointerManager && con < MinVersionPointerConstraints {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "compositor does not advertise zwp_relative_pointer_manager_v1 or zwp_pointer_constraints_v1",
			}
		}
		if rel < MinVersionRelativePointerManager {
			return CapabilityStatus{
				State:  CapabilityUnsupported,
				Reason: "compositor advertises zwp_pointer_constraints_v1 without zwp_relative_pointer_manager_v1",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor advertises zwp_relative_pointer_manager_v1 without zwp_pointer_constraints_v1",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveGlobalPointerCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11:
		if p.X11Input2Ext {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: "x11:XInput2+XQueryPointer",
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "XInput2 extension is unavailable for global pointer observation",
		}
	case DisplayBackendXWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Xwayland cannot observe global pointer events outside X11 surfaces",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "Wayland restricts pointer events to focused application surfaces and exposes no global pointer coordinates",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func derivePortalParentCap(p CompositorProbe, backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "x11:xid",
		}
	case DisplayBackendWayland:
		if v := p.WaylandGlobals[ProtoXdgExporterV2]; v >= MinVersionXdgExporterV2 {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoXdgExporterV2,
				Version:  v,
			}
		}
		if v := p.WaylandGlobals[ProtoXdgExporterV1]; v >= MinVersionXdgExporterV1 {
			return CapabilityStatus{
				State:    CapabilitySupported,
				Protocol: ProtoXdgExporterV1,
				Version:  v,
			}
		}
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "compositor does not advertise zxdg_exporter_v2 or zxdg_exporter_v1 for xdg-foreign portal parent handles",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}

func deriveTrayCap(p CompositorProbe, compositor CompositorFamily) CapabilityStatus {
	if p.DBusStatusNotifier {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "dbus:org.kde.StatusNotifierWatcher",
		}
	}
	if compositor == CompositorGNOME {
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no StatusNotifierWatcher on the session bus (GNOME requires the AppIndicator extension)",
		}
	}
	return CapabilityStatus{
		State:  CapabilityUnsupported,
		Reason: "no StatusNotifierWatcher (org.kde.StatusNotifierWatcher) is registered on the session bus",
	}
}

func deriveScreenColorCap(p CompositorProbe) CapabilityStatus {
	if screenshotPortalSupportsColor(p.PortalScreenshotVer, p.PortalScreenshotVer > 0) {
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "portal:" + screenshotPortalIface,
			Version:  p.PortalScreenshotVer,
		}
	}
	if p.PortalScreenshotVer > 0 {
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: fmt.Sprintf("%s v%d is below required v%d for PickColor", screenshotPortalIface, p.PortalScreenshotVer, screenshotPortalMinVersion),
		}
	}
	return CapabilityStatus{
		State:  CapabilityUnsupported,
		Reason: "org.freedesktop.portal.Screenshot v2+ is unavailable on this session",
	}
}

func deriveMaxWindowSizeCap(backend DisplayBackend) CapabilityStatus {
	switch backend {
	case DisplayBackendX11, DisplayBackendXWayland:
		return CapabilityStatus{
			State:    CapabilitySupported,
			Protocol: "x11:WM_NORMAL_HINTS",
		}
	case DisplayBackendWayland:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "GTK 4 does not expose xdg_toplevel.set_max_size on Wayland (fixed-size windows remain supported)",
		}
	default:
		return CapabilityStatus{
			State:  CapabilityUnsupported,
			Reason: "no supported display server is active",
		}
	}
}
