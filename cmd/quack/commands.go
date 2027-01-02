package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func (e event) modifiers() (mod modifiers) {
	if e.ctrl {
		mod |= ctrl
	}
	if e.alt {
		mod |= alt
	}
	if e.shift {
		mod |= shift
	}
	return mod
}

func (c command) event() event {
	return event{key: c.key, ctrl: c.mod&ctrl != 0, alt: c.mod&alt != 0, shift: c.mod&shift != 0}
}

// An overview or compact patch has no editable document behind Find.
func (a *app) commandAvailable(c command) bool {
	if c.id == workspaceGitGraph {
		return a.session != nil && !a.restricted() && (a.workspace != nil || a.remote != nil && a.remote.server != nil)
	}
	if c.id == setupRemoteTools {
		return a.session != nil && a.remoteFor(a.activeName()) != nil && !a.restricted()
	}
	if c.id >= addWorkspaceRoot && c.id <= sharedWindow {
		return a.session != nil && a.state != ""
	}
	if c.id == toggleGitView && a.session != nil && (a.workspace != nil || a.remote != nil && a.remote.server != nil) {
		return true
	}
	if c.id == recoverDeleted {
		return a.session != nil && a.state != "" && (a.remote == nil || a.prefs.TimelineSSH)
	}
	if c.id >= foldBlock && c.id <= unfoldAll {
		return a.canFold()
	}
	if c.id == splitRight || c.id == splitDown {
		return !a.zen && !a.gitPreviewOpen() && !a.workBar() && a.doc() != nil
	}
	if c.id >= nextGroup && c.id <= joinEditors {
		return a.grouped()
	}
	if c.id.isTask() {
		return a.session != nil && !a.restricted() && (a.remote == nil || a.remote.server != nil)
	}
	if c.id == toggleZen {
		return a.canZen()
	}
	return c.available(a.doc()) || (c.id == nextFind || c.id == prevFind || c.id == existingKey && c.key == "F") && a.canFind()
}

func (c command) available(d *document) bool {
	if c.id >= loadExtension || c.id.isTask() || c.id.isTerminal() {
		return true
	}
	switch c.id {
	case toggleFullscreen, toggleZen, showProblemsPanel, showOutputPanel, toggleProblems, toggleOutput, newTab, replaceProject, switchProject, openNewWindow, reopenWindow, restartQuack,
		checkoutBranch, toggleGraph, searchCommits, mergeOther, rebaseOnto, rebaseEdit, amendCommit, undoLastCommit, stashWork, listStashes:
		return true
	}
	if c.id == toggleWordWrap || c.id == defaultWordWrap {
		return !d.binary()
	}
	if c.id == pickLanguage {
		return d != nil && !d.binary()
	}
	if d != nil && d.readOnly {
		switch c.id {
		case existingKey:
			switch c.key {
			case "C", "A", "F", "G", "P", "W", "Tab", "Q", ",":
				return true
			}
			return false
		case nextChangedFile, prevChangedFile, nextChange, prevChange, nextFind, prevFind, matchCase, wholeWord, regularExpression, copyPath, copyLocation, swapEnds, growSelection, shrinkSelection, allMatches, toggleGitView, tabNumber, toggleLastTab, pickKeyboardMode:
			return true
		default:
			return false
		}
	}
	switch c.id {
	case findHex:
		return d.binary()
	case existingKey:
		switch c.key {
		case "P", ",", "R", "W":
			return true
		case "F":
			return d != nil || c.mod&shift != 0
		case "H", "/", "D", "V", "X":
			return d != nil && !d.binary()
		}
		return d != nil
	case reloadProjectSettings:
		return true
	case searchGlobs, toggleLSP, toggleSemantic, matchCase, wholeWord, regularExpression, recentCommands, toggleLastTab, jumpHistory, lastEdit, unsavedTabs, changedFiles, pickGitFile, reopenTab, goBack, goForward, nextResult, prevResult, tabNumber, openCopied,
		newFile, newFolder, nextMatchingFile, prevMatchingFile, copyMatches, nextChangedFile, prevChangedFile, toggleGitView, pickKeyboardMode:
		return true
	case pinTab, nextFind, prevFind, keepTab, revealFile, copyLocation, swapEnds, openFolder, copyPath, closeSaved:
		return d != nil
	default:
		return d != nil && !d.binary()
	}
}

