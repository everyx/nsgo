---
title: Looks and themes
description: Take colors from the theme, and give a component variants and sizes.
group: Writing components
order: 102
---

A styled component wraps an unstyled one, in its own package such as `chipsui`, and only chooses styles.

## Colors from the theme

Read colors inside a `StyleFunc`, which reruns when the theme or appearance changes. Never hard-code a color: it breaks in dark mode.

Where the platform names a system accent — GNOME's `accent-color`, Windows' accent, macOS' control accent — the default theme derives its accent family from it, so buttons, focus rings and selections follow the desktop. A theme you set with `SetTheme` keeps its own accent. Read the raw value with `cx.Env().AccentColor()` (0 where the platform names none).

```go
// Toggle is chips.Toggle in the theme's colors.
type Toggle struct {
	On       func() bool
	OnChange func(bool)
	Label    string
}

func (t Toggle) Render(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	on := func() bool { return t.On != nil && t.On() }
	return chips.Toggle{On: t.On, OnChange: t.OnChange, Label: t.Label,
		Class: "flex-row items-center gap-2 rounded-full px-3 py-1",
		StyleFunc: func() core.Style {
			if on() {
				return core.Style{Background: colors.Accent()}
			}
			return core.Style{Background: colors.Inset()}
		},
		DotClass: "size-2 rounded-full",
		DotStyleFunc: func() core.Style {
			if on() {
				return core.Style{Background: colors.OnAccent()}
			}
			return core.Style{Background: colors.Faint()}
		},
		Children: []core.Node{ui.Text(t.Label, 13, ui.Medium, colors.Text)},
	}
}
```

## Roles of your own

A color the palette lacks goes in `Palette.Colors` under your own name, in both appearances. Apps can override it:

```go
theme := core.DefaultTheme()
theme.Light.SetColor("chip", core.RGB(0xeef5ff))
theme.Dark.SetColor("chip", core.RGB(0x1b2a3d))
cx.SetTheme(theme)
```

Read it with `cx.Palette().Color("chip")`, which says whether the theme has it, so you can fall back to a role.

## Variants

Several looks take `Variant`, a type of the component's own whose zero value is the default, never booleans or a shared color type:

```go
// ToggleVariant is a toggle's look.
type ToggleVariant uint8

const (
	// ToggleSolid fills the pill with the accent when on.
	ToggleSolid ToggleVariant = iota
	// ToggleOutline draws its edge in the accent instead.
	ToggleOutline
)
```

## Sizes

Most components need one size. One that needs more takes `Size`, a `ui.Size` of default, small or large, matching `ui.Button`; `Size.Height()` gives its height. A shape such as an avatar takes `Size` in points.
