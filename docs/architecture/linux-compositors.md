# Linux compositors and Wayland protocol capabilities

Desktop capabilities on Linux depend on the active display backend (`x11`, `xwayland`, or `wayland`), the compositor's advertised Wayland protocol globals, X11 EWMH/extension support, and session D-Bus/XDG Desktop Portal services. NSGo probes these explicitly in `internal/platform/linux` (`compositor_caps.go`, `compositor_caps_linux.go`, `wayland.go`) and never fabricates placeholder values when a compositor omits a required protocol.

## Display backends

NSGo distinguishes four display backend states (`DisplayBackend`):

| Backend | Detection | Desktop-wide observation rules |
| --- | --- | --- |
| `wayland` | `GDK` runs on `GdkWaylandDisplay`. | Queries a private-queue `wl_registry` roundtrip (`probeWaylandGlobals` in `wayland.go`) plus session D-Bus/portals. Never falls back to Xwayland. |
| `x11` | `GDK` runs on `GdkX11Display` and neither `WAYLAND_DISPLAY` nor `XDG_SESSION_TYPE=wayland` is set. | Uses X11 EWMH hints, `MIT-SCREEN-SAVER`, `XInput2`, `XGrabKey`, and D-Bus services where present. |
| `xwayland` | `GDK` runs on `GdkX11Display` inside a Wayland session (`GDK_BACKEND=x11` with `WAYLAND_DISPLAY` or `XDG_SESSION_TYPE=wayland`). | Allows X11 operations scoped to the app's own X11 windows (`XMoveWindow`, `_NET_WM_STATE`, skip-taskbar, `"x11:<xid>"`), while refusing X11 desktop-wide reads (`_NET_ACTIVE_WINDOW`, `MIT-SCREEN-SAVER`, `XInput2` raw root pointer, `XGrabKey`) because Xwayland cannot see native Wayland clients. Session D-Bus services (Mutter `IdleMonitor`, `org.freedesktop.ScreenSaver`, XDG portals) still work. |
| `unknown` | Headless, Broadway, or no default `GdkDisplay`. | Every desktop capability reports `unsupported`. |

## Compositor capability matrix

Status meanings match `CapabilityState` in `internal/platform/linux/compositor_caps.go`:

- **Supported**: Implemented natively with full contract fidelity.
- **Partial**: Implemented natively with an explicit, documented protocol omission (for example, missing PID).
- **Unsupported**: Protocol or session service is absent; NSGo reports unavailability deterministically (`CanRead* == false`, `CapabilityError` wrapping `errors.ErrUnsupported`, zero/empty values — never synthetic fallbacks).

