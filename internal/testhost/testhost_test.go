package testhost

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPinFullEnvironment(t *testing.T) {
	platform := driver.Environment{
		OS: driver.OSMacOS, Idiom: driver.IdiomDesktop, SafeArea: driver.Edges{Top: 20},
		Dark: true, ReduceMotion: true, IncreaseContrast: true,
		Captions: true, MonoAudio: true, DifferentiateWithoutColor: true, DimFlashingLights: true, SwitchControl: true,
		Camera: true, ScanCode: true, CameraPreview: true, HapticPatterns: true, HardwareKeyboard: true,
		PrimarySelection: true, PrimaryPaste: true,
		ThermalState: driver.ThermalSerious, LowPowerMode: driver.LowPowerOn,
		Battery:         driver.Battery{Level: 0.9, State: driver.BatteryUnplugged},
		LaunchedAtLogin: true, FrontmostApp: driver.FrontmostAppInfo{ID: "com.apple.Terminal", PID: 7}, CanReadFrontmostApp: true,
		Locale: "en-US", FontScale: 1, DeviceName: "Ada's Mac", DeviceModel: "Mac15,7",
	}
	got := Pin(platform, EnvironmentPin{Full: &driver.Environment{OS: driver.OSIOS, Idiom: driver.IdiomPhone}})
	want := driver.Environment{
		OS: platform.OS, Idiom: platform.Idiom, SafeArea: platform.SafeArea,
		Locale: platform.Locale, FontScale: platform.FontScale, DeviceName: platform.DeviceName, DeviceModel: platform.DeviceModel,
	}
	if !got.Equal(want) {
		t.Errorf("full zero-valued pin = %+v, want %+v", got, want)
	}

	full := driver.Environment{
		Dark: true, ReduceMotion: true, IncreaseContrast: true,
		Captions: true, MonoAudio: true, DifferentiateWithoutColor: true, DimFlashingLights: true, SwitchControl: true,
		Camera: true, ScanCode: true, CameraPreview: true, HapticPatterns: true, HardwareKeyboard: true,
		PrimarySelection: true, PrimaryPaste: true,
		ThermalState: driver.ThermalCritical, LowPowerMode: driver.LowPowerOn,
		Battery:         driver.Battery{Level: 0.2, State: driver.BatteryCharging},
		LaunchedAtLogin: true, FrontmostApp: driver.FrontmostAppInfo{ID: "editor", FullScreen: true}, CanReadFrontmostApp: true,
		Locale: "fr-FR", FontScale: 1.5, DeviceName: "Test phone", DeviceModel: "Pixel 8", VerticalBarEdge: driver.VerticalBarTrailing,
	}
	got = Pin(driver.Environment{OS: driver.OSMacOS}, EnvironmentPin{Full: &full})
	want = full
	want.OS = driver.OSMacOS
	if !got.Equal(want) {
		t.Errorf("full nonzero pin = %+v, want %+v", got, want)
	}
}

