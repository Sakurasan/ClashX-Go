package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"clashx-go/core"
)

// connRefreshInterval is how often the visible connections page re-reads the
// core. One second matches the traffic sample rate and stays cheap.
const connRefreshInterval = time.Second

// rulesRefreshInterval re-reads the rule list only while it is shown; rules
// change only when the config reloads.
const rulesRefreshInterval = 30 * time.Second

// connectionsLoop polls the core while the settings window shows the
// connections tab. The fetch runs off the main thread; its result arrives
// through Window.Update, so the view never races it.
func (a *app) connectionsLoop() {
	t := time.NewTicker(connRefreshInterval)
	defer t.Stop()
	for range t.C {
		if a.quitting {
			return
		}
		a.win.Update(func() {
			if !a.win.IsVisible() || a.win.IsMinimized() || a.panel.windowHidden {
				return
			}
			a.panel.pollConnections()
		})
	}
}

// pollConnections runs on the main thread: it reads the view state, starts
// at most one fetch, and lets the result land in the same thread.
func (p *panelApp) pollConnections() {
	if p.tab.Peek() != tabConnections || p.connFetching {
		return
	}
	a := p.app
	if !a.ctrl.State().Running {
		p.conns.Set(nil)
		p.connErr.Set("")
		p.rules.Set(nil)
		p.rulesAt = time.Time{}
		return
	}
	wantRules := p.connView.Peek() == connViewRules &&
		!p.rulesFetching &&
		time.Since(p.rulesAt) > rulesRefreshInterval
	client := a.ctrl.Client()
	p.connFetching = true
	if wantRules {
		p.rulesFetching = true
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conns, err := client.GetConnections(ctx)
		var rules []core.Rule
		var rulesErr error
		if wantRules {
			rules, rulesErr = client.GetRules(ctx)
		}
		a.win.Update(func() {
			p.connFetching = false
			if err != nil {
				p.connErr.Set(err.Error())
			} else {
				p.connErr.Set("")
				// Newest first, as the dashboards list them.
				sort.SliceStable(conns.Connections, func(i, j int) bool {
					return conns.Connections[i].Start.After(conns.Connections[j].Start)
				})
				p.conns.Set(conns)
			}
			if wantRules {
				p.rulesFetching = false
				if rulesErr == nil {
					p.rules.Set(rules)
					p.rulesAt = time.Now()
				}
			}
		})
	}()
}

// connectionsPane is the native diagnostics page: the live connection table
// and the rule list the core matches against.
func (p *panelApp) connectionsPane() {
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			ui.Segmented(p.connView, T("活动连接"), T("规则列表")).Label(T("连接视图")).Style(style.Width(230))
		})
		ui.Dynamic(func() {
			if !p.running.Get() {
				emptyState(T("核心未运行"), T("启动核心后可在这里查看实时连接与规则。"))
				return
			}
			if p.connView.Get() == connViewRules {
				p.rulesView()
				return
			}
			p.activeConnsView()
		})
	})
}

