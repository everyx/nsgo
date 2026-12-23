// Package testhost is where a backend built for `nsgo test -target` (the
// nsgotest build tag) offers its test host, and where nsgotest finds it:
// the platform's loop on the main thread, an app shown on a real surface,
// and native input at the surface's points.
package testhost

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Host is a backend's test host.
type Host interface {
	// Main runs the platform's loop on the calling goroutine, the main thread, and run on another; it ends the process with run's code once run has returned, never before, as run holds a TestMain's teardown (nsgotest.MainFunc).
	Main(run func() int)
	// Open shows app on a new surface as the backend's Run does, with
	// o's size and what it observes.
	Open(app func(cx *core.Scope) core.Node, o Options) (Surface, error)
	// Several reports whether a process opens several surfaces: a
	// desktop's windows; a phone and a page show one.
	Several() bool
}

// WindowHost is a Host whose apps can open their own windows, as Run
// does with core.RootOptions.Windows. app says whether StartApp supplied
// an app function; macOS uses its own windowless surface in either case.
// The main window opens at the platform's default size when Options.Size is zero.
type WindowHost interface {
	Host
	OpensWindows(app bool) bool
}

// Options are what a test opens an app with.
type Options struct {
	// CheckCommits enables full-layout diagnostics for this app only.
	CheckCommits bool
	// Cleanup registers the app engine's synchronous teardown with the test.
	Cleanup func(func())
	// Errorf fails the test if the host cannot perform an operation.
	Errorf func(string, ...any)
	// Updater is the test's updater snapshot, not the installed app's updater.
	Updater core.UpdaterState
	// UpdaterMirrors are the test's nsgo.yaml updates.mirrors.
	UpdaterMirrors []string
	Size           driver.Size
	// Windows runs the app with the windowless surface that opens its windows.
	Windows bool
	// Environment pins what the test sets over what the platform reports,
	// from the first frame.
	Environment EnvironmentPin
	// Storage seeds the app's storage; in memory when nil.
	Storage *core.Store
	// Secrets is the app's secure store, in place of the machine's; one in memory when nil.
	Secrets driver.SecretStore
	// DiskSpace is the storage capacity the test sees on every target.
	DiskSpace driver.DiskSpaceResult
	// UserDirs pins core.Scope.UserDir's folders, one left out unavailable; nil gives each a directory of the test's temporary one.
	UserDirs map[core.StandardDir]string
	// Observe sees every batch the engine sends, on the engine's goroutine, before the platform applies it; Event every event the platform reports to the engine, on the goroutine it reports from; FrameRate every preferred frame rate change the app requests (core.Scope.SetPreferredFrameRate). Each comes with the number of its surface: 0 for the first, the one Open opens, else the window or panel the app opened (driver.SurfaceConfig.ID). None may block.
	Observe   func(surface uint32, b *driver.MountBatch)
	Event     func(surface uint32, ev driver.Event)
	FrameRate func(surface uint32, rate core.FrameRateRange)
	// Host is the channel of the test's embedding host, nil without one.
	Host *core.Host
	// Clock is the test's, which the app's timers run on in place of the
	// system's: they fire as the test moves it.
	Clock core.Clock
	// TransitionEnds, when set, takes from the engine as the app starts a function reporting whether a view of the app's waits for its style transition to end before its OnTransitionEnd runs (core.Tree.PendingTransitionEnds), which a step takes Clock's frames for. It may be called on any goroutine but the engine's, and reports false once the engine ended.
	TransitionEnds func(pending func() bool)
	// StepFrame, when set, takes from the engine as the app starts a function that runs one display frame across the app's surfaces when any waits for one, stamped with the engine's clock, and waits for the resulting pass to commit before returning whether a frame ran. It may be called on any goroutine but the engine's.
	StepFrame func(step func() bool)
	// FPS measures the app with the backend's performance monitor and
	// logs its readings once a second (nsgo test -fps), where the backend
	// has one: macOS, iOS, Windows, Linux, Android and the web.
	FPS bool
	// PerfMark, when set, takes from the engine as the app starts a function
	// that partitions the app's PerfMonitor at a mark boundary and logs the
	// mark line in strict order with periodic perf snapshots. It may be
	// called on any goroutine.
	PerfMark func(mark func(string))
	// PickImages, when set, answers the photo picks the app asks for in place of the system's picker: done takes the files picked, none when the user cancels, and may be called on any goroutine. macOS, Windows and Linux use it; the other targets show their picker.
	PickImages func(driver.PickRequest, func([]driver.PickedFile))
	// PickFiles, when set, answers the file picks the app asks for in place of the system's picker: done takes the files picked, none when the user cancels, and may be called on any goroutine. macOS, Windows and Linux use it; the other targets show their picker.
	PickFiles func(driver.FilesRequest, func([]driver.File))
	// PickDirectories, when set, answers the folder picks the app asks for in place of the system's picker: done takes the folders picked, none when the user cancels, and may be called on any goroutine. macOS, Windows and Linux use it; the other targets show their picker.
	PickDirectories func(driver.DirectoriesRequest, func([]driver.Directory))
	// SaveFile, when set, answers the saves the app asks for in place of the system's save dialog: done takes the destination, "" when the user cancels, and may be called on any goroutine. macOS, Windows and Linux use it; the other targets show their dialog.
	SaveFile func(driver.SaveRequest, func(string))
	// TakePhoto, when set, answers the camera requests the app asks for in place of the system's camera: done takes the photo, an error, or nil for a cancellation, and may be called on any goroutine. Tests use it on every target.
	TakePhoto func(driver.PickRequest, func(*driver.PickedFile, error))
	// ScanCode, when set, answers the codes the app asks to scan in place of the platform's camera, on every target: done takes the code read, nil when the user closes the scanner, or why it failed, and may be called on any goroutine.
	ScanCode func(driver.ScanRequest, func(*driver.ScannedCode, error))
	// Answer, when set, sees each permission request (driver.ItemPermission and ItemNotificationPermission) and notification to show (ItemShowNotification) of the app's surfaces before the platform does, on every target, with the number of its surface as Observe has it, and reports whether the test answers it instead: the platform then never sees it, and the test answers through dispatch, on any goroutine, as the platform would. It runs on the engine's goroutine, may not block, and may not keep it.
	Answer func(surface uint32, it *driver.MountItem, dispatch func(driver.Event)) bool
}