func TestPinPartialEnvironment(t *testing.T) {
	platform := driver.Environment{
		OS: driver.OSIOS, Idiom: driver.IdiomTablet, VerticalBarEdge: driver.VerticalBarLeading,
		Dark: true, ReduceMotion: true, Camera: true, ScanCode: true, CameraPreview: true,
		ThermalState: driver.ThermalSerious, LowPowerMode: driver.LowPowerOn,
		Battery:  driver.Battery{Level: 0.9, State: driver.BatteryUnplugged},
		Displays: []driver.DisplayInfo{{ID: "iPad", RefreshRate: 120}}, DisplayID: "iPad",
	}
	trailing, unspecified := driver.VerticalBarTrailing, driver.VerticalBarUnspecified
	for _, tc := range []struct {
		name string
		pin  EnvironmentPin
		edge driver.VerticalBarEdge
	}{
		{"no options", EnvironmentPin{}, driver.VerticalBarLeading},
		{"edge only", EnvironmentPin{VerticalBarEdge: &trailing}, driver.VerticalBarTrailing},
		{"unspecified edge only", EnvironmentPin{VerticalBarEdge: &unspecified}, driver.VerticalBarLeading},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := platform
			want.VerticalBarEdge = tc.edge
			if got := Pin(platform, tc.pin); !got.Equal(want) {
				t.Errorf("partially pinned environment = %+v, want %+v", got, want)
			}
		})
	}

	full := driver.Environment{Dark: true, VerticalBarEdge: driver.VerticalBarTrailing}
	got := Pin(platform, EnvironmentPin{Full: &full, VerticalBarEdge: &unspecified})
	if got.VerticalBarEdge != platform.VerticalBarEdge || !got.Dark || got.Camera {
		t.Errorf("unspecified edge over full pin: edge = %v, dark = %v, camera = %v; want native edge %v, dark and no camera",
			got.VerticalBarEdge, got.Dark, got.Camera, platform.VerticalBarEdge)
	}

	locale := "ja-JP"
	want := platform
	want.Locale = locale
	if got := Pin(platform, EnvironmentPin{Locale: &locale}); !got.Equal(want) {
		t.Errorf("locale-only pin = %+v, want %+v", got, want)
	}
	full = driver.Environment{Dark: true, Locale: "fr-FR"}
	if got := Pin(platform, EnvironmentPin{Full: &full, Locale: &locale}); got.Locale != locale || !got.Dark {
		t.Errorf("locale over full pin: locale = %q, dark = %v; want %q and dark", got.Locale, got.Dark, locale)
	}

	platform.InterfaceOrientation = driver.OrientationPortrait
	left, right, zero := driver.OrientationLandscapeLeft, driver.OrientationLandscapeRight, driver.Orientation(0)
	for _, tc := range []struct {
		name string
		pin  EnvironmentPin
		want driver.Orientation
	}{
		{"default keeps platform", EnvironmentPin{}, driver.OrientationPortrait},
		{"orientation only", EnvironmentPin{InterfaceOrientation: &left}, driver.OrientationLandscapeLeft},
		{"zero orientation keeps platform", EnvironmentPin{InterfaceOrientation: &zero}, driver.OrientationPortrait},
		{"full orientation", EnvironmentPin{Full: &driver.Environment{InterfaceOrientation: right}}, driver.OrientationLandscapeRight},
		{"zero over full keeps platform", EnvironmentPin{Full: &driver.Environment{InterfaceOrientation: right}, InterfaceOrientation: &zero}, driver.OrientationPortrait},
		{"override over full", EnvironmentPin{Full: &driver.Environment{InterfaceOrientation: right}, InterfaceOrientation: &left}, driver.OrientationLandscapeLeft},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Pin(platform, tc.pin).InterfaceOrientation; got != tc.want {
				t.Errorf("InterfaceOrientation = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPinDisplay(t *testing.T) {
	platform := driver.Environment{Displays: []driver.DisplayInfo{{ID: "platform", RefreshRate: 60}}, DisplayID: "platform"}
	pin := driver.Environment{Displays: []driver.DisplayInfo{{ID: "test", RefreshRate: 120}}, DisplayID: "test"}
	if got := Pin(platform, EnvironmentPin{Full: &pin}); got.DisplayID != pin.DisplayID || !slices.Equal(got.Displays, pin.Displays) {
		t.Errorf("pinned display = %q in %+v", got.DisplayID, got.Displays)
	}
	if got := Pin(platform, EnvironmentPin{Full: &driver.Environment{DisplayID: "not-pinned"}}); got.DisplayID != platform.DisplayID || !slices.Equal(got.Displays, platform.Displays) {
		t.Errorf("platform display = %q in %+v", got.DisplayID, got.Displays)
	}
	if got := Pin(platform, EnvironmentPin{Full: &driver.Environment{Displays: []driver.DisplayInfo{}}}); got.DisplayID != "" || got.Displays == nil || len(got.Displays) != 0 {
		t.Errorf("explicitly empty display list = %q in %+v", got.DisplayID, got.Displays)
	}
}

// A test pins the camera preview's availability as the camera's, and its cameras only when it lists some.
func TestPinCameraPreview(t *testing.T) {
	platform := driver.Environment{CameraPreview: true, Cameras: []driver.CameraDevice{{ID: "built-in", Name: "FaceTime HD Camera"}}}
	if got := Pin(platform, EnvironmentPin{Full: &driver.Environment{}}); got.CameraPreview || !slices.Equal(got.Cameras, platform.Cameras) {
		t.Errorf("unpinned: preview %v, cameras %+v", got.CameraPreview, got.Cameras)
	}
	pin := driver.Environment{CameraPreview: true, Cameras: []driver.CameraDevice{{ID: "test", Name: "Test Camera"}}}
	if got := Pin(driver.Environment{}, EnvironmentPin{Full: &pin}); !got.CameraPreview || !slices.Equal(got.Cameras, pin.Cameras) {
		t.Errorf("pinned: preview %v, cameras %+v", got.CameraPreview, got.Cameras)
	}
}

func TestWheelSteps(t *testing.T) {
	cases := []struct {
		delta, unit driver.Points
		want        int32
	}{
		{0, 40, 0},
		{120, 0, 0},
		{120, 40, 3},
		{-120, 40, -3},
		{40, 40, 1},
		{10, 40, 1},
		{-10, 40, -1},
		{120, 99, 1},
		{-200, 99, -2},
	}
	for _, tc := range cases {
		if got := WheelSteps(tc.delta, tc.unit); got != tc.want {
			t.Errorf("WheelSteps(%v, %v) = %d, want %d", tc.delta, tc.unit, got, tc.want)
		}
	}
}