// activeConnsView lists the live connections with the rule that matched
// each one, the proxy chain carrying it and its transferred bytes.
func (p *panelApp) activeConnsView() {
	a := p.app
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.TextInput(p.connFilter).Placeholder(T("搜索主机、进程或规则…")).Style(style.Grow(1))
		nativeButton(T("关闭所有连接"), buttonSecondary, func() { go a.closeConnections() })
	})
	// A search that narrows the list drops the row chosen in the old one.
	ui.Watch(p.connFilter.Get, func(_, _ string) { p.connSel.Set("") })
	ui.Text(func() string {
		conns := p.conns.Get()
		var total int
		var down, up int64
		if conns != nil {
			total = len(conns.Connections)
			down, up = conns.DownloadTotal, conns.UploadTotal
		}
		summary := fmt.Sprintf(T("活动连接 %d · 下载 %s · 上传 %s"), total, humanBytes(down), humanBytes(up))
		if strings.TrimSpace(p.connFilter.Get()) != "" {
			summary += fmt.Sprintf(T(" · 匹配 %d"), len(p.filteredConnections()))
		}
		return summary
	}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	ui.Show(func() bool { return p.connErr.Get() != "" }, func() {
		ui.Text(func() string { return T("读取连接失败: ") + p.connErr.Get() }).
			Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.SingleLine(true))
	})
	ui.Show(func() bool { return p.conns.Get() == nil }, func() {
		emptyState(T("正在读取连接…"), "")
	})
	ui.Show(func() bool { return p.conns.Get() != nil && len(p.filteredConnections()) == 0 }, func() {
		emptyState(T("暂无匹配的连接"), T("有新的连接时会自动出现在这里。"))
	})
	ui.Show(func() bool { return p.conns.Get() != nil && len(p.filteredConnections()) > 0 }, func() {
		cols := []ui.TableColumn{
			{Title: T("主机"), MinWidth: 120},
			{Title: T("匹配规则"), Width: 110, MinWidth: 70},
			{Title: T("链路"), Width: 90, MinWidth: 60},
			{Title: T("流量"), Width: 124, MinWidth: 80, Align: style.End},
		}
		t := dataTable(func() []core.Connection { return p.filteredConnections() },
			func(conn core.Connection) string { return conn.ID }, cols, func(conn core.Connection, col int) {
				switch col {
				case 0:
					// Middle ellipsis keeps the port: "api.example.com:443" cut
					// at the end says nothing about where the connection went.
					ui.Text(connHost(conn)).Style(style.SingleLine(true)).TruncateMiddle()
				case 1:
					ui.Text(connRule(conn)).Style(style.SingleLine(true)).TruncateMiddle()
				case 2:
					ui.Text(connChain(conn)).Style(style.SingleLine(true)).TruncateMiddle()
				default:
					ui.Textf("↓%s ↑%s",
						compactBytes(conn.Download), compactBytes(conn.Upload)).Style(style.FontSize(11), style.SingleLine(true))
				}
			})
		t.Rows.Select(p.connSel)
		t.Rows.OnActivate(func(conn core.Connection) { go p.showConnDetail(conn) })
		t.CellMenu(func(m *ui.Menu, conn core.Connection, col int) {
			m.Item(T("复制主机")).OnClick(func() { copyText(connHost(conn)) })
			m.Item(T("复制进程")).OnClick(func() { copyText(connProcess(conn)) })
			m.Item(T("复制规则")).OnClick(func() { copyText(connRule(conn)) })
			m.Item(T("复制链路")).OnClick(func() { copyText(connChain(conn)) })
			m.Separator()
			m.Item(T("关闭此连接")).OnClick(func() { go p.app.closeConnection(conn.ID) })
		})
	})
	ui.Text(T("双击一行查看连接详情")).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
}

// rulesView lists the rules in the order the core matches them, with a
// filter for finding which rule sends a domain somewhere.
func (p *panelApp) rulesView() {
	ui.TextInput(p.ruleFilter).Placeholder(T("搜索规则…")).Style(style.Width(style.Fill))
	ui.Text(func() string { return fmt.Sprintf(T("共 %d 条规则"), len(p.filteredRules())) }).
		Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	ui.Show(func() bool { return len(p.rules.Get()) == 0 }, func() {
		emptyState(T("正在读取规则…"), "")
	})
	ui.Show(func() bool { return len(p.rules.Get()) > 0 && len(p.filteredRules()) == 0 }, func() {
		emptyState(T("暂无匹配的规则"), "")
	})
	ui.Show(func() bool { return len(p.rules.Get()) > 0 && len(p.filteredRules()) > 0 }, func() {
		cols := []ui.TableColumn{
			{Title: T("类型"), Width: 130, MinWidth: 70},
			{Title: T("内容"), MinWidth: 120},
			{Title: T("策略"), Width: 140, MinWidth: 80},
		}
		dataTable(func() []core.Rule { return p.filteredRules() },
			func(r core.Rule) string { return r.Type + "|" + r.Payload + "|" + r.Proxy }, cols, func(rule core.Rule, col int) {
				switch col {
				case 0:
					ui.Text(rule.Type).Style(style.SingleLine(true))
				case 1:
					ui.Text(orDash(rule.Payload)).Style(style.SingleLine(true)).TruncateMiddle()
				default:
					ui.Text(orDash(rule.Proxy)).Style(style.SingleLine(true))
				}
			})
	})
}

