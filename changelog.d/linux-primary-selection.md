### Added

- Primary selection APIs: `Scope.SetPrimarySelection`/`ReadPrimarySelection`, `Env.PrimarySelection`/`Env.PrimaryPaste`.
- Terminal: `CopyOnSelect`, `MiddleClickAction`, `PasteFromSelection` and OSC 52 `loc=primary` reads and writes.
- Linux middle-click primary paste follows GNOME's `gtk-enable-primary-paste` setting live.
