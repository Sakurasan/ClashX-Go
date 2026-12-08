package main

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// subscriptionDialog is the small add-subscription editor, the
// ClashX-style replacement for opening the whole settings panel.
type subscriptionDialog struct {
	app   *app
	title string
	url   *ui.Signal[string]
	win   *mygo.Window
}

// showSubscriptionDialog opens the add/edit sheet for a managed profile.
func (a *app) showSubscriptionDialog() {
	d := a.subDlg
	if d == nil {
		d = &subscriptionDialog{app: a, title: T("添加订阅"), url: ui.NewSignal("")}
		d.win = mygo.NewWindow(mygo.WindowOptions{
			Title: T("添加订阅"), Width: 480, Height: 170,
			Hidden: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
			Content: ui.View(d.view),
		})
		d.win.OnClose(a.closeToHide(d.win))
		a.subDlg = d
	}
	d.url.Set("")
	d.win.Show()
	d.win.Center()
}

func (d *subscriptionDialog) view() {
	c := ui.Current()
	c.SetThemes(appleTheme(false), appleTheme(true))
	ui.Dynamic(func() {
		langRev.Get()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			ui.Text(T("Clash 订阅链接 — 下载后作为一个托管配置文件加入列表")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(d.url).Placeholder("https://…/subscribe?token=…").Style(s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
				nativeButton(T("取消"), buttonSecondary, d.win.Hide)
				nativeButton(T("添加"), buttonPrimary, d.save)
			})
		})
	})
}

func (d *subscriptionDialog) save() {
	url := strings.TrimSpace(d.url.Peek())
	d.win.Hide()
	if url == "" {
		return
	}
	a := d.app
	go func() {
		if err := a.addProfile(url); err != nil {
			a.reportError(T("添加订阅"), err.Error())
		}
	}()
}
