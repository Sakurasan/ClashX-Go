package main

import (
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"clashx-go/core"
)

// langRev bumps when the interface language changes: the pages and windows
// build their labels from it, so they rebuild in the new language.
var langRev = ui.NewSignal(0)

const (
	tabGeneral = iota
	tabConnections
	tabRouting
	tabShortcuts
	tabDebug
	tabMeta
)

// panelApp is the state of the settings window. It is owned by main and only
// touched on the main thread; the controller pushes state via OnChange. What
// the window shows lives in signals, so a value that changes updates the
// elements bound to it without rebuilding the page.
type panelApp struct {
	app *app
	ctx *ui.Context

	// tab is the selected toolbar tab; rev counts changes the pages have to
	// take in by rebuilding (a rule added, the language switched).
	tab *ui.Signal[int]
	rev *ui.Signal[int]
	// sg holds the settings the pages edit, one signal per control.
	sg *settingsSignals
	// shortcutSigs holds the key recorder of each global shortcut action.
	shortcutSigs map[string]*ui.Signal[string]

	// windowHidden is the last WindowHidden the view saw, so the
	// connections poll can pause while the window is hidden or covered.
	windowHidden bool

	// Connections tab state, refreshed by connectionsLoop while the tab is
	// visible. Owned by the main thread like the rest of the view.
	conns         *ui.Signal[*core.Connections]
	connErr       *ui.Signal[string]
	running       *ui.Signal[bool]
	connFetching  bool
	connView      *ui.Signal[int]
	connFilter    *ui.Signal[string]
	connSel       *ui.Signal[string]
	rules         *ui.Signal[[]core.Rule]
	rulesFetching bool
	rulesAt       time.Time
	ruleFilter    *ui.Signal[string]

	// ruleDirty marks app-routing edits that have not been applied to the
	// core yet.
	ruleDirty bool
}

const (
	connViewActive = iota
	connViewRules
)

// newPanelApp makes the window's state: the tab, the settings controls and
// the connection lists, each a signal the view binds to.
func newPanelApp(a *app) *panelApp {
	p := &panelApp{
		app:          a,
		tab:          ui.NewSignal(tabGeneral),
		rev:          ui.NewSignal(0),
		sg:           newSettingsSignals(a.settings),
		shortcutSigs: map[string]*ui.Signal[string]{},
		conns:        ui.NewSignal[*core.Connections](nil),
		connErr:      ui.NewSignal(""),
		running:      ui.NewSignal(false),
		connView:     ui.NewSignal(connViewActive),
		connFilter:   ui.NewSignal(""),
		connSel:      ui.NewSignal(""),
		rules:        ui.NewSignalFunc[[]core.Rule](nil, func(a, b []core.Rule) bool { return slices.Equal(a, b) }),
		ruleFilter:   ui.NewSignal(""),
	}
	for _, act := range a.shortcutActions() {
		p.shortcutSigs[act.id] = ui.NewSignal(a.settings.shortcuts[act.id])
	}
	return p
}

// bump rebuilds the page the way a state change needs: the elements that
// show it are built again from the new state.
func (p *panelApp) bump() {
	p.rev.Update(func(n int) int { return n + 1 })
}

// view builds the settings window with a toolbar of icon tabs, the native
// preferences layout of ClashX Meta (NSTabViewController's toolbar style).
func (p *panelApp) view() {
	c := ui.Current()
	p.ctx = c
	c.SetThemes(appleTheme(false), appleTheme(true))
	// The window's hidden state follows as it changes; the poll reads it.
	ui.Effect(func() { p.windowHidden = c.WindowHidden().Get() })
	p.persistSettings()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// The body is rebuilt when the tab changes or a page bumps rev: the
		// pages read the app's state as ordinary Go values, and signals carry
		// what changes while they are shown.
		ui.Dynamic(func() {
			p.rev.Get()
			langRev.Get()
			// Read once here: the pages below are built from this value.
			tab := p.tab.Get()
			p.tabBar()
			if tab == tabConnections {
				// The table scrolls itself, so this page must not sit inside
				// the page scroll: a grow table in an unbounded scroller has
				// no height.
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(14, 20)).Children(func() {
					p.connectionsPane()
				})
				return
			}
			// Scroll the page: the 通用 tab is taller than the window.
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20)).Children(func() {
					switch tab {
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
	})
	toastViewport()
}

