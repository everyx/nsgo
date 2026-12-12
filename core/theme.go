package core

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core/internal/parse"
)

// Palette is a theme's colors in one appearance. Its roles are NSGo's;
// Colors holds the ones a component library or an app adds, by name.
type Palette struct {
	// Background is the page; Surface a card or control on it, under
	// the pointer and held down.
	Background, Surface, SurfaceHover, SurfacePressed Color
	Border                                            Color
	Text, TextMuted                                   Color
	// Accent is the accent fill, AccentText what is drawn on it.
	Accent, AccentHover, AccentPressed, AccentText Color
	Danger, Warning, Success                       Color
	// Selection is selected text's, Focus a focus ring's and Scrollbar a
	// scroll indicator's.
	Selection, Focus, Scrollbar Color
	// Colors are roles by name past the ones above, such as "inset".
	Colors map[string]Color
}

// paletteRole returns the Palette field pointer for a role name in lower camel case, or nil.
func (p *Palette) rolePtr(name string) *Color {
	switch name {
	case "background":
		return &p.Background
	case "surface":
		return &p.Surface
	case "surfaceHover":
		return &p.SurfaceHover
	case "surfacePressed":
		return &p.SurfacePressed
	case "border":
		return &p.Border
	case "text":
		return &p.Text
	case "textMuted":
		return &p.TextMuted
	case "accent":
		return &p.Accent
	case "accentHover":
		return &p.AccentHover
	case "accentPressed":
		return &p.AccentPressed
	case "accentText":
		return &p.AccentText
	case "danger":
		return &p.Danger
	case "warning":
		return &p.Warning
	case "success":
		return &p.Success
	case "selection":
		return &p.Selection
	case "focus":
		return &p.Focus
	case "scrollbar":
		return &p.Scrollbar
	}
	return nil
}

func isPaletteRole(name string) bool {
	var zero Palette
	return zero.rolePtr(name) != nil
}

// Color returns the role named name: a field's name in lower camel case
// ("surfaceHover") or one of Colors, and whether the palette has it.
func (p *Palette) Color(name string) (Color, bool) {
	if ptr := p.rolePtr(name); ptr != nil {
		return *ptr, true
	}
	c, ok := p.Colors[name]
	return c, ok
}

