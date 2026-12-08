package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"clashx-go/core"
)

// appVersion mirrors mygo.json; builds with a bundle report the bundle's
// version instead (displayVersion), so Nightlies show their own number.
const appVersion = "0.2.20"

//go:embed assets/icon.png
var appIconPNG []byte

var (
	aboutIconOnce sync.Once
	aboutIcon     *ui.Bitmap
)

// aboutView renders the ClashX-Meta-style About page: icon, versions, build
// stamp, update check and project links.
func (a *app) aboutView() {
	c := ui.Current()
	c.SetThemes(appleTheme(false), appleTheme(true))
	aboutIconOnce.Do(func() {
		// ClashX Meta's full-resolution app icon, downscaled with a good
		// filter to a 2x bitmap so the 96pt logo stays crisp on Retina
		// (the 32px menu-bar glyph made it look blurry).
		src, err := png.Decode(bytes.NewReader(appIconPNG))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if err != nil {
			img := image.NewRGBA(image.Rect(0, 0, 192, 192))
			drawGlyph(img, img.Rect, color.NRGBA{R: 37, G: 99, B: 235, A: 255})
			aboutIcon = ui.NewBitmap(img)
			return
		}
		dst := image.NewNRGBA(image.Rect(0, 0, 256, 256))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		aboutIcon = ui.NewBitmap(dst)
	})

	rev, built := buildStamp()
	ui.Dynamic(func() {
		langRev.Get()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(28, 36)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Image(aboutIcon).Style(style.Width(128), style.Height(128))
				ui.Text("ClashX Go").Style(style.FontSize(24), style.FontWeight(600), style.Margin(14, 0, 0, 0))
				ui.Text(T("版本: ")+displayVersion()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Margin(4, 0, 0, 0))
				// TODO(mygo 1.0): .Background(style.Palette.Text.Alpha(0.06)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Margin(10, 0, 0, 0), style.Padding(3, 10), style.Radius(11), style.Background(style.Palette.
					Text.Alpha(0.06))).Children(func() {
					ui.Text("Meta Core "+core.CoreVersion).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if rev != "" && built != "" {
					ui.Text(built).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Margin(6, 0, 0, 0))
				}
				ui.Row().Style(style.Margin(14, 0, 0, 0)).Children(func() {
					nativeButton(T("检查更新"), buttonSecondary, a.checkForUpdates)
				})
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border), style.Margin(20, 6, 18, 6))
				ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
					ui.Link("mihomo", "https://github.com/MetaCubeX/mihomo").Style(style.FontSize(12))
					ui.Text("·").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					ui.Link("ClashX Go", "https://github.com/Sakurasan/ClashX-Go").Style(style.FontSize(12))
					ui.Text("·").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					ui.Link("AGPL-3.0", "https://github.com/Sakurasan/ClashX-Go/blob/main/LICENSE").Style(style.FontSize(12))
				})
			})
			ui.Spacer()
			ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(5)).Children(func() {
				ui.Text("~/.config/clashx-go").Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
				settingsAction(T("打开配置文件夹"), func() {
					_ = mygo.Shell.OpenPath(coreDir())
				})
				ui.Text("© "+strconv.Itoa(time.Now().Year())+" Sakurasan").
					Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Margin(4, 0, 0, 0))
			})
		})
	})
}

// buildStamp returns the short VCS revision and build time embedded by the
// Go toolchain, empty when built outside a checkout.
func buildStamp() (rev, line string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", ""
	}
	var when string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			when = s.Value
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if when != "" {
		if t, err := time.Parse(time.RFC3339, when); err == nil {
			when = t.Format("2006-01-02 15:04")
		}
	}
	line = strings.TrimSpace(displayVersion() + " (" + rev + ") " + when)
	return rev, line
}

// showAbout opens (or re-shows) the About window.
func (a *app) showAbout() {
	if a.aboutWin == nil {
		a.aboutWin = mygo.NewWindow(mygo.WindowOptions{
			Title:             T("关于 ClashX Go"),
			Width:             400,
			Height:            460,
			UseContentSize:    true,
			Hidden:            true,
			DisableResize:     true,
			DisableMinimize:   true,
			DisableMaximize:   true,
			DisableFullScreen: true,
			Content:           ui.View(a.aboutView),
		})
		a.aboutWin.OnClose(a.closeToHide(a.aboutWin))
	}
	a.aboutWin.Center()
	a.aboutWin.Show()
}