// filteredConnections applies the search box to host, process, rule and
// chain; an empty query keeps the newest-first order from the core.
func (p *panelApp) filteredConnections() []core.Connection {
	conns := p.conns.Get()
	if conns == nil {
		return nil
	}
	all := conns.Connections
	q := strings.ToLower(strings.TrimSpace(p.connFilter.Get()))
	if q == "" {
		return all
	}
	out := make([]core.Connection, 0, len(all))
	for _, conn := range all {
		hay := strings.ToLower(strings.Join([]string{
			connHost(conn),
			conn.Metadata.Process,
			conn.Metadata.ProcessPath,
			conn.Rule,
			conn.RulePayload,
			strings.Join(conn.Chains, " "),
		}, " "))
		if strings.Contains(hay, q) {
			out = append(out, conn)
		}
	}
	return out
}

// filteredRules applies the search box to type, payload and policy.
func (p *panelApp) filteredRules() []core.Rule {
	all := p.rules.Get()
	q := strings.ToLower(strings.TrimSpace(p.ruleFilter.Get()))
	if q == "" {
		return all
	}
	out := make([]core.Rule, 0, len(all))
	for _, rule := range all {
		hay := strings.ToLower(rule.Type + " " + rule.Payload + " " + rule.Proxy)
		if strings.Contains(hay, q) {
			out = append(out, rule)
		}
	}
	return out
}

// connHost names the connection's destination: the SNI/host when the core
// sniffed one, otherwise the IP, always with its port.
func connHost(conn core.Connection) string {
	m := conn.Metadata
	host := m.Host
	if host == "" {
		host = m.SniffHost
	}
	if host == "" {
		host = m.DestinationIP
	}
	if host == "" {
		return "—"
	}
	if m.DestinationPort != "" {
		host = net.JoinHostPort(host, m.DestinationPort)
	}
	return host
}

func connRule(conn core.Connection) string {
	if conn.RulePayload != "" {
		return conn.RulePayload
	}
	return orDash(conn.Rule)
}

func connChain(conn core.Connection) string {
	if len(conn.Chains) == 0 {
		return "—"
	}
	return strings.Join(conn.Chains, " → ")
}

func connProcess(conn core.Connection) string {
	if conn.Metadata.ProcessPath != "" {
		return conn.Metadata.ProcessPath
	}
	if conn.Metadata.Process != "" {
		return conn.Metadata.Process
	}
	return "—"
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func copyText(s string) {
	if s == "" || s == "—" {
		return
	}
	if err := mygo.Clipboard.Write(transfer.TextData(s)); err != nil {
		log.Printf("复制失败: %v", err)
	}
}

func (a *app) closeConnection(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.ctrl.CloseConnection(ctx, id); err != nil {
		log.Printf("关闭连接失败: %v", err)
	}
}

// compactBytes saves the space in a table cell: 1.2KB rather than 1.2 KB.
func compactBytes(n int64) string {
	return strings.ReplaceAll(humanBytes(n), " ", "")
}

// showConnDetail opens a read-only dialog with the parts the table leaves
// out: endpoints, process, matched rule type and start time.
func (p *panelApp) showConnDetail(conn core.Connection) {
	m := conn.Metadata
	source := "—"
	if m.SourceIP != "" {
		source = net.JoinHostPort(m.SourceIP, m.SourcePort)
	}
	lines := []string{
		fmt.Sprintf("%s: %s · %s", T("类型"), orDash(m.Type), orDash(m.Network)),
		fmt.Sprintf("%s: %s", T("来源"), source),
		fmt.Sprintf("%s: %s", T("进程"), connProcess(conn)),
		fmt.Sprintf("%s: %s (%s)", T("匹配规则"), orDash(conn.Rule), orDash(conn.RulePayload)),
		fmt.Sprintf("%s: %s", T("链路"), connChain(conn)),
		fmt.Sprintf("%s: %s (DNS %s)", T("目标地址"),
			orDash(m.DestinationIP), orDash(m.DNSMode)),
		fmt.Sprintf("%s: %s", T("开始"), conn.Start.Local().Format("2006-01-02 15:04:05")),
		fmt.Sprintf("%s: ↓ %s · ↑ %s", T("流量"),
			humanBytes(conn.Download), humanBytes(conn.Upload)),
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   T("连接详情"),
		Message: connHost(conn),
		Detail:  strings.Join(lines, "\n"),
	})
}