// ColorNames are the names Color takes: the roles' and Colors', sorted.
func (p *Palette) ColorNames() []string {
	names := []string{
		"accent", "accentHover", "accentPressed", "accentText",
		"background", "border", "danger", "focus", "scrollbar",
		"selection", "success", "surface", "surfaceHover",
		"surfacePressed", "text", "textMuted", "warning",
	}
	for n := range p.Colors {
		if !isPaletteRole(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// SetColor sets the role named name, as Color names it.
func (p *Palette) SetColor(name string, c Color) {
	if ptr := p.rolePtr(name); ptr != nil {
		*ptr = c
		return
	}
	if p.Colors == nil {
		p.Colors = map[string]Color{}
	}
	p.Colors[name] = c
}

// knowsColor reports whether a class may name name: the parsed subtree's theme or the host's tokens define it.
func (t *tailwindTheme) knowsColor(name string) bool {
	return t.palette.hasColor(name) || t.hostColors.has(name)
}

// hasColor reports names defined by this theme in either appearance.
func (t *Theme) hasColor(name string) bool {
	if t == nil {
		return false
	}
	_, light := t.Light.Color(name)
	_, dark := t.Dark.Color(name)
	return light || dark
}

// clone returns p with a Colors of its own.
func (p Palette) clone() Palette {
	p.Colors = maps.Clone(p.Colors)
	return p
}

// Theme is a look in both appearances: a palette for each, the corner
// radius components start from and font families, empty for the
// system's. Scope.SetTheme gives it to a subtree; treat a theme given as
// read-only.
type Theme struct {
	Light, Dark Palette
	Radius      Points
	Sans, Mono  string
	// Tokens are the theme's design tokens that are no colors, by name:
	// lengths ("12px") and font families, as a shadcn/ui theme file's
	// theme section names them.
	Tokens map[string]string
	// Tailwind is the Tailwind theme the subtree's classes resolve
	// against; nil is Tailwind's default.
	Tailwind *Tailwind
}

// Clone returns a copy of t that shares nothing with it.
func (t *Theme) Clone() *Theme {
	c := *t
	c.Light, c.Dark = t.Light.clone(), t.Dark.clone()
	c.Tokens = maps.Clone(t.Tokens)
	return &c
}

// DefaultTheme returns NSGo's theme, which a tree shows until the app
// sets one: neutral grays with a blue accent. Its Colors hold shadcn/ui's
// tokens, which theme files and classes name, and the roles package ui's
// components read (ui.Colors): insets and tracks recess with the text's
// color, fields take the border, hairlines a fainter text color, light
// is the inverse of the page.
func DefaultTheme() *Theme {
	text, dark := RGB(0x333333), RGB(0xeaeaea)
	t := &Theme{
		Light: Palette{
			Background: RGB(0xffffff), Surface: RGB(0xffffff), SurfaceHover: text.Faded(0.08), SurfacePressed: text.Faded(0.14),
			Border: text.Faded(0.16), Text: text, TextMuted: text.Faded(0.55),
			Accent: RGB(0x007aff), AccentHover: RGB(0x006be0), AccentPressed: RGB(0x005cbf), AccentText: RGB(0xffffff),
			Danger: RGB(0xb4444c), Warning: RGB(0xb45309), Success: RGB(0x059669),
			Selection: RGBA(0x007aff, 0.22), Focus: RGBA(0x007aff, 0.55), Scrollbar: text.Faded(0.30),
		},
		Dark: Palette{
			Background: RGB(0x1f1f1f), Surface: RGB(0x292929), SurfaceHover: dark.Faded(0.08), SurfacePressed: dark.Faded(0.14),
			Border: dark.Faded(0.16), Text: dark, TextMuted: dark.Faded(0.55),
			Accent: RGB(0x0a84ff), AccentHover: RGB(0x2793ff), AccentPressed: RGB(0x0974e0), AccentText: RGB(0xffffff),
			Danger: RGB(0xe58f95), Warning: RGB(0xe6b567), Success: RGB(0x79bea1),
			Selection: RGBA(0x0a84ff, 0.24), Focus: RGBA(0x0a84ff, 0.8), Scrollbar: dark.Faded(0.35),
		},
		Radius: 8,
	}
	for name, c := range defaultShadcnLight() {
		if !isPaletteRole(name) {
			t.Light.SetColor(name, c)
		}
	}
	for name, c := range defaultShadcnDark() {
		if !isPaletteRole(name) {
			t.Dark.SetColor(name, c)
		}
	}
	for name, c := range map[string]Color{
		"inset": RGB(0xf1f1f1), "raised": RGB(0xffffff), "field": RGB(0xfdfdfd), "fieldBorder": t.Light.Border,
		"line": text.Faded(0.12), "faint": text.Faded(0.38), "accentFill": RGB(0x007aff),
		"light": RGB(0x333333), "onLight": RGB(0xffffff), "track": text.Faded(0.25), "knob": RGB(0xffffff),
		"code": RGB(0x373737), "info": RGB(0x0891b2), "down": RGB(0xb4444c),
	} {
		t.Light.SetColor(name, c)
	}
	for name, c := range map[string]Color{
		"inset": RGB(0x282828), "raised": RGB(0x333333), "field": RGB(0x242424), "fieldBorder": t.Dark.Border,
		"line": dark.Faded(0.10), "faint": dark.Faded(0.38), "accentFill": RGB(0x0a84ff),
		"light": RGB(0xeaeaea), "onLight": RGB(0x1f1f1f), "track": dark.Faded(0.28), "knob": RGB(0xf5f5f5),
		"code": RGB(0xdddddd), "info": RGB(0x64d2ff), "down": RGB(0xe58f95),
	} {
		t.Dark.SetColor(name, c)
	}
	return t
}

// defaultShadcnLight and defaultShadcnDark are shadcn/ui's neutral tokens, NSH's
// defaults, which a theme file replaces. Those that name a role of the
// palette's (background, border, accent) keep NSGo's.
func defaultShadcnLight() map[string]Color {
	return map[string]Color{
		"foreground": RGB(0x0a0a0a), "card": RGB(0xffffff), "card-foreground": RGB(0x0a0a0a), "popover": RGB(0xffffff),
		"popover-foreground": RGB(0x0a0a0a), "primary": RGB(0x171717), "primary-foreground": RGB(0xfafafa),
		"secondary": RGB(0xf5f5f5), "secondary-foreground": RGB(0x171717), "muted": RGB(0xf5f5f5),
		"muted-foreground": RGB(0x737373), "accent-foreground": RGB(0x171717), "destructive": RGB(0xe7000b),
		"input": RGB(0xe5e5e5), "ring": RGB(0xa1a1a1), "chart-1": RGB(0xf54900), "chart-2": RGB(0x009689),
		"chart-3": RGB(0x104e64), "chart-4": RGB(0xffb900), "chart-5": RGB(0xfe9a00), "sidebar": RGB(0xfafafa),
		"sidebar-foreground": RGB(0x0a0a0a), "sidebar-primary": RGB(0x171717), "sidebar-primary-foreground": RGB(0xfafafa),
		"sidebar-accent": RGB(0xf5f5f5), "sidebar-accent-foreground": RGB(0x171717), "sidebar-border": RGB(0xe5e5e5),
		"sidebar-ring": RGB(0xa1a1a1),
	}
}

func defaultShadcnDark() map[string]Color {
	return map[string]Color{
		"foreground": RGB(0xfafafa), "card": RGB(0x171717), "card-foreground": RGB(0xfafafa), "popover": RGB(0x171717),
		"popover-foreground": RGB(0xfafafa), "primary": RGB(0xe5e5e5), "primary-foreground": RGB(0x171717),
		"secondary": RGB(0x262626), "secondary-foreground": RGB(0xfafafa), "muted": RGB(0x262626),
		"muted-foreground": RGB(0xa1a1a1), "accent-foreground": RGB(0xfafafa), "destructive": RGB(0xff6467),
		"input": RGBA(0xffffff, 0.15), "ring": RGB(0x737373), "chart-1": RGB(0x1447e6), "chart-2": RGB(0x00bc7d),
		"chart-3": RGB(0xfe9a00), "chart-4": RGB(0xad46ff), "chart-5": RGB(0xff2056), "sidebar": RGB(0x171717),
		"sidebar-foreground": RGB(0xfafafa), "sidebar-primary": RGB(0x1447e6), "sidebar-primary-foreground": RGB(0xfafafa),
		"sidebar-accent": RGB(0x262626), "sidebar-accent-foreground": RGB(0xfafafa), "sidebar-border": RGBA(0xffffff, 0.1),
		"sidebar-ring": RGB(0x737373),
	}
}

// ParseTheme reads a theme file over DefaultTheme: radius, sans and
// mono, and light and dark maps of role names, as Palette.Color names
// them, to CSS colors. YAML reads JSON as well.
//
//	radius: 8
//	light:
//	  accent: "#007aff"
//	  inset: "#f1f1f1"
//	dark:
//	  accent: "#0a84ff"
//
// It reads a shadcn/ui theme file too, as NSH's apps name theirs: the
// CSS variables of cssVars' theme, light and dark sections, where a
// value may name another (var(--brand)) and dark's go over light's. A
// variable that is a color is a role of the palettes; the others are
// Tokens, radius and font-sans and font-mono setting Radius, Sans and
// Mono too.
func ParseTheme(data []byte) (*Theme, error) {
	raw, err := parse.YAML(data)
	if err != nil {
		return nil, fmt.Errorf("core: theme: %w", err)
	}
	var root map[string]any
	if raw != nil {
		var ok bool
		if root, ok = raw.(map[string]any); !ok {
			return nil, fmt.Errorf("core: theme: expected a mapping")
		}
	}
	t := DefaultTheme()
	if v, ok := root["radius"]; ok && v != nil {
		r, err := twNumber[Points](v, "radius")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		t.Radius = r
	}
	if v, ok := root["sans"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("core: theme: sans must be a string")
		}
		if s != "" {
			t.Sans = s
		}
	}
	if v, ok := root["mono"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("core: theme: mono must be a string")
		}
		if s != "" {
			t.Mono = s
		}
	}
	for _, m := range []struct {
		p    *Palette
		name string
	}{{&t.Light, "light"}, {&t.Dark, "dark"}} {
		colors, err := parse.StringMap(root[m.name], m.name)
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		for name, v := range colors {
			c, err := ParseColor(v)
			if err != nil {
				return nil, fmt.Errorf("core: theme: %s.%s: %w", m.name, name, err)
			}
			m.p.SetColor(name, c)
		}
	}
	if cv := root["cssVars"]; cv != nil {
		vars, ok := cv.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("core: theme: cssVars must be a map")
		}
		themeVars, err := parse.StringMap(vars["theme"], "cssVars.theme")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		lightVars, err := parse.StringMap(vars["light"], "cssVars.light")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		darkVars, err := parse.StringMap(vars["dark"], "cssVars.dark")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		if len(themeVars)+len(lightVars)+len(darkVars) > 0 {
			if err := t.readVars(themeVars, lightVars, darkVars); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

// readVars sets t from a shadcn/ui theme's CSS variables.
func (t *Theme) readVars(theme, light, dark map[string]string) error {
	lightVars := maps.Clone(theme)
	if lightVars == nil {
		lightVars = map[string]string{}
	}
	maps.Copy(lightVars, light)
	darkVars := maps.Clone(lightVars)
	maps.Copy(darkVars, dark)
	for _, a := range []struct {
		p    *Palette
		vars map[string]string
	}{{&t.Light, lightVars}, {&t.Dark, darkVars}} {
		for name := range a.vars {
			v, err := resolveVar(a.vars, name, 0)
			if err != nil {
				return fmt.Errorf("core: theme: --%s: %w", name, err)
			}
			if c, err := ParseColor(v); err == nil {
				a.p.SetColor(name, c)
				continue
			}
			if a.p == &t.Light {
				if t.Tokens == nil {
					t.Tokens = map[string]string{}
				}
				t.Tokens[name] = v
			}
		}
	}
	if r, ok := t.Tokens["radius"]; ok {
		var px float32
		if _, err := fmt.Sscanf(strings.TrimSuffix(r, "px"), "%g", &px); err == nil {
			t.Radius = Points(px)
		}
	}
	if s, ok := t.Tokens["font-sans"]; ok {
		t.Sans = s
	}
	if m, ok := t.Tokens["font-mono"]; ok {
		t.Mono = m
	}
	return nil
}

// replaceVarRefs returns v with each var(--name) and var(--name,
// fallback) in it replaced by what fn returns for it. It is scanned by
// hand rather than with a regular expression, so apps link none for it.
func replaceVarRefs(v string, fn func(name, fallback string) string) string {
	var b strings.Builder
	last := 0
	for i := 0; ; {
		at := strings.Index(v[i:], "var(--")
		if at < 0 {
			break
		}
		start := i + at
		end, name, fallback, ok := varRefAt(v, start+len("var(--"))
		if !ok {
			i = start + 1
			continue
		}
		b.WriteString(v[last:start])
		b.WriteString(fn(name, fallback))
		last, i = end, end
	}
	if last == 0 {
		return v
	}
	b.WriteString(v[last:])
	return b.String()
}

// varRefAt reads the rest of a var( from v[i:], just past its "--": the
// name, then ")" or, after a comma and spaces, the fallback up to it.
func varRefAt(v string, i int) (end int, name, fallback string, ok bool) {
	j := i
	for j < len(v) && (isWordByte(v[j]) || v[j] == '-') {
		j++
	}
	if j == i {
		return 0, "", "", false
	}
	name = v[i:j]
	if j < len(v) && v[j] == ')' {
		return j + 1, name, "", true
	}
	k := j
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	if k == len(v) || v[k] != ',' {
		return 0, "", "", false
	}
	k++
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	close := strings.IndexAny(v[k:], "()")
	if close < 0 || v[k+close] != ')' {
		return 0, "", "", false
	}
	return k + close + 1, name, v[k : k+close], true
}

// isWordByte reports whether c is a letter, a digit or an underscore.
func isWordByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_'
}

// isCSSSpace reports whether c is a space as \s matches one.
func isCSSSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// resolveVar is variable name's value with the variables it names
// replaced by theirs.
func resolveVar(vars map[string]string, name string, depth int) (string, error) {
	if depth > 16 {
		return "", fmt.Errorf("variables name each other")
	}
	v, ok := vars[name]
	if !ok {
		return "", fmt.Errorf("no variable --%s", name)
	}
	var err error
	out := replaceVarRefs(v, func(name, fallback string) string {
		r, e := resolveVar(vars, name, depth+1)
		if e != nil {
			if fallback != "" {
				return fallback
			}
			err = e
		}
		return r
	})
	return out, err
}

// scopeTheme and scopeAppearance key the scope values SetTheme and
// SetSubtreeAppearance keep.
type (
	scopeTheme      struct{}
	scopeAppearance struct{}
)

// SetTheme gives cx and everything it builds from now on theme t; a nil t takes back what an earlier call gave, so the theme above shows. Called at the app's root it is the app's theme; a deeper call wins for its subtree, so a sidebar or a panel can take another. A theme changed after it is set is not followed: set a changed copy instead.
func (cx *Scope) SetTheme(t *Theme) {
	o := cx
	if s, ok := o.values[scopeTheme{}].(*Signal[*Theme]); ok {
		s.Set(t)
		return
	}
	if o.values == nil {
		o.values = map[any]any{}
	}
	o.values[scopeTheme{}] = NewSignal(o, t)
	if o.parent != nil {
		o.rt.subtreeTheme = true
	}
}

// SetSubtreeAppearance shows cx and everything it builds from now on
// light or dark whatever the appearance above it, the platform's views
// in it too where the platform scopes appearance to a view;
// AppearanceSystem follows the one above again. Scope.SetAppearance
// forces the app's.
func (cx *Scope) SetSubtreeAppearance(a Appearance) {
	o := cx
	if s, ok := o.values[scopeAppearance{}].(*Signal[Appearance]); ok {
		s.Set(a)
		return
	}
	if o.values == nil {
		o.values = map[any]any{}
	}
	o.values[scopeAppearance{}] = NewSignal(o, a)
	o.rt.subtreeAppearance = true
}

// Theme returns the theme of cx's subtree: the nearest SetTheme's, else
// DefaultTheme. Host tokens reach its colors through Palette. A binding
// that reads it runs again when it changes.
func (cx *Scope) Theme() *Theme {
	for s := cx.current(); s != nil; s = s.parent {
		if sig, ok := s.values[scopeTheme{}].(*Signal[*Theme]); ok {
			if t := sig.Get(); t != nil {
				return t
			}
		}
	}
	return cx.rt.defaultTheme()
}

// Dark reports whether cx's subtree shows dark: as the nearest
// SetSubtreeAppearance forces it, else as the app shows (Env.Dark).
func (cx *Scope) Dark() bool {
	switch subtreeAppearance(cx.current()) {
	case AppearanceLight:
		return false
	case AppearanceDark:
		return true
	}
	return cx.Env().Dark()
}

// subtreeAppearance is the appearance the nearest SetSubtreeAppearance
// above o forces, tracked, or AppearanceSystem.
func subtreeAppearance(o *Scope) Appearance {
	if !o.rt.subtreeAppearance {
		return AppearanceSystem
	}
	for s := o; s != nil; s = s.parent {
		if sig, ok := s.values[scopeAppearance{}].(*Signal[Appearance]); ok {
			if a := sig.Get(); a != AppearanceSystem {
				return a
			}
		}
	}
	return AppearanceSystem
}

// Palette returns the colors of cx's subtree: its theme's palette in the
// appearance it shows, with the host's tokens over it. A binding that
// reads it runs again when any of them changes.
func (cx *Scope) Palette() Palette {
	return *cx.palettePtr()
}

func (cx *Scope) palettePtr() *Palette {
	t, dark := cx.Theme(), cx.Dark()
	p := &t.Light
	if dark {
		p = &t.Dark
	}
	// The default theme follows the system's accent where the platform names one; a theme the app set with SetTheme keeps its own, and host tokens still win over both.
	var accent Color
	followAccent := false
	if t == cx.rt.defaultTheme() {
		accent = cx.Env().AccentColor()
		followAccent = accent != 0
	}
	tok := cx.Env().tokens.Get()
	if !followAccent && !tok.any() {
		return p
	}
	cp := p.clone()
	if followAccent {
		applySystemAccent(&cp, accent, dark)
	}
	tok.apply(&cp, dark)
	return &cp
}

// applySystemAccent derives p's accent family from the system's accent: hover and pressed step away from the accent, selection and focus are it at the default theme's alphas, and AccentText is whichever of white or near-black reads on it. The platform reports the raw color; the derivation is the theme's.
func applySystemAccent(p *Palette, accent Color, dark bool) {
	p.Accent = accent
	if dark {
		p.AccentHover = mixColor(accent, RGB(0xffffff), 0.14)
		p.AccentPressed = mixColor(accent, RGB(0x000000), 0.08)
		p.Selection = accent.Faded(0.24)
		p.Focus = accent.Faded(0.8)
	} else {
		p.AccentHover = mixColor(accent, RGB(0x000000), 0.10)
		p.AccentPressed = mixColor(accent, RGB(0x000000), 0.20)
		p.Selection = accent.Faded(0.22)
		p.Focus = accent.Faded(0.55)
	}
	if accentLuminance(accent) < 0.35 {
		p.AccentText = RGB(0xffffff)
	} else {
		p.AccentText = RGB(0x111111)
	}
}

// mixColor blends c toward other by f (0 keeps c, 1 gives other), staying opaque.
func mixColor(c, other Color, f float32) Color {
	mix := func(a, b float64) uint32 {
		v := a + (b-a)*float64(f)
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		return uint32(v*255 + 0.5)
	}
	r1, g1, b1, _ := c.Components()
	r2, g2, b2, _ := other.Components()
	return Color(mix(r1, r2)<<24 | mix(g1, g2)<<16 | mix(b1, b2)<<8 | 0xff)
}

// accentLuminance is c's relative luminance, for choosing what reads on it.
func accentLuminance(c Color) float64 {
	linear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b, _ := c.Components()
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

// paletteScope returns the nearest scope owning a theme or subtree appearance override for owner within t, or t.root when none does.
func (t *Tree) paletteScope(owner *Scope) *Scope {
	if !t.rt.subtreeTheme && !t.rt.subtreeAppearance {
		return t.root
	}
	for s := owner; s != nil && s != t.root; s = s.parent {
		if s.values != nil {
			if _, ok := s.values[scopeTheme{}]; ok {
				return s
			}
			if _, ok := s.values[scopeAppearance{}]; ok {
				return s
			}
		}
	}
	return t.root
}

// textColorBinding shares one palette subscription among a palette scope's views. Only views that start a palette scope need resolving when that ink changes; their descendants inherit it during resolve.
type textColorBinding struct {
	color Color
	nodes map[*node]struct{}
}

func (t *Tree) paletteText(n *node, owner *Scope) Color {
	if owner == nil {
		owner = n.owner
	}
	b := t.textColors[owner]
	if b == nil {
		if t.textColors == nil {
			t.textColors = make(map[*Scope]*textColorBinding)
		}
		b = &textColorBinding{nodes: make(map[*node]struct{})}
		t.textColors[owner] = b
		t.within(owner, func() {
			owner.addCleanup(func() { delete(t.textColors, owner) })
			owner.renderEffect(func() {
				color := owner.Palette().Text
				if color == 0 {
					p := t.rt.defaultTheme().Light
					if owner.Dark() {
						p = t.rt.defaultTheme().Dark
					}
					color = p.Text
				}
				if b.color != color {
					b.color = color
					for n := range b.nodes {
						t.markResolve(n)
					}
				}
			})
		})
	}
	if n.ink != nil && n.ink != b {
		delete(n.ink.nodes, n)
	}
	b.nodes[n] = struct{}{}
	n.ink = b
	return b.color
}

func (rt *runtime) defaultTheme() *Theme {
	if rt.theme == nil {
		rt.theme = DefaultTheme()
	}
	return rt.theme
}

// hostColors are a host's Tokens read as colors. id tells one set from another, for the classes parsed with it; the zero set has id 0.
type hostColors struct {
	id           uint64
	values, dark map[string]Color
}

func (h hostColors) any() bool { return len(h.values) > 0 || len(h.dark) > 0 }

// has reports whether the tokens name a color in either appearance.
func (h hostColors) has(name string) bool {
	_, light := h.values[name]
	_, dark := h.dark[name]
	return light || dark
}

func (h hostColors) apply(p *Palette, dark bool) {
	for name, c := range h.values {
		p.SetColor(name, c)
	}
	if dark {
		for name, c := range h.dark {
			p.SetColor(name, c)
		}
	}
}

// parseTokens reads t's colors; a value that is no color is dropped.
func parseTokens(t Tokens) hostColors {
	read := func(m map[string]string) map[string]Color {
		var out map[string]Color
		for name, v := range m {
			c, err := ParseColor(v)
			if err != nil {
				continue
			}
			if out == nil {
				out = map[string]Color{}
			}
			out[name] = c
		}
		return out
	}
	return hostColors{values: read(t.Values), dark: read(t.Dark)}
}