// AnswerSave reports whether the test chose the destination. The surface
// still handles preflight and writing, as for a one-shot system chooser.
func (o *Options) AnswerSave(r driver.SaveRequest, id uint32, saves *driver.SavePreflights, dispatch func(driver.Event)) bool {
	if o.SaveFile == nil {
		return false
	}
	o.SaveFile(r, func(path string) {
		if path == "" {
			dispatch(driver.Event{Kind: driver.EventFiles, Count: id})
			return
		}
		go saves.Save(r, id, path, dispatch)
	})
	return true
}

// Surface is an app shown on a platform. Its methods act as the user
// does, with the platform's own input, at points of the surface (its top
// left is 0, 0), and return once the input is posted.
type Surface interface {
	// Press presses at at for hold (a tap when 0), as a finger or the mouse's primary button does, with mods held for the press only.
	Press(at driver.Point, hold time.Duration, mods driver.Modifiers) error
	// RightClick clicks the secondary button at at.
	RightClick(at driver.Point) error
	// Drag puts a finger or the primary button down at path[0], rests,
	// moves through the rest of path and lifts.
	Drag(path []driver.Point) error
	// Scroll scrolls the content under at by delta, as a wheel, a
	// trackpad or a drag that rests before it lifts does.
	Scroll(at driver.Point, delta driver.Point) error
	// Wheel turns a discrete mouse wheel over at by delta in points (the
	// scroll-offset change, opposite to content movement, matching Scroll),
	// with mods held; ErrNoMouse on targets without a mouse.
	Wheel(at, delta driver.Point, mods driver.Modifiers) error
	// Hover moves the mouse to at; a point outside the surface leaves it.
	Hover(at driver.Point) error
	// Type types text into the focused field, a key at a time.
	Type(text string) error
	// Compose has an input method compose text in the focused field
	// through the platform's text input client, as one marks what it
	// composes: "" ends the composition with nothing. Commit has it
	// commit text there, ending the composition. Both answer
	// ErrNoInputMethod where none can compose.
	Compose(text string) error
	Commit(text string) error
	// Key presses a key with modifiers, as the keymap names them:
	// "Enter", "Backspace", "Escape", "mod+a".
	Key(key string) error
	// Back goes back as the platform's back button, gesture or Escape.
	Back() error
	// Answer presses the button at index of the alert id shows, or
	// dismisses it with -1.
	Answer(id uint32, index int) error
	// ChooseMenu chooses the application menu's item id, as its menu bar
	// does; ErrNoMenu where the platform shows none.
	ChooseMenu(id uint32) error
	// ChooseDockMenu chooses the app icon menu's item id, as the Dock menu or the Jump List does; ErrNoMenu where the platform has none.
	ChooseDockMenu(id uint32) error
	// ChoosePopup chooses item id of the context menu showing, or closes it for 0, doing nothing when none shows; ErrNoMenu where the platform shows none.
	ChoosePopup(id uint32) error
	// Screenshot returns the surface as a PNG.
	Screenshot() ([]byte, error)
	// Animating reports whether the platform is still delivering input, applying
	// batches or running a finite animation, such as a transition or scroll glide.
	Animating() bool
	// Resize resizes the surface.
	Resize(size driver.Size) error
	// SetEnvironment replaces the test's overrides of the system environment.
	SetEnvironment(pin EnvironmentPin) error
	// Sync returns once the app's engine ran what was posted to it before and handed the resulting commits to the platform.
	Sync()
}

