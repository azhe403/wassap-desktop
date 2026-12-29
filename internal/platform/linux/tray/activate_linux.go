package tray

import "github.com/godbus/dbus/v5"

const itemInterface = "org.kde.StatusNotifierItem"

// item replaces the library's StatusNotifierItem methods to add the one that
// receives an XDG activation token. Wayland lets a window come to the front
// only with such a token, and the tray host sends it just before a click.
type item struct{ c *Controller }

func (i item) ProvideXdgActivationToken(token string) *dbus.Error {
	i.c.mu.Lock()
	i.c.token = token
	i.c.mu.Unlock()
	return nil
}

func (i item) Activate(_, _ int32) *dbus.Error {
	go i.c.hooks.Open(i.c.takeToken())
	return nil
}

func (item) SecondaryActivate(_, _ int32) *dbus.Error { return &dbus.ErrMsgUnknownMethod }

func (item) ContextMenu(_, _ int32) *dbus.Error { return &dbus.ErrMsgUnknownMethod }

func (item) Scroll(int32, string) *dbus.Error { return &dbus.ErrMsgUnknownMethod }

// export must run after the library has exported its own methods.
func (i item) export(conn *dbus.Conn) error {
	return conn.ExportSubtreeMethodTable(map[string]any{
		"ProvideXdgActivationToken": i.ProvideXdgActivationToken,
		"Activate":                  i.Activate,
		"SecondaryActivate":         i.SecondaryActivate,
		"ContextMenu":               i.ContextMenu,
		"Scroll":                    i.Scroll,
	}, itemPath, itemInterface)
}

// takeToken returns the pending activation token, which is good for one use.
func (c *Controller) takeToken() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	token := c.token
	c.token = ""
	return token
}
