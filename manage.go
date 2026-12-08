package main

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// manageWindow is the ClashX-style 托管的配置文件 list: every managed
// subscription with its link and update time, edited with 添加/更新/删除.
type manageWindow struct {
	app *app
	win *mygo.Window
	// list is the subscriptions the table shows; sel is the row chosen.
	list *ui.Signal[[]subscriptionProfile]
	sel  *ui.Signal[string]
}

func (a *app) showManageWindow() {
	m := a.manage
	if m == nil {
		m = &manageWindow{
			app:  a,
			list: ui.NewSignalFunc[[]subscriptionProfile](nil, slices.Equal),
			sel:  ui.NewSignal(""),
		}
		m.win = mygo.NewWindow(mygo.WindowOptions{
			Title: T("托管的配置文件"), Width: 640, Height: 360,
			Hidden: true, DisableMinimize: true,
			Content: ui.View(m.view),
		})
		m.win.OnClose(a.closeToHide(m.win))
		a.manage = m
	}
	m.list.Set(a.settings.profiles)
	m.sel.Set(a.settings.activeProfile)
	m.win.Show()
	m.win.Center()
}

func (m *manageWindow) view() {
	c := ui.Current()
	c.SetThemes(appleTheme(false), appleTheme(true))
	ui.Dynamic(func() {
		langRev.Get()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
			ui.Text("托管的配置文件：").Style(s.FontSize(13), s.FontWeight(s.Bold))
			cols := []ui.TableColumn{
				{Title: T("链接")},
				{Title: T("配置文件名称"), Width: 150},
				{Title: T("更新时间"), Width: 110},
			}
			t := dataTable(func() []subscriptionProfile { return m.list.Get() },
				func(p subscriptionProfile) string { return p.Name }, cols, func(p subscriptionProfile, col int) {
					switch col {
					case 0:
						ui.Text(p.URL).Style(s.SingleLine(true)).TruncateMiddle()
					case 1:
						ui.Text(p.Name).Style(s.SingleLine(true))
					case 2:
						if p.UpdatedAt.IsZero() {
							ui.Text("—")
						} else {
							ui.Text(p.UpdatedAt.Local().Format("01-02 15:04"))
						}
					}
				})
			t.Rows.Select(m.sel)
			t.Rows.OnActivate(func(p subscriptionProfile) { m.app.selectProfile(p.Name) })
			ui.Row().Style(s.Gap(8)).Children(func() {
				nativeButton(T("添加"), buttonPrimary, m.app.showSubscriptionDialog)
				nativeButton(T("更新"), buttonSecondary, m.onUpdate)
				nativeButton(T("删除"), buttonDestructive, m.onDelete)
			})
		})
	})
}

func (m *manageWindow) current() *subscriptionProfile {
	name := m.sel.Peek()
	if name == "" {
		return nil
	}
	for i := range m.app.settings.profiles {
		if m.app.settings.profiles[i].Name == name {
			return &m.app.settings.profiles[i]
		}
	}
	return nil
}

func (m *manageWindow) onUpdate() {
	p := m.current()
	if p == nil {
		m.app.reportError("更新", "请先在列表中选中一个订阅。")
		return
	}
	a, name := m.app, p.Name
	c := ui.Current()
	go func() {
		n, err := a.updateProfile(name)
		if err != nil {
			a.reportError(T("更新订阅"), err.Error())
			return
		}
		// The table and the toast belong to the window's thread.
		c.Post(func() {
			a.menu.rebuild()
			m.list.Set(a.settings.profiles)
			a.showToast(T("订阅已更新"), fmt.Sprintf("%s：%d 个节点。", name, n))
		})
	}()
}

func (m *manageWindow) onDelete() {
	p := m.current()
	if p == nil {
		m.app.reportError(T("删除"), "请先在列表中选中一个订阅。")
		return
	}
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type: mygo.MessageQuestion, Title: T("删除订阅"),
		Message: fmt.Sprintf(T("确定删除订阅「%s」？其订阅文件会一并移除。"), p.Name),
		Buttons: []string{T("删除"), "取消"}, CancelButton: 1,
	})
	if err != nil || r.Button != 0 {
		return
	}
	m.sel.Set("")
	m.app.removeProfile(p.Name)
	m.list.Set(m.app.settings.profiles)
}
