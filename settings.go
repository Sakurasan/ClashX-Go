package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// toastMsg is a pending toast to show on the next frame.
type toastMsg struct {
	title string
	desc  string
}

// subscriptionProfile is one managed subscription, the ClashX 托管配置
// entry: a display name, its URL and the local file holding the download.
type subscriptionProfile struct {
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	File      string    `json:"file"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// savedSelection remembers a proxy group's chosen member per config, so a
// reload or config switch replays it like ClashX Meta's SavedProxyModel.
type savedSelection struct {
	Config   string `json:"config"`
	Group    string `json:"group"`
	Selected string `json:"selected"`
}

// appRoutingRule sends one application's traffic straight out (direct) or
// through the proxy before the profile's domain rules. Process is the
// executable name; Path is the .app bundle, used for a prefix regex that
// also catches helper processes.
type appRoutingRule struct {
	Name    string `json:"name"`
	Process string `json:"process"`
	Path    string `json:"path,omitempty"`
	Target  string `json:"target"` // "direct" or "proxy"
}

// defaultProxyBypass keeps local and Apple time-sync traffic off the proxy;
// the user can edit the list in the settings pane and reset it here.
const defaultProxyBypass = "127.*,192.168.*,10.*,localhost,*.local,timestamp.apple.com"

// defaultBenchmarkURL is ClashX Meta's latency test endpoint.
const defaultBenchmarkURL = "http://cp.cloudflare.com/generate_204"

// settings holds the editable controller configuration.
type settings struct {
	mixedPort      string
	controller     string
	secret         string
	configPath     string
	profiles       []subscriptionProfile
	activeProfile  string
	autoUpdate     bool
	updateInterval int // minutes
	startAtLogin   bool
	systemProxy    bool
	allowLAN       bool
	showTraffic    bool
	tun            bool
	blockQUIC      bool
	dnsProxy       bool
	tunDNS         string
	ipv6           bool
	benchmarkURL   string
	proxyBypass    string
	suspendSSIDs   string
	noNotify       bool
	autoCheckUpd   bool
	// updateChannel is the update feed the app follows: "stable" (default)
	// or "nightly", the daily builds of main.
	updateChannel string
	appRules      []appRoutingRule
	selections    []savedSelection
	// shortcuts maps action id -> accelerator (e.g. "CmdOrCtrl+Shift+P").
	shortcuts map[string]string
	// lang is the interface language: "", "zh" or "en"; empty follows the
	// system.
	lang string
	// mode is the last outbound mode seen from the core, persisted so a
	// change made in the dashboard survives a restart.
	mode string
	// proxyBackup is the user's own system-proxy config captured before we
	// overwrote it; restoring it beats switching ours off.
	proxyBackup *systemProxyBackup
}

// settingsJSON is the wire form of settings. It exists because the in-memory
// fields are unexported (so the view can mutate them directly), and
// encoding/json cannot unmarshal into unexported fields.
type settingsJSON struct {
	MixedPort      string                `json:"mixedPort"`
	Controller     string                `json:"controller"`
	Secret         string                `json:"secret"`
	ConfigPath     string                `json:"configPath"`
	Profiles       []subscriptionProfile `json:"profiles"`
	ActiveProfile  string                `json:"activeProfile"`
	AutoUpdate     bool                  `json:"autoUpdate"`
	UpdateInterval int                   `json:"updateInterval"`
	StartAtLogin   bool                  `json:"startAtLogin"`
	SystemProxy    bool                  `json:"systemProxy"`
	AllowLAN       bool                  `json:"allowLAN"`
	ShowTraffic    *bool                 `json:"showTraffic,omitempty"`
	TUN            bool                  `json:"tun"`
	BlockQUIC      *bool                 `json:"blockQUIC,omitempty"`
	DNSProxy       *bool                 `json:"dnsProxy,omitempty"`
	TunDNS         string                `json:"tunDNS,omitempty"`
	IPv6           bool                  `json:"ipv6,omitempty"`
	BenchmarkURL   string                `json:"benchmarkURL,omitempty"`
	ProxyBypass    string                `json:"proxyBypass,omitempty"`
	SuspendSSIDs   string                `json:"suspendSSIDs,omitempty"`
	NoNotify       bool                  `json:"noNotify,omitempty"`
	AutoCheckUpd   *bool                 `json:"autoCheckUpdate,omitempty"`
	UpdateChannel  string                `json:"updateChannel,omitempty"`
	AppRules       []appRoutingRule      `json:"appRules,omitempty"`
	Selections     []savedSelection      `json:"selections,omitempty"`
	Shortcuts      map[string]string     `json:"shortcuts,omitempty"`
	Lang           string                `json:"lang,omitempty"`
	Mode           string                `json:"mode,omitempty"`
	ProxyBackup    *systemProxyBackup    `json:"proxyBackup,omitempty"`
	// Legacy single-subscription field, migrated into Profiles on load.
	SubscriptionURL string `json:"subscriptionURL,omitempty"`
}

// loadSettings reads persisted settings from the app config dir.
// settingsSignals holds the settings the preferences window edits, one
// signal per control: an input or a switch binds to it, the user's edit
// updates it, and persistSettings writes it back to the settings and disk.
type settingsSignals struct {
	tunDNS, mixedPort, controller, secret, suspendSSIDs, benchmarkURL, proxyBypass, configPath *ui.Signal[string]
	startAtLogin, noNotify, autoCheckUpd, ipv6, allowLAN, dnsProxy, blockQUIC, showTraffic     *ui.Signal[bool]
}

func newSettingsSignals(s *settings) *settingsSignals {
	return &settingsSignals{
		tunDNS: ui.NewSignal(s.tunDNS), mixedPort: ui.NewSignal(s.mixedPort),
		controller: ui.NewSignal(s.controller), secret: ui.NewSignal(s.secret),
		suspendSSIDs: ui.NewSignal(s.suspendSSIDs), benchmarkURL: ui.NewSignal(s.benchmarkURL),
		proxyBypass: ui.NewSignal(s.proxyBypass), configPath: ui.NewSignal(s.configPath),
		startAtLogin: ui.NewSignal(s.startAtLogin), noNotify: ui.NewSignal(s.noNotify),
		autoCheckUpd: ui.NewSignal(s.autoCheckUpd), ipv6: ui.NewSignal(s.ipv6),
		allowLAN: ui.NewSignal(s.allowLAN), dnsProxy: ui.NewSignal(s.dnsProxy),
		blockQUIC: ui.NewSignal(s.blockQUIC), showTraffic: ui.NewSignal(s.showTraffic),
	}
}

// persistSettings writes an edit back into the settings and to disk. It is
// called while the window's view is built, so the watchers live as long as
// the window does.
func (p *panelApp) persistSettings() {
	st := p.app.settings
	sg := p.sg
	bindSetting(sg.tunDNS, &st.tunDNS, st)
	bindSetting(sg.mixedPort, &st.mixedPort, st)
	bindSetting(sg.controller, &st.controller, st)
	bindSetting(sg.secret, &st.secret, st)
	bindSetting(sg.suspendSSIDs, &st.suspendSSIDs, st)
	bindSetting(sg.benchmarkURL, &st.benchmarkURL, st)
	bindSetting(sg.proxyBypass, &st.proxyBypass, st)
	bindSetting(sg.configPath, &st.configPath, st)
	bindSetting(sg.startAtLogin, &st.startAtLogin, st)
	bindSetting(sg.noNotify, &st.noNotify, st)
	bindSetting(sg.autoCheckUpd, &st.autoCheckUpd, st)
	bindSetting(sg.ipv6, &st.ipv6, st)
	bindSetting(sg.allowLAN, &st.allowLAN, st)
	bindSetting(sg.dnsProxy, &st.dnsProxy, st)
	bindSetting(sg.blockQUIC, &st.blockQUIC, st)
	bindSetting(sg.showTraffic, &st.showTraffic, st)
}

// bindSetting writes sig's value into dst when the user changes it, and
// saves the settings then; loading the window does not count as a change.
func bindSetting[T comparable](sig *ui.Signal[T], dst *T, st *settings) {
	prev := sig.Peek()
	ui.Watch(sig.Get, func(v T) {
		if v == prev {
			return
		}
		prev = v
		*dst = v
		saveSettings(coreDir(), st)
	})
}

func loadSettings(dir string) *settings {
	s := &settings{
		mixedPort:      "7890",
		controller:     "9090",
		showTraffic:    true,
		mode:           "rule",
		autoUpdate:     true,
		updateInterval: 360,
		benchmarkURL:   defaultBenchmarkURL,
		proxyBypass:    defaultProxyBypass,
		shortcuts:      map[string]string{},
		autoCheckUpd:   true,
		updateChannel:  "stable",
		blockQUIC:      true,
	}
	data, err := os.ReadFile(filepath.Join(dir, "app.json"))
	if err != nil {
		return s
	}
	var w settingsJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return s
	}
	s.mixedPort = w.MixedPort
	s.controller = w.Controller
	s.secret = w.Secret
	s.configPath = w.ConfigPath
	s.profiles = w.Profiles
	s.activeProfile = w.ActiveProfile
	s.autoUpdate = w.AutoUpdate
	if w.UpdateInterval > 0 {
		s.updateInterval = w.UpdateInterval
	}
	s.startAtLogin = w.StartAtLogin
	s.systemProxy = w.SystemProxy
	s.allowLAN = w.AllowLAN
	s.tun = w.TUN
	if w.BlockQUIC != nil {
		s.blockQUIC = *w.BlockQUIC
	}
	if w.DNSProxy != nil {
		s.dnsProxy = *w.DNSProxy
	}
	s.tunDNS = strings.TrimSpace(w.TunDNS)
	s.ipv6 = w.IPv6
	if w.BenchmarkURL != "" {
		s.benchmarkURL = w.BenchmarkURL
	}
	if w.ProxyBypass != "" {
		s.proxyBypass = w.ProxyBypass
	}
	s.suspendSSIDs = w.SuspendSSIDs
	s.noNotify = w.NoNotify
	if w.AutoCheckUpd != nil {
		s.autoCheckUpd = *w.AutoCheckUpd
	}
	// Anything but "nightly" is the stable channel: a stray value from a
	// hand-edited app.json must not turn into an unknown channel.
	if w.UpdateChannel == "nightly" {
		s.updateChannel = "nightly"
	}
	for i := range w.AppRules {
		if !strings.EqualFold(w.AppRules[i].Target, "proxy") {
			w.AppRules[i].Target = "direct"
		}
	}
	s.appRules = w.AppRules
	s.selections = w.Selections
	if w.Shortcuts != nil {
		s.shortcuts = w.Shortcuts
	}
	s.lang = w.Lang
	if w.Mode != "" {
		s.mode = w.Mode
	}
	s.proxyBackup = w.ProxyBackup
	if w.ShowTraffic != nil {
		s.showTraffic = *w.ShowTraffic
	}
	// Migrate the single-URL model: the old default file stays in place.
	// A hand-picked local config keeps priority, as before.
	if w.SubscriptionURL != "" && len(s.profiles) == 0 {
		name := profileNameFromURL(w.SubscriptionURL)
		s.profiles = append(s.profiles, subscriptionProfile{
			Name: name, URL: w.SubscriptionURL, File: "sub.yaml",
			UpdatedAt: subFileMtime(dir, "sub.yaml"),
		})
		if s.activeProfile == "" && s.configPath == "" {
			s.activeProfile = name
		}
	}
	return s
}

func subFileMtime(dir, file string) time.Time {
	fi, err := os.Stat(filepath.Join(dir, file))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// splitList parses a comma-separated settings field into trimmed entries.
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// saveSettings persists settings to the app config dir.
func saveSettings(dir string, s *settings) {
	w := settingsJSON{
		MixedPort:      s.mixedPort,
		Controller:     s.controller,
		Secret:         s.secret,
		ConfigPath:     s.configPath,
		Profiles:       s.profiles,
		ActiveProfile:  s.activeProfile,
		AutoUpdate:     s.autoUpdate,
		UpdateInterval: s.updateInterval,
		StartAtLogin:   s.startAtLogin,
		SystemProxy:    s.systemProxy,
		AllowLAN:       s.allowLAN,
		TUN:            s.tun,
		BlockQUIC:      p.sg.blockQUIC,
		DNSProxy:       p.sg.dnsProxy,
		TunDNS:         s.tunDNS,
		IPv6:           s.ipv6,
		BenchmarkURL:   s.benchmarkURL,
		ProxyBypass:    s.proxyBypass,
		SuspendSSIDs:   s.suspendSSIDs,
		NoNotify:       s.noNotify,
		AutoCheckUpd:   p.sg.autoCheckUpd,
		UpdateChannel:  s.updateChannel,
		AppRules:       s.appRules,
		Selections:     s.selections,
		Shortcuts:      s.shortcuts,
		Lang:           s.lang,
		Mode:           s.mode,
		ProxyBackup:    s.proxyBackup,
		ShowTraffic:    p.sg.showTraffic,
	}
	data, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "app.json"), data, 0o644)
}

// settingsPane is the 通用 page, laid out like ClashX Meta's: compact rows
// with the label left and the control right, grouped in rounded boxes.
func (p *panelApp) settingsPane() {
	s := p.app.settings

	ui.Column().Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
		settingsGroup(T("语言"), func() {
			settingsRow(T("界面语言"), func() {
				ui.Row().Style(style.Padding(2), style.Radius(7), style.Background(style.Palette.Text.Alpha(0.08))).Children(func() {
					choiceSegment(T("跟随系统"), s.lang == "", func() { p.app.setLanguage("") })
					choiceSegment("简体中文", s.lang == "zh", func() { p.app.setLanguage("zh") })
					choiceSegment("English", s.lang == "en", func() { p.app.setLanguage("en") })
				})
			})
			ui.Text(T("跟随系统时使用 macOS 的首选语言。")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		settingsGroup("", func() {
			settingsSwitch(T("开机启动"), p.sg.startAtLogin, func() {
				want := p.sg.startAtLogin.Peek()
				if err := mygo.App.SetOpenAtLogin(want); err != nil {
					// Roll the switch back and surface the error.
					s.startAtLogin = !want
					p.sg.startAtLogin.Set(s.startAtLogin)
					msg := err.Error()
					if strings.Contains(msg, "needs an app bundle") {
						msg = "当前以开发模式运行（非 .app 包），登录项不可用；用 mygo build 打包运行后即可设置。"
					}
					p.app.showToast(T("开机启动"), msg)
					return
				}
				saveSettings(coreDir(), p.app.settings)
			})
			settingsSwitch(T("减少通知"), p.sg.noNotify, func() {
				saveSettings(coreDir(), p.app.settings)
			})
			settingsSwitch(T("自动检查更新"), p.sg.autoCheckUpd, func() {
				saveSettings(coreDir(), p.app.settings)
			})
			settingsRow(T("更新渠道"), func() {
				ui.Row().Style(style.Padding(2), style.Radius(7), style.Background(style.Palette.Text.Alpha(0.08))).Children(func() {
					choiceSegment(T("稳定版"), s.updateChannel != "nightly", func() {
						p.app.setUpdateChannel("stable")
					})
					choiceSegment("Nightly", s.updateChannel == "nightly", func() {
						p.app.setUpdateChannel("nightly")
					})
				})
			})
			ui.Text(T("Nightly 为 main 分支的每日自动构建，可能不稳定。")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		settingsGroup(T("Clash 设置"), func() {
			settingsSwitch(T("启用 IPv6"), p.sg.ipv6, func() {
				saveSettings(coreDir(), p.app.settings)
			})
			settingsInputRow(T("代理端口"), func(label ui.Element) {
				ui.TextInput(p.sg.mixedPort).Style(style.Width(150)).LabelledBy(label)
			})
			settingsInputRow(T("Api 端口"), func(label ui.Element) {
				ui.TextInput(p.sg.controller).Style(style.Width(150)).LabelledBy(label)
			})
			settingsInputRow(T("Api 密钥"), func(label ui.Element) {
				ui.TextInput(p.sg.secret).Placeholder(T("可选")).Style(style.Width(150)).LabelledBy(label)
			})
			settingsSwitch(T("允许局域网控制（不推荐）"), p.sg.allowLAN, func() {
				saveSettings(coreDir(), p.app.settings)
			})
			ui.Text(T("保存并重启核心后生效")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		settingsGroup(T("在特定 WiFi SSID 下自动暂停"), func() {
			ui.Text(T("使用英文逗号 (,) 分隔")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.TextInput(p.sg.suspendSSIDs)
		})
		settingsGroup(T("代理延迟测试地址"), func() {
			ui.TextInput(p.sg.benchmarkURL).Placeholder(defaultBenchmarkURL)
		})
		settingsGroup(T("忽略这些主机与域的代理设置"), func() {
			ui.Text(T("使用英文逗号 (,) 分隔")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.TextInput(p.sg.proxyBypass)
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				settingsAction(T("重置"), func() {
					s.proxyBypass = defaultProxyBypass
					p.sg.proxyBypass.Set(defaultProxyBypass)
					saveSettings(coreDir(), p.app.settings)
					p.bump()
				})
			})
		})
		settingsGroup(T("配置文件"), func() {
			settingsInputRow(T("本地配置"), func(label ui.Element) {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.TextInput(p.sg.configPath).Placeholder("config.yaml").Style(style.Width(240)).LabelledBy(label)
					settingsAction(T("浏览…"), func() {
						files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:   T("选择 Clash 配置"),
							Filters: []mygo.FileFilter{{Name: "YAML 配置", Extensions: []string{"yaml", "yml"}}},
						})
						if err == nil && len(files) > 0 {
							s.configPath = files[0]
						}
					})
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				nativeButton(T("保存并重启核心"), buttonPrimary, p.saveAndRestart)
			})
		})
	})
}

// saveAndRestart persists the settings and restarts the core with them.
func (p *panelApp) saveAndRestart() {
	st := p.app.settings
	if st.configPath != "" {
		st.activeProfile = "" // a hand-set local path wins over a profile
	}
	saveSettings(coreDir(), st)
	// The API port field may have changed; pick the run's TCP port from it.
	p.app.chooseControllerPort()
	p.app.menu.rebuild()
	cfg := p.app.settingsConfig()
	go func() {
		// Refresh the subscription while the old core may still be running,
		// so the fetch itself can be proxied through it (the subscription
		// host is often unreachable directly). A failure is non-fatal: the
		// previous copy stays in place.
		if cfg.SubscriptionURL != "" && p.app.ctrl != nil {
			if _, _, err := p.app.ctrl.Manager().RefreshSubscription(context.Background(), cfg); err != nil {
				log.Println("subscription refresh: ", err)
			}
		}
		if err := p.app.applyConfig(cfg); err != nil {
			p.app.showToast(T("重启失败"), err.Error())
		} else {
			p.app.showToast(T("核心已重启"), T("正在使用新的设置运行。"))
		}
	}()
}

func parsePort(s string, def int) int {
	n := 0
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || n <= 0 {
		return def
	}
	return n
}
