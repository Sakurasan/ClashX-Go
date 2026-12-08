package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/smallnest/uix/components/lucide"
	"github.com/smallnest/uix/components/toast"

	"clashx-go/core"
)

const (
	tabGeneral = iota
	tabConnections
	tabRouting
	tabShortcuts
	tabDebug
	tabMeta
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// panelApp is the state of the settings window. It is owned by main and only
// touched on the main thread; the controller pushes state via OnChange.
type panelApp struct {
	app *app

	tab int
	// toast is a pending toast pushed on the next frame.
	toast *toastMsg
	// windowHidden is the last WindowHidden the view saw, so the
	// connections poll can pause while the window is hidden or covered.
	windowHidden bool

	// Connections tab state, refreshed by connectionsLoop while the tab is
	// visible. Owned by the main thread like the rest of the view.
	conns         *core.Connections
	connErr       string
	connFetching  bool
	connView      int
	connFilter    string
	connSel       int
	connTable     ui.ListState
	rules         []core.Rule
	rulesFetching bool
	rulesAt       time.Time
	ruleFilter    string
	ruleTable     ui.ListState

	// ruleDirty marks app-routing edits that have not been applied to the
	// core yet.
	ruleDirty bool
}

const (
	connViewActive = iota
	connViewRules
)

// view builds the settings window with a toolbar of icon tabs, the native
// preferences layout of ClashX Meta (NSTabViewController's toolbar style).
func (p *panelApp) view() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	p.windowHidden = c.WindowHidden()
	c.SetTheme(appleTheme(t.Dark))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(8, 12)).Children(func() {
			p.tabBar()
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(s.Palette.Border))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if p.tab == tabConnections {
			// The table scrolls itself, so this page must not sit inside the
			// page scroll: a grow table in an unbounded scroller has no height.
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(14, 20)).Children(func() {
				p.connectionsPane()
			})
			return
		}
		// Scroll the page: the 通用 tab is taller than the window.
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20)).Children(func() {
				switch p.tab {
				case tabRouting:
					p.routingPane()
				case tabShortcuts:
					p.shortcutsPane()
				case tabDebug:
					p.debugPane()
				case tabMeta:
					p.metaPane()
				default:
					p.settingsPane()
				}
			})
		})
	})
	p.toastViewport()
}

// tabBar draws the preference toolbar: an icon over each label, with the
// selected tab on a subtle material, like macOS's toolbar tabs.
func (p *panelApp) tabBar() {
	tabs := []struct {
		label    string
		symbol   string
		fallback *ui.SVG
	}{
		{T("通用"), "gearshape", lucide.Settings()},
		{T("连接"), "network", lucide.Network()},
		{T("分流"), "arrow.triangle.branch", lucide.Waypoints()},
		{T("全局快捷键"), "keyboard", lucide.Keyboard()},
		{T("调试"), "hammer", lucide.Hammer()},
		{"Meta", "info.circle", lucide.Info()},
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(4)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, tab := range tabs {
			i, tab := i, tab
			selected := p.tab == i
			ink := s.Palette.TextMuted
			if selected {
				ink = s.Palette.Text
			}
			b := ui.ButtonBase().Key(i).Style(s.Padding(7, 12), s.Radius(8))
			if selected {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Background(s.Palette.Text.Alpha(0.07))
			}
			b.Label(tab.label)
			b.Children(func() {
				ui.Column().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
					sfsymbols.Symbol(tab.symbol).
						Fallback(tab.fallback).
						Size(18).
						Color(ink)
					label := ui.Text(tab.label).Style(s.FontSize(11), s.TextColor(ink))
					if selected {
						// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
						label.FontWeight(600)
					}
				})
			})
			// TODO(mygo 1.0): this handler changes p.tab, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			b.OnClick(func() {
				p.tab = i
				if p.app.win != nil {
					p.app.win.Update(func() {})
				}
			})
		}
	})
}

// settingsRow puts the label left and its control right, like the rows of
// ClashX Meta's settings groups.
func settingsRow(label string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(26), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.Grow(1))
		control()
	})
}

// settingsInputRow is settingsRow for a control that takes a caption: it
// passes the label so an input can name it with LabelledBy for VoiceOver.
func settingsInputRow(label string, control func(label ui.Element)) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(26), s.Align(s.Center), s.Gap(8)).Children(func() {
		caption := ui.Text(label).Style(s.FontSize(13), s.Grow(1))
		control(caption)
	})
}

// settingsSwitch is a settings row whose control is a native switch.
func settingsSwitch(label string, on *bool, onChange func()) {
	settingsRow(label, func() {
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		ui.Switch(on).Label(label).OnChange(onChange)
	})
}

// settingsAction draws an inline action in the system link color, the way
// macOS preferences offer Open, Reset and similar secondary actions.
func settingsAction(label string, fn func()) {
	ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Accent)).OnClick(fn)
}

// settingsDanger is settingsAction for destructive actions.
func settingsDanger(label string, fn func()) {
	ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).OnClick(fn)
}

// choiceSegment draws one segment of a compact segmented control.
func choiceSegment(label string, selected bool, fn func()) {
	c := ui.Current()
	t := c.Theme()
	el := ui.Text(label).Style(s.FontSize(11), s.Padding(2, 8), s.Radius(5))
	if selected {
		thumb := s.Palette.Background
		if t.Dark {
			thumb = s.Palette.SurfaceHover
		}
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		el.Background(thumb).TextColor(s.Palette.Text)
	} else {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		el.TextColor(s.Palette.TextMuted)
	}
	el.OnClick(fn)
}

