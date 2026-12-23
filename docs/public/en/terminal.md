---
title: Terminal
description: Run a program or show a remote session in a terminal.
group: Core concepts
order: 35
---

## A session

`base/terminal` runs a terminal session and shows it; `ui/terminal` adds `ui`'s look, a context menu and a touch key bar. The app creates the session and closes it.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- Desktops run a local program; set `Command` to choose it.
- Phones and browsers connect to a remote program through `Options.Conn`, an `io.ReadWriteCloser` such as a WebSocket adapter.
- The browser build embeds libghostty-vt as WebAssembly, with nothing to install.
- On Linux, an app built without a beside or embedded library (a release repackaged by a distribution) loads the system `libghostty-vt.so.1` when one is installed; a library staged beside the executable or embedded always wins.
- `Options.OnOutput` receives a copy of each raw output chunk (for observing custom OSC sequences) outside the terminal's lock, `Options.OnDir` fires when the shell reports a changed working directory (OSC 7), and `Options.OnNotification` delivers desktop notifications requested via OSC 9 (with an empty title) or OSC 777 outside the terminal's lock.
- `Terminal.Pid` returns the spawned PTY child's OS process ID (or `0` for `Options.Conn`, before launch, or on platforms without local PTYs).
- `Terminal.AltScreen`, `Terminal.Modes` (active screen, bracketed paste, cursor/keypad modes, mouse tracking, synchronized output, focus events, in-band resize mode 2048, modifyOtherKeys and Kitty keyboard flags), `Terminal.VT` (VT/ANSI snapshot of screen, scrollback and modes) and `Terminal.Reset` inspect and reset a live session without stopping its program.

## Look and grid size

- `Font`, `Theme` and `DarkTheme` set the font and colors.
- `MinimumContrast: 4.5` keeps text readable on any background.
- `Padding` and `PaddingColor` set the space around the grid.
- `Options.Cursor` and `CursorBlink` set the initial cursor; `Terminal.SetCursor` and `Terminal.SetCursorBlink` update them on a running terminal.
- `View.SmoothBlink` fades a blinking cursor out and in. `View.CursorPainter` draws the cursor in the view's place, such as an animated one: it gets the cursor's cell, style and colors as a `CursorPaint`, whose `DrawText` draws the character under it and `Blink` binds the blink, and returns how soon to draw again, 0 at rest.
- `Label` names the terminal's input for assistive technology, and `LabelFunc` binds a changing label (such as the live title from `Options.OnTitle` or directory from `Options.OnDir`) without remounting or losing focus.
- By default, a mounted `View` derives its columns and rows from its pixel size. Set `Cols` or `Rows` on `View`, or call `Ref.SetGridSize(cols, rows)`, to apply an explicit grid size to the view and its backing PTY; zero returns that axis to automatic sizing.

## Search and command marks

- `Search(text)` highlights ASCII case-insensitive literal matches, and `SearchWith(query, opts)` adds `SearchOptions` (`CaseSensitive`, `Regex`, `WholeWord`), returning any regex compile error without altering existing search state. `SearchNext` and `SearchPrevious` step through matches, `SearchStatus` reads progress and counts, and `EndSearch` clears them.
- When the shell emits OSC 133 shell integration markers, `Options.OnCommandMark` reports prompt start (`A`), input start (`B`), output start (`C`) and command end (`D`) as structured `CommandMark` events with command text and exit status when available.
- `Terminal.CommandMarks` lists the marks currently in the scrollback and screen; `Terminal.PreviousCommandMark` and `Terminal.NextCommandMark` (and the `PreviousCommandMark` / `NextCommandMark` actions in `Keybinds` or `Ref.Perform`) jump between command prompts in the scrollback.

## Keys and zoom

`Keybinds` changes shortcuts. By default `mod+=` and `mod+-` zoom and `mod+0` resets. Set `OptionAsMeta: true` on `View` to send Meta/ESC-prefixed keystrokes for Option-modified keys on macOS instead of typing composed or accented characters (the default when false).

While the terminal input has focus, its bindings win over ordinary app shortcuts, even if the app rebinds them later. For example, Control+D still reaches the shell on Linux. To keep a shortcut for the app, bind it in the app and list it in `PassKeys` on either the base or styled terminal. Entries are single strokes, use the same aliases as `OnKey`, and take precedence over `Keybinds`.

```go
cx.OnKey("ctrl+shift+p", openPalette)
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	PassKeys: []string{"ctrl+shift+p"},
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` and `Ref.Perform` run actions from the app's own controls. `Ref.ScrollToTop`, `Ref.ScrollToBottom`, `Ref.ScrollLines` and `Ref.ScrollPages` (plus the `ScrollToTop`, `ScrollToBottom`, `ScrollPageUp` and `ScrollPageDown` actions) scroll the viewport on the primary screen.

To encode or send named keystrokes programmatically (such as `"ctrl+shift+left"`, `"alt+b"` or `"enter"`), call `terminal.EncodeKey(name, modes)` with explicit `KeyModes` (or `term.Modes().KeyModes()`), or `term.EncodeKey(name)` and `term.SendKey(name)` to use a running terminal's live modes.

## Mouse and menus

- Programs that ask for the mouse get clicks and drags; Shift bypasses capture by default for selection and secondary-click actions. `MouseReporting` returning false disables mouse capture reactively, and `MouseReportingBypass` customizes which button events yield to the view and enclosing menus while capture is active.
- `ReadOnly: true` shows the program's output without sending it keys, pastes, the mouse or the focus; selecting, copying, searching and scrolling still work.
- Right-click opens Copy, Paste, Select All and Clear. `RightClickAction` changes it.
- `CopyOnSelect` copies finished selections automatically: `terminal.CopyOnSelectPrimary` writes to the Linux primary selection (where `cx.Env().PrimarySelection()` is true) without touching the regular clipboard, and `terminal.CopyOnSelectClipboard` writes to the system clipboard on all platforms.
- On Linux, `MiddleClickAction: terminal.MiddleClickPasteFromSelection` pastes the primary selection on a middle click whenever `cx.Env().PrimarySelection()` is true (check `cx.Env().PrimaryPaste()` if you want to honor the desktop's `gtk-enable-primary-paste` preference), and the `PasteFromSelection` action or `Ref.PasteFromSelection` pastes it explicitly, for example with `Keybinds: []terminal.Keybind{{Key: "shift+insert", Action: terminal.PasteFromSelection}}`. Programs can also read and write it through OSC 52 and Kitty `loc=primary` when `AllowClipboardRead`/`AllowClipboardWrite` allow it.
- Programs can show images with the Kitty protocol; `Options.ImageLimit` caps their memory.

## Links and the clipboard

- Command-click (Control-click on Windows and Linux) activates OSC 8 hyperlinks, detected URLs and existing local paths, opening URLs accepted by `core.CheckLinkURL` (`http`, `https`, `mailto`, `tel`, the app's `nsgo.yaml` `url_schemes`, and `View.LinkSchemes`) with `Scope.OpenURL` and local paths with `Scope.OpenFile` by default. Set `OnOpenLink` on `View` to intercept activation with a `Link` (`URL`, resolved absolute `Path`, and 1-based `Line` and `Column` from a trailing `:line[:col]` suffix when present); return true to handle or suppress the link, or false to fall back to the default. Set `NoLinkHighlight: true` on `View` to turn off the hover underline without disabling modifier-click activation.
- Programs cannot read or write the clipboard unless `AllowClipboardRead` and `AllowClipboardWrite` allow it.
