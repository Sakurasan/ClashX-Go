package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dataTable draws a table the way the settings pages show one: a rounded box
// with a hairline, the columns' headers, and rows scrolling inside. items is
// read in a binding, so a table follows the signals it reads without its page
// being rebuilt.
func dataTable[T any, K comparable](items func() []T, key func(T) K, cols []ui.TableColumn, cell func(T, int)) *ui.TableElement[T, K] {
	t := ui.Table(items, key, cols, cell)
	t.Style(
		s.Width(s.Fill), s.Grow(1),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8),
	)
	return t
}

// emptyState fills the room a list would have taken when there is none.
func emptyState(title, description string) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold))
		if description != "" {
			ui.Text(description).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	})
}

// toastViewport shows the window's toasts at its bottom, in the inverse
// colors the system uses so they stand out from what they cover.
func toastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(16))
	}, func(t ui.ToastParts) {
		ui.Row().Style(s.Padding(9, 14), s.Gap(8), s.Radius(10), s.Background(s.Palette.Inverse),
			s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, 0.18)})).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.InverseText))
				if t.Description != "" {
					ui.Text(t.Description).Style(s.FontSize(11), s.TextColor(s.Palette.InverseText))
				}
			})
			t.CloseButton().Children(func() {
				ui.Text("×").Style(s.FontSize(13), s.TextColor(s.Palette.InverseText))
			})
		})
	})
}