// settingsGroup wraps related settings in one rounded box, mirroring the
// grouped NSBoxes of ClashX Meta's preferences window.
func settingsGroup(title string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Background(s.Palette.Surface), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.
			Border), s.Gap(8)).Children(body)
	})
}

// shortcutsPane binds global hotkeys, mirroring ClashX Meta's 全局快捷键.
func (p *panelApp) shortcutsPane() {
	a := p.app
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text(T("格式例如 CmdOrCtrl+Shift+P；留空并点设置即取消绑定。")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		settingsGroup("", func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, act := range a.shortcutActions() {
				act := act
				acc := a.settings.shortcuts[act.id]
				settingsInputRow(act.label, func(label ui.Element) {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep acc in a *ui.Signal and pass it
						ui.TextInput(&acc).Placeholder(T("未设置")).Style(s.Width(180)).LabelledBy(label)
						settingsAction(T("设置"), func() {
							a.setShortcut(act.id, act.label, acc)
						})
					})
				})
			}
		})
	})
}

// debugPane mirrors ClashX Meta's 调试 tab with actions that exist in this
// app (no helper uninstall or update channels).
func (p *panelApp) debugPane() {
	a := p.app
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsGroup(T("日志"), func() {
			ui.Text(a.ctrl.Manager().LogPath()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).
				TruncateMiddle()
			ui.Row().Style(s.Gap(8)).Children(func() {
				settingsAction(T("打开日志"), func() {
					_ = mygo.Shell.OpenPath(a.ctrl.Manager().LogPath())
				})
				settingsAction(T("打开配置目录"), func() {
					_ = mygo.Shell.OpenPath(coreDir())
				})
				settingsAction(T("导出诊断包"), a.exportDiagnostics)
			})
		})
		settingsGroup(T("系统代理"), func() {
			ui.Text(T("立即把系统代理恢复为开启前的配置。")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			settingsAction(T("还原系统代理"), func() {
				go func() {
					if err := restoreProxy(a.settings.proxyBackup); err != nil {
						a.reportError("系统代理", err.Error())
					}
					a.settings.systemProxy = false
					a.settings.proxyBackup = nil
					saveSettings(coreDir(), a.settings)
					a.refreshTrayIcon()
				}()
			})
		})
		settingsGroup(T("核心"), func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				settingsAction(T("重载核心配置"), a.reloadCore)
				settingsAction(T("关闭所有连接"), func() {
					go a.closeConnections()
				})
			})
		})
	})
}

// metaPane mirrors ClashX Meta's Meta tab with this app's core info.
func (p *panelApp) metaPane() {
	a := p.app
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsGroup(T("TUN"), func() {
			settingsInputRow(T("Tun DNS"), func(label ui.Element) {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.settings.tunDNS in a *ui.Signal and pass it
					ui.TextInput(&a.settings.tunDNS).Placeholder("223.5.5.5").
						OnSubmit(func() {
							saveSettings(coreDir(), a.settings)
							go a.reconcileTunDNS()
						}).Style(s.Width(150)).LabelledBy(label).
						OnChange(func() { saveSettings(coreDir(), a.settings) })

					settingsAction(T("应用 DNS"), func() {
						saveSettings(coreDir(), a.settings)
						go a.reconcileTunDNS()
					})
				})
			})
			ui.Text(T("留空时由 TUN 劫持系统 DNS（推荐，配合 fake-ip 生效）；填写后会在开启 TUN 时把系统 DNS 指向该地址。若同时运行 Tailscale 等接管 DNS 的 VPN，请关闭其 DNS 接管。")).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			settingsSwitch(T("DNS 走代理"), &a.settings.dnsProxy, func() {
				saveSettings(coreDir(), a.settings)
				go func() {
					if err := a.applyConfig(a.settingsConfig()); err != nil {
						log.Printf("DNS proxy: %v", err)
					}
				}()
			})
			ui.Text(T("开启后国外域名通过代理查询 DNS，网站看到的解析器跟随代理出口；国内域名仍使用国内 DNS。")).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			settingsSwitch(T("屏蔽 QUIC（UDP 443）"), &a.settings.blockQUIC, func() {
				saveSettings(coreDir(), a.settings)
				go func() {
					if err := a.applyConfig(a.settingsConfig()); err != nil {
						log.Printf("block QUIC: %v", err)
					}
				}()
			})
			ui.Text(T("TUN 下拒绝 QUIC，客户端会立刻回落到可用的 TCP。订阅用明文 DNS 解析代理域名会拿到污染地址，QUIC 因此黑洞，表现为 YouTube 等视频一直转圈；需要 QUIC 时关掉本开关。")).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		settingsGroup(T("内核"), func() {
			ui.Text("Meta Core: " + core.CoreVersion).Style(s.FontSize(12))
			ui.Link("GitHub for Clash Meta: https://github.com/MetaCubeX/mihomo",
				"https://github.com/MetaCubeX/mihomo").Style(s.FontSize(11))
		})
		settingsGroup(T("配置目录"), func() {
			ui.Text("~/.config/clashx-go").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			settingsAction(T("打开配置目录"), func() {
				_ = mygo.Shell.OpenPath(coreDir())
			})
		})
		settingsGroup(T("应用"), func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				nativeButton(T("关于 ClashX Go"), buttonSecondary, a.showAbout)
			})
		})
	})
}

// toastViewport shows any pending toast, then draws the viewport.
func (p *panelApp) toastViewport() {
	if p.toast != nil {
		toast.Push(toast.Props{Title: p.toast.title, Description: p.toast.desc, Type: toast.Success})
		p.toast = nil
	}
	toast.Viewport()
}

// humanBytes formats a byte count.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