// BarrierSurface is an optional Surface interface exposing the engine's
// native-apply (WaitApplied) and on-screen presentation (WaitPresented)
// barriers for this surface. Targets that cannot observe a stage return an
// error matching errors.ErrUnsupported immediately instead of blocking.
type BarrierSurface interface {
	WaitApplied(ctx context.Context) error
	WaitPresented(ctx context.Context) error
}

// WindowSurfaces resolves the native test surface an app opened. It is
// implemented by the surface returned from a desktop test host's Open.
type WindowSurfaces interface {
	WindowSurface(id uint32) Surface
}

// CloseWindow is the native close-button action on a desktop test surface.
type CloseWindow interface {
	RequestClose() error
}

// KeyHoldSurface is a surface that presses one key and holds it (KeyDown), or lets it come up (KeyUp), as Key's two halves: a modifier it holds stays held through the keys after it until its KeyUp.
type KeyHoldSurface interface {
	KeyDown(key string) error
	KeyUp(key string) error
}

// AlertInputSurface is a surface that types into the field of the alert id shows (AlertConfig.Input) in place of its text, as a user would, then answers it as Answer does.
type AlertInputSurface interface {
	AnswerInput(id uint32, index int, text string) error
}

// KeyCodeSurface is a surface that presses a physical position, named as KeyboardEvent.code (KeyW), and holds it (KeyCodeDown) or lets it come up (KeyCodeUp): the platform's event carries the position's own code, so the app reads KeyEvent.Code, and a key name. On macOS, Windows, Linux and the web the platform's current keyboard layout names the key, as it does a real keyboard's, so KeyW is "z" on AZERTY, and name, the US layout's key there, is used only where the layout gives none; the other hosts report name. A modifier held both by KeyDown of its name and by KeyCodeDown of a position stays down until both let it go.
type KeyCodeSurface interface {
	KeyCodeDown(code, name string) error
	KeyCodeUp(code, name string) error
}

// OpenLinksSurface delivers links to the app under test as the system would.
type OpenLinksSurface interface {
	OpenLinks(links []string)
}

// MouseButtonSurface is a surface that presses one mouse button at a point and holds it (MouseDown), or lets it come up (MouseUp), with optional modifiers.
type MouseButtonSurface interface {
	MouseDown(at driver.Point, button driver.MouseButton, mods driver.Modifiers) error
	MouseUp(at driver.Point, button driver.MouseButton, mods driver.Modifiers) error
}

// PressHoldSurface is a surface that holds a press at a point while during runs
// once press-down has been delivered and synced to the engine, then releases the
// press after at least hold has elapsed.
type PressHoldSurface interface {
	PressWhile(at driver.Point, hold time.Duration, mods driver.Modifiers, during func()) error
}

// BlurWindowSurface is a surface whose window can lose focus in a test, releasing held keys and mouse buttons as the platform does on focus loss.
type BlurWindowSurface interface {
	BlurWindow() error
}

// TabBarSurface chooses one of the native tab bar's items by index.
type TabBarSurface interface {
	SelectTab(id driver.NodeID, index int) error
}

// TextSelectionSurface moves the focused native field's selection in UTF-16
// units and returns the range the field reports. Its normal selection callback
// runs when subscribed; the returned range also updates models without one.
type TextSelectionSurface interface {
	SelectRange(selection driver.TextRange) (driver.TextRange, error)
}

// SharedItemsSurface delivers an incoming share to the app under test.
type SharedItemsSurface interface {
	ReceiveShare(items []driver.SharedItem)
}

// PinchSurface is implemented by test hosts that can drive the platform's gesture path for a pinch at a point in the surface.
type PinchSurface interface {
	Pinch(at driver.Point, scales []float32) error
}