func (a *app) commandKey(e event) bool {
	if (a.prefs.EnableLSP || a.workspace != nil) && a.focus == "code" && (e.ctrl || e.key == "F12") {
		for _, action := range symbolActions {
			if e.key == action.key && e.modifiers() == action.mod && (a.lspAvailable() || action.id == lspSymbols && a.workspace != nil) {
				a.askLSP(action.id)
				return true
			}
		}
	}
	if e.ctrl && e.shift && !e.alt && e.key == "P" {
		a.openCommands()
		return true
	}
	if e.ctrl && !e.alt && !e.shift && isTabNumber(e.key) {
		// SDL on X11 can also send the digit as text after switching tabs.
		a.suppressText = true
		a.switchTab(a.groupTab(int(e.key[0] - '1')))
		return true
	}
	// Shift+Delete is a second binding for Delete Line.
	if a.focus == "code" && e.key == "Delete" && e.shift && !e.ctrl && !e.alt && !a.doc().binary() {
		e.key, e.ctrl = "K", true
	}
	if !e.ctrl && !e.alt && e.key != "F3" && e.key != "F4" && e.key != "F7" && e.key != "F8" {
		return false
	}
	if e.key == "Keypad Enter" {
		e.key = "Return"
	}
	for _, c := range commands {
		if c.id == existingKey || c.key == "" || c.key != e.key {
			continue
		}
		if a.searchFocused() || a.focus == extensionFocus || a.sidebarFocused() {
			if !a.sidebarCommand(c.id) {
				continue
			}
		}
		if e.modifiers() == c.mod && a.commandAvailable(c) {
			a.runCommand(c)
			if c.id.isGroup() || c.id == toggleLastTab || c.id == completeWord || c.id == triggerHints || c.id == acceptCompletionWord || c.id == pickKeyboardMode {
				a.keys.skipText = e.key
			}
			return true
		}
	}
	return false
}

func isTabNumber(key string) bool { return len(key) == 1 && key[0] >= '1' && key[0] <= '9' }

