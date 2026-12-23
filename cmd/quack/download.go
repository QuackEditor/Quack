package main

// A remote file that is too large to download without asking.
type downloadRequest struct {
	name    string
	size    int64
	preview bool
}

func (a *app) askDownload(name string, size int64, preview bool) {
	a.download = &downloadRequest{name, size, preview}
	a.dialog, a.focus, a.closeFocus = "download", "dialog", closeCancel
	a.dialogPressed = noPart
	a.paint = true
}

// Ask again about the current tab after an explicit refresh. Regaining focus
// only leaves the notice, so a declined download does not keep asking.
func (a *app) retryDownload() {
	if t := a.current(); t != nil && t.large > 0 {
		a.askDownload(t.Name, t.large, t.Preview)
	}
}

func (a *app) confirmDownload(yes bool) {
	r := a.download
	a.download, a.dialog, a.focus = nil, "", "code"
	if !yes {
		return
	}
	defer a.remember(a.location())
	for i, t := range a.Tabs {
		if t.Name != r.name {
			continue
		}
		t.Accepted = r.size
		if t.doc != nil {
			a.checkTab(t, true, a.stat)
			if t.large > 0 {
				a.askDownload(t.Name, t.large, t.Preview)
			}
		} else {
			a.showTab(i)
		}
		return
	}
	a.openAccepted(r.name, r.preview, r.size)
}