| Capability | GNOME / Mutter (Wayland) | KDE Plasma / KWin (Wayland) | wlroots — Sway / Hyprland (Wayland) | Bare Wayland (no optional globals) | XWayland (`GDK_BACKEND=x11`) | Native X11 (EWMH WM) |
| --- | --- | --- | --- | --- | --- | --- |
| `FrontmostApp` | **Unsupported** (no `zwlr_foreign_toplevel_manager_v1`) | **Unsupported** (`org_kde_plasma_window_management` not bound) | **Partial** (`zwlr_foreign_toplevel_manager_v1` v2+: app ID + fullscreen; **no PID**) | **Unsupported** | **Unsupported** (never uses Xwayland window list) | **Supported** (EWMH `_NET_ACTIVE_WINDOW`: app ID, name, PID, fullscreen; **Unsupported** without EWMH WM) |
| `IdleTime` (elapsed) | **Supported** (`dbus:org.gnome.Mutter.IdleMonitor`) | **Supported** (`dbus:org.freedesktop.ScreenSaver.GetSessionIdleTime`) | **Unsupported** (exposes only `ext_idle_notifier_v1`; elapsed duration is never synthesized) | **Unsupported** | **Supported** only via D-Bus (`Mutter.IdleMonitor` / `ScreenSaver`); never `MIT-SCREEN-SAVER` | **Supported** (`Mutter.IdleMonitor` -> `MIT-SCREEN-SAVER` -> `org.freedesktop.ScreenSaver`; **Unsupported** if none present) |
| `IdleNotify` (threshold) | **Supported** (`ext_idle_notifier_v1` v1+, GNOME 44+) | **Supported** (`ext_idle_notifier_v1` v1+, Plasma 5.27+/6) | **Supported** (`ext_idle_notifier_v1` v1+) | **Unsupported** | **Unsupported** | **Unsupported** (use `IdleTime`) |
| `WindowPosition` | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Supported** (`XMoveWindow` on app's X11 windows) | **Supported** (`XMoveWindow` / `_NET_MOVERESIZE_WINDOW`) |
| `WindowLevel` | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Supported** (EWMH `_NET_WM_STATE_ABOVE`/`BELOW`) | **Supported** (EWMH `_NET_WM_STATE_ABOVE`/`BELOW`) |
| `WindowWorkspaces` | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Supported** if `_NET_WM_DESKTOP` in `_NET_SUPPORTED` | **Supported** if `_NET_WM_DESKTOP` in `_NET_SUPPORTED` |
| `SkipTaskbar` | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Supported** (`gdk_x11_surface_set_skip_taskbar_hint`) | **Supported** (`gdk_x11_surface_set_skip_taskbar_hint`) |
| `PanelDock` | **Unsupported** (Mutter omits `zwlr_layer_shell_v1`) | **Supported** (`zwlr_layer_shell_v1` v1+ and `libgtk4-layer-shell` loaded before `libwayland-client`) | **Supported** (`zwlr_layer_shell_v1` v1+ and `libgtk4-layer-shell` loaded before `libwayland-client`) | **Unsupported** | **Supported** (override-redirect X11 panel) | **Supported** (override-redirect X11 panel) |
| `TransparentWindow` | **Supported** (Wayland alpha surface) | **Supported** (Wayland alpha surface) | **Supported** (Wayland alpha surface) | **Supported** (when composited) | **Supported** (when composited RGBA) | **Supported** when composited RGBA; **Unsupported** on uncomposited X11 / bare Xvfb |
| `BackdropBlur` | **Supported** when `ext_background_effect_manager_v1` v1+ and GTK 4.24+ | **Supported** when `ext_background_effect_manager_v1` v1+ (KWin 6.4+) and GTK 4.24+ | **Supported** if compositor advertises `ext_background_effect_manager_v1` v1+ and GTK 4.24+ | **Unsupported** | **Unsupported** (material stays opaque) | **Unsupported** (material stays opaque) |
| `HDR` | **Supported** (`wp_color_manager_v1` v1+, GNOME 48+) | **Supported** (`wp_color_manager_v1` v1+, Plasma 6.3+) | **Supported** when compositor advertises `wp_color_manager_v1` v1+ (e.g. Hyprland) | **Unsupported** | **Unsupported** | **Unsupported** |
| `GlobalShortcuts` | **Supported** (`org.freedesktop.portal.GlobalShortcuts`, GNOME 48+) | **Supported** (`org.freedesktop.portal.GlobalShortcuts`) | **Supported** if portal backend implements `GlobalShortcuts` (e.g. `xdg-desktop-portal-hyprland`) | **Unsupported** without portal | **Supported** only via `GlobalShortcuts` portal; never `XGrabKey` | **Supported** (`XGrabKey` on root window, or `GlobalShortcuts` portal) |
| `PointerLock` | **Supported** (`zwp_relative_pointer_manager_v1` + `zwp_pointer_constraints_v1`) | **Supported** (`zwp_relative_pointer_manager_v1` + `zwp_pointer_constraints_v1`) | **Supported** (`zwp_relative_pointer_manager_v1` + `zwp_pointer_constraints_v1`) | **Unsupported** | **Supported** (`XInput2` + `XGrabPointer`) | **Supported** (`XInput2` + `XGrabPointer`) |
| `GlobalPointer` | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Unsupported** | **Supported** (`XInput2` raw root events + `XQueryPointer`) |
| `PortalParent` | **Supported** (`zxdg_exporter_v2` / `v1` -> `"wayland:<handle>"`) | **Supported** (`zxdg_exporter_v2` / `v1` -> `"wayland:<handle>"`) | **Supported** (`zxdg_exporter_v2` / `v1` -> `"wayland:<handle>"`) | **Unsupported** | **Supported** (`"x11:<xid>"`) | **Supported** (`"x11:<xid>"`) |
| `Tray` | **Unsupported** by default; **Supported** with AppIndicator extension (`org.kde.StatusNotifierWatcher`) | **Supported** (`org.kde.StatusNotifierWatcher`) | **Supported** when panel/bar owns `org.kde.StatusNotifierWatcher` (e.g. Waybar) | **Unsupported** | **Supported** if `StatusNotifierWatcher` owned | **Supported** if `StatusNotifierWatcher` owned |
| `ScreenColor` | **Supported** (`org.freedesktop.portal.Screenshot` v2+) | **Supported** (`org.freedesktop.portal.Screenshot` v2+) | **Supported** (`org.freedesktop.portal.Screenshot` v2+) | **Unsupported** | **Supported** (`Screenshot` v2+) | **Supported** (`Screenshot` v2+) |
| `MaxWindowSize` (non-fixed) | **Unsupported** (GTK 4 does not expose `xdg_toplevel.set_max_size`; fixed size still works) | **Unsupported** (fixed size still works) | **Unsupported** (fixed size still works) | **Unsupported** | **Supported** (`WM_NORMAL_HINTS`) | **Supported** (`WM_NORMAL_HINTS`) |

## Protocol requirements and minimum versions

| Protocol / interface | Min version | Used by | Notes |
| --- | --- | --- | --- |
| `zwlr_foreign_toplevel_manager_v1` | `2` | `frontmost_wayland.go` | Version 2 added the `fullscreen` toplevel state. Version 1 is rejected rather than reporting bogus non-fullscreen state. Process IDs are not part of the protocol (`FrontmostAppInfo.PID == 0`). |
| `ext_foreign_toplevel_list_v1` | `1` | `compositor_caps.go` | Lists toplevels without active/focus state; insufficient for `FrontmostApp` on its own. |
| `org_kde_plasma_window_management` | `1` | `compositor_caps.go` | Detected for KWin identification; not bound by NSGo, so KWin Wayland reports `FrontmostApp` unsupported. |
| `ext_idle_notifier_v1` | `1` | `compositor_caps.go` | Emits fixed-timeout `idled`/`resumed` notifications (`IdleNotify`). Does not expose pre-registration elapsed idle duration and is never used to synthesize `IdleTime`. |
| `wp_color_manager_v1` | `1` | `hdr_wayland.go` | Per-output HDR luminance (`HDR`, `HDRHeadroom`, `SDRWhiteLevel`, `MaxLuminance`) and HDR surface color spaces. |
| `ext_background_effect_manager_v1` | `1` | `material.go` | Requires GTK 4.24+ (`gtk_get_minor_version() >= 24`) for CSS `backdrop-filter` forwarding to the compositor; without it, `WindowMaterial` stays opaque. |
| `zwlr_layer_shell_v1` | `1` | `layershell.go` | Requires `libgtk4-layer-shell.so.0` to be loaded before `libwayland-client.so.0` for symbol interposition. |
| `zwp_relative_pointer_manager_v1` + `zwp_pointer_constraints_v1` | `1` + `1` | `pointerlock_wayland.go` | Both globals are required together for `CanLockPointer`. |
| `zxdg_exporter_v2` / `zxdg_exporter_v1` | `1` | `parent_wayland.go` | Used by GTK's `gdk_wayland_toplevel_export_handle` for `Window.PortalParent`. |
| `org.freedesktop.portal.Screenshot` | `2` | `eyedropper.go` | `PickColor` was introduced in portal interface version 2. |
| `org.freedesktop.portal.GlobalShortcuts` | `1` | `hotkey.go` | Compositor-owned global shortcuts on Wayland and XWayland. |
| `org.gnome.Mutter.IdleMonitor` | D-Bus | `idle.go` | First-priority `IdleTime` source on GNOME (both Wayland and Xorg). |
| `org.freedesktop.ScreenSaver` | D-Bus | `idle.go` | `GetSessionIdleTime` (served by KDE Plasma; probed explicitly because GNOME's proxy refuses the call). |
| EWMH `_NET_ACTIVE_WINDOW` | X11 | `frontmost.go` | Verified in `_NET_SUPPORTED` via `gdk_x11_screen_supports_net_wm_hint`; bare X11 servers without an EWMH WM report `FrontmostApp` unsupported. |
| X11 `MIT-SCREEN-SAVER` (`libXss.so.1`) | X11 | `idle.go` | Used only in native X11 sessions; explicitly skipped under XWayland. |

## Unavailable semantics

1. **No synthetic fallback values**:
   - When `FrontmostApp` is unsupported, `CanReadFrontmostApp` is `false`, `FrontmostApp` is the zero `FrontmostAppInfo{}`, and `Require("frontmost_app", caps.FrontmostApp)` returns a `*CapabilityError` wrapping `errors.ErrUnsupported`.
   - When `FrontmostApp` is `Partial` on wlroots (`zwlr_foreign_toplevel_manager_v1` v2+), `PID` is explicitly `0` (never guessed from `/proc` or Xwayland).
   - When `IdleTime` is unsupported (such as Sway/Hyprland exposing only `ext_idle_notifier_v1`), `CanReadIdleTime` is `false` and `ItemIdleTime` dispatches `EventIdleTime{Duration: 0, Finished: false}`.
   - Under `XWayland`, desktop-wide X11 APIs (`_NET_ACTIVE_WINDOW`, `MIT-SCREEN-SAVER`, `XInput2` raw root events, `XQueryPointer`, `XGrabKey`) are refused even if the Xwayland server answers them, because they observe only X11 clients and would lie about native Wayland apps.
2. **Fast-path registry gating**:
   - `probeWaylandGlobals()` in `wayland.go` performs a single private-queue `wl_registry` roundtrip per `GdkWaylandDisplay` so callers (`watchWaylandFrontmost`, `ensureWaylandColorServer`, `ProbeCompositorCapabilities`) check advertised global versions directly without triggering GTK callbacks or extra compositor roundtrips when a protocol is absent.

## Verification across compositors

### Portable capability matrix unit tests (all OSes)

`internal/platform/linux/compositor_caps_test.go` has no Linux build constraint and runs everywhere (including under `-race`):

```sh
go tool nsgo test ./internal/platform/linux -- -race -count=1 -run 'Test(DeriveCompositorCapabilitiesMatrix|ProtocolVersionGatingAndFallbacks|CompositorCapabilitiesImmutabilityAndConcurrency)'
```

It verifies GNOME/Mutter (with and without `IdleMonitor` / AppIndicator / GTK 4.24), KDE Plasma/KWin (with and without `libgtk4-layer-shell`), Sway and Hyprland (wlroots), bare/minimal Wayland compositors, full EWMH X11, bare Xvfb X11, XWayland isolation, and protocol version gates.

### Live compositor tests on Linux

- **wlroots (isolated headless Sway)**:
  ```sh
  WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1 sway &
  WAYLAND_DISPLAY=wayland-1 NSGO_FRONTMOST_WAYLAND_NATIVE=1 go tool nsgo test ./internal/platform/linux -- -run '^TestWaylandFrontmostTracksCompositor$'
  ```
- **Native X11 (isolated Xvfb + Openbox)**:
  ```sh
  xvfb-run -a sh -c 'openbox & sleep 1; NSGO_FRONTMOST_X11_NATIVE=1 go tool nsgo test ./internal/platform/linux -- -run "^TestX11FrontmostTracksPlayerState$"'
  ```
- **GNOME Wayland and KDE Plasma Wayland**:
  Run `ProbeCompositorCapabilities(appID)` inside a live GNOME or KDE Wayland session (or inspect `Env.CanReadFrontmostApp`, `Env.CanReadIdleTime`, `Env.WindowCapabilities`, and `Env.Displays[*].HDRSupported`) to verify live registry globals, D-Bus `Mutter.IdleMonitor` / `org.freedesktop.ScreenSaver`, `StatusNotifierWatcher`, and `GlobalShortcuts` / `Screenshot` portal versions.