// tabBar draws the preference toolbar: an icon over each label, with the
// selected tab on a subtle material, like macOS's toolbar tabs.
func (p *panelApp) tabBar() {
	tabs := []struct {
		label  string
		symbol string
	}{
		{T("通用"), "gearshape"},
		{T("连接"), "network"},
		{T("分流"), "arrow.triangle.branch"},
		{T("全局快捷键"), "keyboard"},
		{T("调试"), "hammer"},
		{"Meta", "info.circle"},
	}
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(8, 12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(4)).Children(func() {
			for i, tab := range tabs {
				i, tab := i, tab
				active := func() bool { return p.tab.Get() == i }
				b := ui.ButtonBase().Label(tab.label).Style(
					s.Padding(7, 12), s.Radius(8),
					s.Background(func() s.Color {
						if active() {
							return s.Palette.Text.Alpha(0.07)
						}
						return s.Transparent
					}),
				)
				b.Children(func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
						// The symbol's color is fixed when it is drawn, so the
						// icon is rebuilt when the tab changes.
						ui.Dynamic(func() {
							ink := s.Palette.TextMuted
							if active() {
								ink = s.Palette.Text
							}
							sfsymbols.Symbol(tab.symbol).Size(18).Color(ink)
						})
						ui.Text(tab.label).Style(
							s.FontSize(11),
							s.TextColor(func() s.Color {
								if active() {
									return s.Palette.Text
								}
								return s.Palette.TextMuted
							}),
							s.FontWeight(func() s.Weight {
								if active() {
									return s.Semibold
								}
								return s.Regular
							}),
						)
					})
				})
				b.OnClick(func() { p.tab.Set(i) })
			}
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(s.Palette.Border))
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

// settingsSwitch is a settings row whose control is a native switch. onChange
// runs when the user flips it, not when the settings load.
func settingsSwitch(label string, on *ui.Signal[bool], onChange func()) {
	prev := on.Peek()
	ui.Watch(on.Get, func(v, _ bool) {
		if v != prev {
			prev = v
			onChange()
		}
	})
	settingsRow(label, func() {
		ui.Switch(on, "")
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
	attrs := []s.Attr{s.FontSize(11), s.Padding(2, 8), s.Radius(5), s.TextColor(s.Palette.TextMuted)}
	if selected {
		attrs = append(attrs, s.Background(s.Palette.Background), s.TextColor(s.Palette.Text))
	}
	ui.Text(label).Style(attrs...).OnClick(fn)
}

// settingsGroup wraps related settings in one rounded box, mirroring the
// grouped NSBoxes of ClashX Meta's preferences window.
func settingsGroup(title string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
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
			for _, act := range a.shortcutActions() {
				act := act
				sig := p.shortcutSigs[act.id]
				settingsInputRow(act.label, func(label ui.Element) {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.TextInput(sig).Placeholder(T("未设置")).Style(s.Width(180)).LabelledBy(label)
						settingsAction(T("设置"), func() {
							a.setShortcut(act.id, act.label, sig.Peek())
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
					ui.TextInput(p.sg.tunDNS).Placeholder("223.5.5.5").
						OnSubmit(func() {
							saveSettings(coreDir(), a.settings)
							go a.reconcileTunDNS()
						}).Style(s.Width(150)).LabelledBy(label)

					settingsAction(T("应用 DNS"), func() {
						saveSettings(coreDir(), a.settings)
						go a.reconcileTunDNS()
					})
				})
			})
			ui.Text(T("留空时由 TUN 劫持系统 DNS（推荐，配合 fake-ip 生效）；填写后会在开启 TUN 时把系统 DNS 指向该地址。若同时运行 Tailscale 等接管 DNS 的 VPN，请关闭其 DNS 接管。")).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			settingsSwitch(T("DNS 走代理"), p.sg.dnsProxy, func() {
				saveSettings(coreDir(), a.settings)
				go func() {
					if err := a.applyConfig(a.settingsConfig()); err != nil {
						log.Printf("DNS proxy: %v", err)
					}
				}()
			})
			ui.Text(T("开启后国外域名通过代理查询 DNS，网站看到的解析器跟随代理出口；国内域名仍使用国内 DNS。")).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			settingsSwitch(T("屏蔽 QUIC（UDP 443）"), p.sg.blockQUIC, func() {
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
