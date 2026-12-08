package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// appleTheme keeps MyGo's system-tuned neutrals and typography but replaces
	// the indigo component palette with macOS system colors: system blue,
	// system red and 6pt control corners. The settings, dialogs and About page
	// all use it so they look like one native app.
)

func appleTheme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Radius = 6
	if dark {
		t.Accent = s.Hex("#0A84FF")
		t.AccentHover = s.Hex("#409CFF")
		t.AccentPressed = s.Hex("#0060DF")
		t.AccentText = s.Hex("#FFFFFF")
		t.Danger = s.Hex("#FF453A")
		t.Selection = s.RGBA(10, 132, 255, 0.30)
		t.Focus = s.RGBA(10, 132, 255, 0.55)
		return t
	}
	t.Accent = s.Hex("#007AFF")
	t.AccentHover = s.Hex("#0A84FF")
	t.AccentPressed = s.Hex("#0062CC")
	t.AccentText = s.Hex("#FFFFFF")
	t.Danger = s.Hex("#FF3B30")
	t.Selection = s.RGBA(0, 122, 255, 0.22)
	t.Focus = s.RGBA(0, 122, 255, 0.45)
	return t
}

type nativeButtonKind int

const (
	buttonSecondary nativeButtonKind = iota
	buttonPrimary
	buttonDestructive
)

// nativeButton draws a push button in the macOS style: 13pt label, 6pt
// corners, a compact 24pt height, system blue for the default action and a
// quiet gray face with a hairline for secondary and destructive actions.
func nativeButton(label string, kind nativeButtonKind, fn func()) {
	face, hover, pressed := s.Palette.SurfaceHover, s.Palette.SurfacePressed, s.Palette.SurfacePressed
	fg := s.Palette.Text
	attrs := []s.Attr{
		s.Padding(2, 12), s.Radius(6), s.MinHeight(24),
		s.Background(face),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(pressed)),
		s.TextColor(fg),
	}
	switch kind {
	case buttonPrimary:
		face, hover, pressed = s.Palette.Accent, s.Palette.AccentHover, s.Palette.AccentPressed
		fg = s.Palette.AccentText
		attrs[3] = s.Background(face)
		attrs[4] = s.Hover(s.Background(hover))
		attrs[5] = s.Pressed(s.Background(pressed))
		attrs[6] = s.TextColor(fg)
	case buttonDestructive:
		fg = s.Palette.Danger
		attrs[6] = s.TextColor(fg)
	}
	if kind != buttonPrimary {
		attrs = append(attrs, s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	b := ui.ButtonBase().Label(label).Style(attrs...)
	b.Children(func() {
		textAttrs := []s.Attr{s.FontSize(13), s.SingleLine(true)}
		if kind == buttonPrimary {
			textAttrs = append(textAttrs, s.FontWeight(s.Semibold))
		}
		ui.Text(label).Style(textAttrs...)
	})
	if fn != nil {
		b.OnClick(fn)
	}
}
