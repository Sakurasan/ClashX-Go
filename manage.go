package main

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// manageWindow is the ClashX-style 托管的配置文件 list: every managed
// subscription with its link and update time, edited with 添加/更新/删除.
type manageWindow struct {
	app      *app
	win      *mygo.Window
	list     ui.ListState
	selected int
}

func (a *app) showManageWindow() {
	m := a.manage
	if m == nil {
		m = &manageWindow{app: a, selected: -1}
		m.list.Selected = &m.selected
		m.win = mygo.NewWindow(mygo.WindowOptions{
			Title: T("托管的配置文件"), Width: 640, Height: 360,
			Hidden: true, DisableMinimize: true,
			Content: ui.View(m.view),
		})
		m.win.OnClose(a.closeToHide(m.win))
		a.manage = m
	}
	for i, p := range a.settings.profiles {
		if p.Name == a.settings.activeProfile {
			m.selected = i
		}
	}
	m.win.Show()
	m.win.Center()
	m.win.Update(func() {})
}

func (m *manageWindow) view() {
	c := ui.Current()
	t := c.Theme()
	c.SetTheme(appleTheme(t.Dark))
	profiles := m.app.settings.profiles
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Text("托管的配置文件：").Style(s.FontSize(13), s.FontWeight(s.Bold))
		cols := []ui.TableColumn{
			{Title: T("链接")},
			{Title: T("配置文件名称"), Width: 150},
			{Title: T("更新时间"), Width: 110},
		}
		// TODO(mygo 1.0): ui.Table takes the items and a key in 1.0, not a *ListState: ui.Table(items, key, columns, func(it T, col int) { … }); selection is .Select or .SelectMany
		ui.Table(&m.list, cols, len(profiles), func(row, col int) {
			p := profiles[row]
			switch col {
			case 0:
				ui.Text(p.URL).Style(s.SingleLine(true)).TruncateMiddle()
			case 1:
				ui.Text(p.Name).Style(s.SingleLine(true))
			case 2:
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if p.UpdatedAt.IsZero() {
					ui.Text("—")
				} else {
					ui.Text(p.UpdatedAt.Local().Format("01-02 15:04"))
				}
			}
		}).Style(s.Grow(1)).OnSubmit(func() {
			if p := m.current(); p != nil {
				m.app.selectProfile(p.Name)
			}
		})
		ui.Row().Style(s.Gap(8)).Children(func() {
			nativeButton(T("添加"), buttonPrimary, m.app.showSubscriptionDialog)
			nativeButton(T("更新"), buttonSecondary, m.onUpdate)
			nativeButton(T("删除"), buttonDestructive, m.onDelete)
		})
	})
}

func (m *manageWindow) current() *subscriptionProfile {
	if m.selected >= 0 && m.selected < len(m.app.settings.profiles) {
		return &m.app.settings.profiles[m.selected]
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
	go func() {
		n, err := a.updateProfile(name)
		if err != nil {
			a.reportError(T("更新订阅"), err.Error())
			return
		}
		a.menu.rebuild()
		m.win.Update(func() {})
		a.showToast(T("订阅已更新"), fmt.Sprintf("%s：%d 个节点。", name, n))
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
	m.selected = -1
	m.app.removeProfile(p.Name)
	m.win.Update(func() {})
}