// KeyboardSurface is a surface whose window takes the keyboard only while its app is active, as macOS's does.
type KeyboardSurface interface {
	// PrepareKeyboard activates the app and waits for its window to take the keyboard when the run opted in to that (nsgo test -target macos -activate), and does nothing otherwise.
	PrepareKeyboard() error
	// FocusRefusal names the cause after a click left a field without the focus: an inactive app the run did not opt in to activating. It is nil otherwise.
	FocusRefusal() error
}

// MediaSurface is a surface whose app can publish system media controls.
type MediaSurface interface {
	MediaCommand(revision uint32, command driver.MediaCommand)
}

// WebProcessSurface ends the engine's content process showing the page of the web view id, as the system does when it reclaims memory, so the test sees the platform report it and recover.
type WebProcessSurface interface {
	EndWebProcess(id driver.NodeID) error
}

// QuitSurface sends a user or system quit request to the test's app without ending the test host.
type QuitSurface interface {
	RequestQuit(id uint32, forced bool)
}

// PointerLockSurface sends device motion through the surface's active lock.
type PointerLockSurface interface {
	PointerDelta(dx, dy float64)
}

// TraySurface clicks a tray icon on a desktop target through the platform's
// native tray click path. button is MouseButtonLeft for a primary click or
// MouseButtonRight for a secondary click.
type TraySurface interface {
	ClickTray(id uint32, button driver.MouseButton) error
}

// HeldDragSurface rests a finger or the primary button at path[0] for hold
// before it moves through the rest of path and lifts, so a platform's own
// drag and drop starts as it does after a long press.
type HeldDragSurface interface {
	HeldDrag(path []driver.Point, hold time.Duration) error
}

// SwipeSurface delivers a fast touch swipe along path at step points per frame
// (lifting while moving, without resting before release) so touch scroll views
// enter native fling momentum.
type SwipeSurface interface {
	Swipe(path []driver.Point, step driver.Points) error
}

// ScreenshotResult is a surface screenshot with metadata about how the host captured it.
type ScreenshotResult struct {
	PNG      []byte
	Fallback bool
}

// DetailedScreenshotSurface is implemented by test hosts whose screenshot capture may fall back to a degraded path, such as AppKit cacheDisplayInRect: on macOS when WindowServer's composite is unavailable.
type DetailedScreenshotSurface interface {
	ScreenshotDetailed() (ScreenshotResult, error)
}

// SessionDiagnosticSurface is implemented by test hosts that can report a
// concise, privacy-safe GUI session diagnostic line (for example, macOS GUI
// session screen-lock state) when a native test step, wait or assertion fails.
// Implementations must not include user identifiers or sensitive session data.
type SessionDiagnosticSurface interface {
	SessionDiagnostic() string
}

var host Host

// ErrNoMenu is a platform's answer to a menu step where it shows no
// native menus: a phone's, or the web's.
var ErrNoMenu = errors.New("the platform shows no native menus")

// ErrNoMouse is a wheel step's answer on a platform without a mouse,
// such as a phone, a watch or a TV.
var ErrNoMouse = errors.New("the platform has no mouse wheel")

// ErrNoTray is a tray step's answer where the machine has no tray host
// available for the test, such as Linux without a D-Bus session bus.
var ErrNoTray = errors.New("no tray host is available on this machine")

// ErrNoInputMethod is a composition step's answer where the machine has no
// input method to compose with, as Windows without an IME.
var ErrNoInputMethod = errors.New("no input method composes on this machine")

// RequireInputMethodEnv is the strict CI environment variable that turns
// ErrNoInputMethod into a test failure instead of a skip so CJK IME coverage
// cannot silently vanish on provisioned runners (#3823).
const RequireInputMethodEnv = "NSGO_REQUIRE_IME"

// RequireInputMethod reports whether NSGO_REQUIRE_IME=1 is set in the process
// environment.
func RequireInputMethod() bool {
	return os.Getenv(RequireInputMethodEnv) == "1"
}

// ErrSurfaceClosed is a screenshot's answer when its surface closed
// before or while it was taken.
var ErrSurfaceClosed = errors.New("the surface is closed")

// WheelSteps converts a point delta into discrete mouse wheel steps of unit
// points, keeping a non-zero delta at least one step in its sign.
func WheelSteps(delta, unit driver.Points) int32 {
	if delta == 0 || unit <= 0 {
		return 0
	}
	v := math.Round(float64(delta) / float64(unit))
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	if n := int32(v); n != 0 {
		return n
	}
	if delta > 0 {
		return 1
	}
	return -1
}

