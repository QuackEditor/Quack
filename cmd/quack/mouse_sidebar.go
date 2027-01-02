package main

func (a *app) sidebarPress(e event, searchRow box, doubleClick bool, commit string) {
	var afterHit func()
	defer a.finishPress(&afterHit)
	x, y := e.x, e.y

	// The first click of a double-click can put the panel under the pointer.
	a.graphMoved = a.graphMoved && e.clicks > 1
	again := e.button == 1 && a.graphMoved
	// The commit can cover the list after the first click.
	if doubleClick && commit != "" && (again || a.commits() == nil) {
		a.keepCommit(commit)
		return
	}
	if e.button == 1 && !again && a.graphHandle().has(x, y) {
		a.pressGraphHandle(y, doubleClick)
		return
	}
	if a.pressRebase(e) || a.pressView(e) || a.pressConflicts(e) {
		return
	}
	if a.syncGear().has(x, y) {
		if e.button == 1 && !again {
			a.pressSyncGear()
		}
		return
	}
	if e.button == 1 && a.syncBar(x, y, true) {
		return
	}
	if searchRow.has(x, y) {
		if e.button != 1 {
			return
		}
		if f := a.historyField(); f != nil {
			a.focus = "historyQuery"
			if a.clearBox().has(x, y) {
				a.clearHistorySearch()
				return
			}
			a.clickInput(f, a.searchBox(), e)
			return
		}
		if a.clearBox().has(x, y) {
			a.clearSearch()
			return
		}
		a.focus = "search"
		a.clickInput(&a.search, a.searchBox(), e)
		return
	}
	if a.graphBar().has(x, y) {
		if e.button == 1 && !again && a.graphSearchButton().has(x, y) {
			a.openHistorySearch()
		} else if e.button == 1 && !again {
			a.pressGraphHandle(y, doubleClick)
		}
		return
	}
	p := a.sidebarAt(y)
	s := p.scrollList
	if h := a.commits(); h != nil && s.pos == &h.row && e.button == 1 && y >= s.top()+s.height {
		afterHit = func() { a.pressHistoryTrack(s, x, y) }
		return
	}
	if p.first > 0 && y >= s.header && y < s.top() {
		if e.button == 1 && !a.wantsResults() {
			if a.gitFoldButton(p).has(x, y) {
				a.openEntry(p.first - 1)
			} else {
				a.treeSelect = p.first - 1
				a.openReview(a.entries[a.treeSelect])
				if doubleClick && a.showingKept() && a.current().diff.changes != nil {
					a.keepPreview()
				}
				a.focus = "tree"
			}
		}
		return
	}
	if a.sidebarTrack(s).has(x, y) {
		if s.limit() > 0 {
			a.searchBar.hold = false
		}
		afterHit = func() { a.startDrag(s, y, p.scrollMode()) }
		return
	}
	if v := a.inspection(); v != nil && p.first != graphRows && !a.wantsResults() && y >= s.header && y < s.top()+s.height {
		a.inspectorPress(e, s, v)
		return
	}
	if y >= s.top()+s.height || y < s.top()-s.visualOffset() {
		return
	}
	i := s.index(y)
	if a.wantsResults() {
		if i >= len(a.results) {
			return
		}
		if e.button == 1 && x < 31 && a.replacingProject() {
			a.toggleReplacement(i)
			return
		}
		afterHit = func() {
			path, quick := a.results[i].path, a.quick
			a.jump(i)
			if a.activeName() == path {
				if doubleClick {
					a.keepPreview()
				} else if quick && e.button == 1 {
					a.quickClick = path
				}
			}
		}
		return
	}
	if a.history != nil || p.first == graphRows {
		if again && p.first == graphRows {
			return
		}
		i := a.historyAt(x, y)
		if i < 0 {
			return
		}
		if e.button == 1 {
			hit := a.historyTarget(i, x)
			afterHit = func() {
				h := a.commits()
				if h == nil || i >= len(h.rows) {
					return
				}
				id := h.rows[i].id
				if doubleClick && id == commit {
					a.keepCommit(id)
					return
				}
				a.chooseHistory(i, hit.ref, hit.hash)
				a.quickCommit = id
			}
		} else if e.button == 3 {
			a.historyMenu(e, i, a.historyTarget(i, x))
		}
		return
	}
	if p.first < 0 || p.first > 0 && (y < s.origin() || i >= s.count) {
		return
	}
	i, level, pinned := a.treeHit(p, y)
	if e.button == 3 {
		m := &treeMenu{x: x, y: y, selected: -1, fileTree: a.gitView == nil, remote: a.remote != nil}
		if y >= s.origin() && i < len(a.entries) {
			m.item = a.entries[i]

			if a.gitView != nil {
				if r := a.changesRepo(); r != nil {
					if !m.item.dir {
						a.openFolderChange(*r, m.item, &e)
					}
					return
				}
				if m.item.name == "" || m.item.staged && m.item.dir {
					return
				}
				if !m.item.dir {
					a.gitMenu(e, m.item, nil, "")
					return
				}
			}
		}
		if m.fileTree && m.item.name != "" {
			a.showFileMenu(e, m.item)
			return
		}
		a.treeMenu = m
		return
	}
	if e.button == 1 && a.gitView == nil && (y < s.origin() || i >= len(a.entries)) {
		// Tree focus keeps the active tab from highlighting its file.
		a.treeSelect, a.focus = -1, "tree"
		return
	}
	if i >= len(a.entries) {
		return
	}
	item := a.entries[i]
	if e.button == 1 && a.folderBranchHit(item, x, y) {
		a.selectFolderGraph(item.name)
		return
	}
	if e.button == 1 && a.canStageRow(item) && a.stageBox(s, i-p.first).has(x, y) {
		// The row moves away at once. Don't stage whatever replaces it.
		if !doubleClick {
			a.startStage(&stageRequest{status: a.git.gitStatus, item: item})
		}
		return
	}
	if pinned {
		// When its children disappear, leave the folder where it was clicked.
		s.moveTo(s.pad + (i-p.first-level)*s.stride)
	}
	a.openEntry(i)
	if doubleClick && !item.dir && !item.staged && a.review == nil && a.activeName() == item.name {
		a.keepPreview()
	} else if a.gitView != nil {
		a.focus = "tree"
	}
	return
}