func (a *app) runCommand(c command) {
	if m := a.syncUI.editor; m != nil && c.id >= mergeUseCurrent && c.id <= mergeUndo {
		a.runMergeAction(m, mergeAction(c.id-mergeUseCurrent), -1)
		return
	}
	if (c.id == resolveConflicts || c.id == mergeOther) && a.workspaceGitEnabled() {
		a.pickWorkspaceMerge(c.id == resolveConflicts)
		return
	}
	if c.id == resolveConflicts {
		a.whenSynced(func() { a.recoverMenu(a.syncUI.snap) })
		return
	}
	if a.runExtensionCommand(c) {
		return
	}
	d := a.doc()
	if !a.commandAvailable(c) {
		return
	}
	switch {
	case c.id.isGroup():
		a.groupKey(c.id)
		return
	case c.id.isTask():
		a.taskCommand(c.id)
		return
	case c.id.isTerminal():
		a.terminalCommand(c.id)
		return
	case c.id.isLSP():
		a.askLSP(c.id)
		return
	}
	if t := a.current(); t != nil && t.Untitled && (c.id == revealFile || c.id == openFolder || c.id == copyPath) {
		if t.diff != nil {
			a.message("This tab is a comparison, not a file")
			return
		}
		a.message("Save this tab to a file first")
		return
	}
	switch c.id {
	case toggleFullscreen:
		a.win.toggleFullscreen()
	case toggleZen:
		a.toggleZenMode()
	case newTab:
		a.newUntitled()
	case switchProject:
		a.closeProject = true
	case openNewWindow:
		a.newWindow = true
	case reopenWindow, restartQuack:
		a.restartFromPalette(c.id == restartQuack)
	case checkoutBranch:
		a.pickStatusBranch()
	case toggleGraph:
		a.toggleBranchPanel()
	case mergeOther:
		a.withSnapshot(a.pickMerge)
	case rebaseOnto:
		a.withSnapshot(a.pickRebase)
	case rebaseEdit:
		a.withSnapshot(a.rebaseRecent)
	case amendCommit:
		a.startAmend()
	case undoLastCommit:
		a.withSnapshot(a.undoCommit)
	case stashWork:
		a.withSnapshot(a.stashChanges)
	case listStashes:
		a.withSnapshot(a.pickStash)
	case searchCommits:
		a.openHistorySearch()
	case showProblemsPanel:
		a.showProblemsPanel()
	case showOutputPanel, toggleOutput:
		a.showOutputPanel(c.id == showOutputPanel || !a.logs.visible)
	case toggleProblems:
		a.toggleProblems()
	case foldLevel1, foldLevel2, foldLevel3, foldLevel4, foldLevel5, foldLevel6:
		a.foldCommand(foldLevel, 1+int(c.id-foldLevel1))
	case foldLevel:
		a.askText("Fold by level · 1 is outermost", "1", func(text string) {
			level, err := strconv.Atoi(strings.TrimSpace(text))
			if err != nil || level < 1 || level > 128 {
				a.message("Enter a level from 1 to 128")
				return
			}
			if a.doc() == d {
				a.foldCommand(foldLevel, level)
			}
		})
	case foldBlock, unfoldBlock, foldAll, unfoldAll:
		a.foldCommand(c.id, d.root.prefix(d.main().Head).lines)
	case toggleWordWrap, defaultWordWrap:
		a.setWrap(a.wrapPath(), c.id == defaultWordWrap)
	case pickKeyboardMode:
		a.choices(keyboardPicker, keyboardModes[:], func(i int) {
			p := a.prefs
			p.KeyboardMode = keyboardModes[i]
			if p.KeyboardMode != a.prefs.KeyboardMode {
				a.applyPreferences(p)
			}
		})
		a.picker.choiceIcons = keyboardModeIcons
		a.picker.selected = max(0, slices.Index(keyboardModes[:], a.prefs.KeyboardMode))
	case pickEncoding:
		a.pickEncoding()
	case pickLanguage:
		a.pickLanguage()
	case toggleLineBlame, toggleFileBlame:
		p := a.prefs
		if c.id == toggleLineBlame {
			p.LineBlame = !p.LineBlame
		} else {
			p.FileBlame = !p.FileBlame
		}
		a.applyPreferences(p)
		if (p.LineBlame || p.FileBlame) && d != nil && d.root.len() > maxDiffBytes {
			a.message("Git blame supports text files up to 32 MiB")
		}
	case toggleSemantic:
		p := a.prefs
		p.SemanticHighlighting = !p.SemanticHighlighting
		a.applyPreferences(p)
		if p.SemanticHighlighting {
			a.message("Semantic highlighting enabled")
		} else {
			a.message("Semantic highlighting disabled")
		}
	case toggleLSP:
		p := a.prefs
		p.EnableLSP = !p.EnableLSP
		if p.EnableLSP {
			a.message("LSP enabled")
		} else {
			a.message("LSP disabled")
		}
		a.applyPreferences(p)
	case existingKey:
		a.shortcutAction(c.event())
	case allMatches:
		a.allOccurrences()
	case growSelection:
		a.expandSelection()
	case shrinkSelection, undoMovement:
		if a.restoreSelection() {
			a.reveal()
		} else {
			a.message("No previous selection")
		}
	case subLeft, subRight, subSelectLeft, subSelectRight:
		d.rememberSelection()
		for i, cursor := range d.carets {
			cursor.Head = d.root.subword(cursor.Head, c.id == subRight || c.id == subSelectRight)
			if c.id == subLeft || c.id == subRight {
				cursor.Anchor = cursor.Head
			}
			d.carets[i] = cursor
		}
		a.reveal()
	case recentCommands:
		a.recentCommands()
	case toggleLastTab:
		a.lastUsedTab()
	case pinTab:
		a.pinTab(a.current())
	case jumpHistory:
		a.pickJump()
	case switchTest:
		a.switchTest()
	case acceptCompletion:
		a.acceptAndComplete(d)
	case acceptCompletionWord:
		a.acceptNextWord(d)
	case triggerHints:
		if !a.prefs.InlineHints {
			a.message("Enable inline hints in Preferences → Code assistance")
		} else if a.HintProvider == "" {
			a.message("Choose a hint provider in Preferences → Code assistance")
		} else {
			a.requestHints(a.doc(), true)
		}
	case completeWord:
		a.completeWord()
	case copyToFile, moveToFile:
		a.selectionToFile(c.id == moveToFile)
	case showProjectSettings:
		a.showFileRules()
	case reloadProjectSettings:
		a.reloadProjectSettings()
	case searchGlobs:
		a.editGlobs()
	case matchCase, wholeWord, regularExpression:
		a.toggleSearch(c.id)
	case filterIn, filterOut:
		a.askText(c.name, a.querySelection(), func(q string) { a.filterLines(q, c.id == filterOut) })
	case goSymbol:
		a.clearSearch()
		a.quick = true
		a.search.set("@")
		a.focus = "search"
		a.scheduleSearch()
	case insertSnippet:
		a.insertSnippet()
	case recordMacro:
		a.recordMacro()
	case stopMacro:
		a.stopMacro()
	case playMacro:
		a.playMacro(a.macros.steps)
	case saveMacro:
		a.saveMacro()
	case pickMacro:
		a.pickMacro()
	case compareSave:
		a.startCompare(compareSpec{kind: compareSave})
	case compareTab:
		a.compareTab()
	case compareFile:
		a.clearSearch()
		a.quick, a.quickCompare, a.focus = true, true, "search"
		a.scheduleSearch()
	case closeCompare:
		a.endComparison()
	case refreshCompare:
		a.startCompare(a.lastComparison)
	case restoreHead, restoreIndex:
		a.restoreChange(c.id == restoreIndex)
	case tabNumber:
		n, _ := strconv.Atoi(c.key)
		a.switchTab(a.groupTab(n - 1))
	case keepTab:
		a.keepPreview()
	case revealFile:
		a.revealFile()
	case reopenTab:
		a.reopenTab()
	case lastEdit:
		from := a.location()
		if p := a.nav.lastEdit; p.name != "" && a.restoreLocation(p, false) {
			a.remember(from)
		} else {
			a.message("No last edit available")
		}
	case unsavedTabs, changedFiles:
		a.openFilePicker(c.id)
	case pickGitFile:
		a.openGitEntry(c.name)
	case copyOriginal:
		text := a.originalLines()
		if text == "" {
			a.message("No original Git lines here")
		} else {
			a.copyWithNotice(text, "Original lines copied", "original lines")
		}
	case goBack, goForward:
		a.travel(c.id == goForward)
	case skipMatch:
		a.selectOccurrence(true)
	case replaceProject:
		a.openProjectReplace()
	case replaceSelection:
		if len(d.carets) != 1 || d.main().empty() {
			a.message("Select one block of text to replace in")
			return
		}
		a.prompt("replace")
		a.kept = nil
		a.finder.selection = true
		a.field.set("")
		a.uncoverMatch()
	case findHex:
		a.prompt("find")
		a.finder.hex = true
		a.field.set("")
		a.hexHigh = 0
	case nextFind, prevFind:
		if a.findOpen() && !a.findFocused() {
			a.recordFind()
		}
		if a.lastFind == "" || a.lastHex && !d.binary() {
			a.prompt("find")
			return
		}
		a.searchFile(a.lastFind, c.id == prevFind)
	case nextResult, prevResult:
		a.stepResult(c.id == prevResult)
	case nextChange, prevChange:
		a.stepChange(c.id == prevChange)
	case nextMatchingFile, prevMatchingFile:
		a.stepResultFile(c.id == prevMatchingFile)
	case copyMatches:
		text, msg := a.matchingPaths()
		if text != "" {
			a.copyWithNotice(text, msg, "file paths")
		} else {
			a.message(msg)
		}
	case toggleChange:
		a.toggleChange()
	case toggleGitView:
		a.toggleGitView()
	case nextChangedFile, prevChangedFile:
		a.stepChangedFile(c.id == prevChangedFile)
	case workspaceGitGraph:
		a.openWorkspaceGraph()
	case setupRemoteTools:
		a.initRemote(a.remoteFor(a.activeName()), true)
	case sharedWindow:
		a.openFolderWindow()
	case addWorkspaceRoot:
		a.askAddFolder()
	case addRemoteWorkspaceRoot:
		a.askAddSSHFolder()
	case openWorkspaceFile:
		a.promptOpenWorkspace()
	case exportWorkspaceFile:
		a.promptExportWorkspace()
	case recoverDeleted:
		a.recoverDeletedFiles("")
	case newFile, newFolder:
		a.newEntry(c.id == newFolder)
	case openFolder:
		a.openExternal(filepath.Dir(d.path))
	case copyPath:
		a.copyEntryPath(a.activeName())
	case closeSaved:
		a.closeSavedTabs()
	case openCopied:
		a.openLocation(clipboard())
	case swapEnds:
		d.rememberSelection()
		for i, cur := range d.carets {
			d.carets[i] = cursor{cur.Head, cur.Anchor}
		}
		a.reveal()
	case copyLocation:
		if d.src != nil && d.src.ready != nil && !d.indexedThrough(d.main().Head) {
			err := d.installIndex(<-d.src.indexResults())
			a.finishJump(d, err)
			if a.warnError(err) {
				return
			}
		}
		a.copyWithNotice(a.fileLocation(), "File location copied", "file location")
	case matchBracket, selectBrackets:
		a.jumpBracket(c.id == selectBrackets)
	case removeCursor:
		if len(d.carets) > 1 {
			d.rememberSelection()
			d.carets = d.carets[:len(d.carets)-1]
			a.reveal()
		}
	default:
		a.runEditCommand(d, c.id)
	}
}

func (a *app) runEditCommand(d *document, id commandID) {
	version := d.version
	a.target, d.pending = nil, -1
	var err error
	switch id {
	case insertAbove, insertBelow:
		err = d.insertLine(id == insertAbove)
	case addAbove, addBelow:
		d.rememberSelection()
		err = d.addCursor(id == addAbove)
	case selectLines:
		d.rememberSelection()
		err = d.lineCommand(id)
	case splitSelection:
		d.rememberSelection()
		err = d.splitLines()
	case toSpaces, toTabs:
		err = d.convertIndent(id == toTabs)
	case trimSpaces:
		err = d.trimTrailing()
	case pasteLines:
		err = d.pasteLines(clipboard())
	default:
		err = d.lineCommand(id)
	}
	if a.warnError(err) {
		return
	}
	if version != d.version {
		a.editDone()
	} else {
		a.reveal()
	}
}