// Register makes h the test host; a backend's init calls it.
func Register(h Host) { host = h }

// Current returns the test host, or nil when the backend linked has none.
func Current() Host { return host }

// EnvironmentPin keeps a whole environment distinct from overrides of
// individual fields. The zero value leaves the platform's environment alone.
type EnvironmentPin struct {
	Full *driver.Environment
	// VerticalBarEdge takes precedence over Full's edge, including when
	// explicitly Unspecified to keep the platform's edge.
	VerticalBarEdge *driver.VerticalBarEdge
	// InterfaceOrientation takes precedence over Full's orientation, including
	// when explicitly 0 to keep the platform's orientation.
	InterfaceOrientation *driver.Orientation
	// Locale, the Locale option's, takes precedence over Full's locale.
	Locale *string
}

// Pin applies the test's overrides to env as the platform reports it.
// The OS, idiom, safe area and other fields not pinned stay the platform's.
func Pin(env driver.Environment, p EnvironmentPin) driver.Environment {
	edge := driver.VerticalBarUnspecified
	var orientation driver.Orientation
	if pin := p.Full; pin != nil {
		env.Dark, env.ReduceMotion, env.IncreaseContrast = pin.Dark, pin.ReduceMotion, pin.IncreaseContrast
		env.AccentColor = pin.AccentColor
		// The test's dynamic colors, none when it gives none, so the device's wallpaper reaches no test that pins its environment.
		env.DynamicColors = pin.DynamicColors
		env.Captions, env.MonoAudio, env.DifferentiateWithoutColor = pin.Captions, pin.MonoAudio, pin.DifferentiateWithoutColor
		env.DimFlashingLights, env.SwitchControl = pin.DimFlashingLights, pin.SwitchControl
		env.Camera, env.ScanCode, env.CameraPreview = pin.Camera, pin.ScanCode, pin.CameraPreview
		env.ThermalState, env.LowPowerMode = pin.ThermalState, pin.LowPowerMode
		env.Battery = pin.Battery
		env.HapticPatterns = pin.HapticPatterns
		env.PrimarySelection, env.PrimaryPaste = pin.PrimarySelection, pin.PrimaryPaste
		env.HardwareKeyboard = pin.HardwareKeyboard
		env.LaunchedAtLogin, env.FrontmostApp, env.CanReadFrontmostApp = pin.LaunchedAtLogin, pin.FrontmostApp, pin.CanReadFrontmostApp
		if pin.Network != nil {
			env.Network = pin.Network
		}
		if pin.Displays != nil {
			env.Displays, env.DisplayID = pin.Displays, pin.DisplayID
		}
		if pin.Cameras != nil {
			env.Cameras = pin.Cameras
		}
		if pin.Locale != "" {
			env.Locale = pin.Locale
		}
		if pin.FontScale != 0 {
			env.FontScale = pin.FontScale
		}
		if pin.DeviceName != "" {
			env.DeviceName = pin.DeviceName
		}
		if pin.DeviceModel != "" {
			env.DeviceModel = pin.DeviceModel
		}
		edge = pin.VerticalBarEdge
		orientation = driver.SingleOrientation(pin.InterfaceOrientation)
	}
	if p.Locale != nil {
		env.Locale = *p.Locale
	}
	if p.VerticalBarEdge != nil {
		edge = *p.VerticalBarEdge
	}
	if edge != driver.VerticalBarUnspecified {
		env.VerticalBarEdge = edge
	}
	if p.InterfaceOrientation != nil {
		orientation = driver.SingleOrientation(*p.InterfaceOrientation)
	}
	if orientation != 0 {
		env.InterfaceOrientation = orientation
	}
	return env
}

// MakeUserDirs makes a directory in dir for each of the user's folders, named as macOS names them, for a test to use in place of the user's.
func MakeUserDirs(dir string) map[core.StandardDir]string {
	names := map[core.StandardDir]string{
		core.DocumentsDir: "Documents", core.DownloadsDir: "Downloads", core.DesktopDir: "Desktop",
		core.PicturesDir: "Pictures", core.MusicDir: "Music", core.VideosDir: "Movies",
	}
	dirs := make(map[core.StandardDir]string, len(names))
	for d, name := range names {
		path := filepath.Join(dir, name)
		if os.MkdirAll(path, 0o755) == nil {
			dirs[d] = path
		}
	}
	return dirs
}
