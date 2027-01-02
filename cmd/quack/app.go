package main

import (
	"context"
	"time"
)

const (
	bar     = 42
	scrollW = 12
)

type entry struct {
	name   string
	dir    bool
	depth  int
	staged bool // repository-relative row in the Staged section
}

type app struct {
	setups         map[*sshProject]*setupWork
	repoJob        chan []repositoryAction
	repoCancel     context.CancelFunc
	shared         *sharedSession
	workspaceWait  func(<-chan struct{}, func())
	nextWorkspace  string
	passive        *editorGroup
	scopeHits      []scopeHit
	zen            bool
	term           *terminalPanel
	web            webViews
	handlers       *editorHandlers
	wrapWork       *wrapRequest
	syncUI         syncState
	comparison     *comparison
	lastComparison compareSpec
	quickCompare   bool
	quickSymbols   bool
	symbolIndex    *projectSymbolIndex
	macros         macroState
	assist         *assistance
	assistWork     <-chan func()
	completion     *wordCompletion
	wordLookup     <-chan func()
	options        matchOptions
	highlight      [2]matcher // the latest query and the one before it
	block          boxSelection
	resultList
	*session
	*painter
	prefs                      preferences
	unsaved                    *preferences // from before a save that failed
	keys                       keyboard
	shortcuts                  *keymap // nil until first needed
	welcome                    *welcomeScreen
	settings                   *settingsPage
	clearingCaches             <-chan error
	saving                     *saveBatch
	copying                    *copyJob
	moving                     *moveJob
	trash                      *trashRequest
	download                   *downloadRequest
	refreshing                 *remoteRefresh
	waiting                    bool    // for a remote answer, with a notice
	queued                     []event // input that arrived during such a wait
	released                   event   // pointer to replay after the release is drawn
	openResult                 chan error
	entries                    []entry
	treeSelect                 int
	folderTree                 *folderTree
	treeMenu                   *treeMenu
	naming                     *treeNaming
	replacementGaps            []replacementGap
	search, field, replacement input
	focus, dialog              string
	quick                      bool
	quickClick                 string
	quickCommit                string // the commit the last click opened from the log
	previousResults            resultList
	searchBar                  searchScrollbar
	spinnerFrame               int
	nextSpin                   time.Time
	loading                    loadingSpinner
	output                     chan result
	cancel                     context.CancelFunc
	startSearch                time.Time
	tabs                       []tabArea
	strip                      barLayout
	pressed                    barButton
	link                       editorLink
	startName                  input
	startFolders               position
	copiedFolder               editorRegion
	rootCopied                 time.Time // until when the start screen confirms it
	tip                        int       // on the start screen
	tipsLeft                   []int     // unseen tips in this shuffle
	tipCache                   tipCache
	tipMotion                  *tipTransition
	symbolHeld                 bool
	linkedSymbol               cursor
	saveHover                  barButton
	commitHint                 *commitHint
	pendingCommitHint          *gitHistory
	buttonHint                 string
	buttonHintAt               time.Time
	dialogPressed, closeFocus  dialogPart
	pendingClose               tabGroup
	tabRow                     tabStrip
	overviewTab                box // tab for every change of the open commit
	guest                      box // tab for a file shown from a commit or the index
	status                     statusBar
	statusColors               statusPalette
	git                        gitTracker
	blame                      blameTracker
	avatars                    avatarStore
	extensions                 extensionStore
	gitView                    *gitView
	history                    *gitHistory // owns the sidebar, or the part above the panel
	graph                      *gitHistory // in the panel below the file tree
	rebase                     *rebaseList
	amend                      amendState
	graphMoved                 bool // into the panel since the last single click
	revision                   *revisionPreview
	checkout                   *checkoutRequest
	review                     *gitReview
	commit                     commitField
	gitJob                     chan gitResult
	checkoutLabelAt            time.Time
	nextGitProgress            time.Time
	hold                       editorHold
	gitCancel                  context.CancelFunc
	gitCancelAt                time.Time
	pendingStage               *stageRequest
	changes                    diffTracker
	minimap                    minimap
	extraMaps                  []minimap
	mx, my                     int
	myOffsetPx                 int
	drag                       string
	dragUnit                   selectionUnit
	dragStart                  cursor
	selectionFrame             time.Time
	arrow                      arrowMotion
	wheel, horizontal          wheelMotion
	sideMotion, fieldMotion    wheelMotion
	gesture                    scrollGesture
	cadence                    wheelCadence
	grab, dragButton           int
	corner                     splitCorner
	logoX, logoY               int
	notice                     string
	noticeIcon                 symbol
	until, checkpoint          time.Time
	paint, quit, focused       bool
	closeProject, newWindow    bool
	returning                  *worldReturn
	restart                    restartRequest
	trace                      bool
	suppressText               bool
	hexHigh                    byte // first hex digit, waiting for its pair
	opened                     time.Time
	target                     *pendingJump
	lastFind                   string
	lastHex                    bool
	finder                     findState
	kept                       *keptFind
	projectReplace             projectReplace
	projectFilter              projectFilter
	saveAs                     saveAsRequest
	scanning                   *fileScan
	goTypes                    goTypeIndex
	lsp                        *lspClient
	nav                        navigation
	picker                     *commandPalette
}

func (a *app) message(s string) { a.notify(iconInfo, s) }
func (a *app) notify(id symbol, s string) {
	a.noticeIcon, a.notice = id, s
	a.until = time.Now().Add(4 * time.Second)
	a.paint = true
}

func cancelIfSet(cancel context.CancelFunc) {
	if cancel != nil {
		cancel()
	}
}

func (a *app) messageError(err error) bool { return a.notifyError(iconInfo, err) }
func (a *app) warnError(err error) bool    { return a.notifyError(iconWarning, err) }

func (a *app) notifyError(id symbol, err error) bool {
	if err == nil {
		return false
	}
	a.notify(id, err.Error())
	return true
}

func (a *app) editDone() {
	a.cancelHints()
	a.completion = nil
	a.hold.wait(time.Time{}) // typing must show up at once
	if a.comparison != nil {
		a.endComparison()
		a.message("Draft changed · Refresh Comparison")
	}
	a.closeHunk()
	a.keepPreview()
	a.reveal()
	a.nav.lastEdit = a.location()
	a.scheduleAfterEdit()
}

func (a *app) scheduleAfterEdit() {
	if a.checkpoint.IsZero() {
		a.checkpoint = time.Now().Add(450 * time.Millisecond)
	}
	a.scheduleSearch()
}

func (a *app) tick() {
	if len(a.setups) > 0 {
		a.pollSetups()
	}
	if a.repoJob != nil {
		a.pollRepoJob()
	}
	if a.session != nil && a.shareStart != nil {
		a.pollShared()
	}
	if a.session != nil && a.offlineWarning.Swap(false) {
		a.notify(iconWarning, "Could not cache open SSH files for offline use")
	}
	if a.session != nil && a.workspace != nil {
		a.pollWorkspace()
	}
	if a.term != nil {
		a.pollTerminals()
	}
	if a.web.client != nil {
		a.pollWeb()
		a.web.advanceIndicators(time.Now())
	}
	if a.assist != nil || a.assistWork != nil {
		a.pollAssistance(time.Now())
	}
	if a.completion != nil || a.wordLookup != nil {
		a.pollWordHint()
	}
	if a.macros.replay != nil {
		a.advanceMacro()
	}
	if a.scanning != nil {
		a.pollScan()
	}
	if a.moving != nil {
		a.finishMove()
	}
	if a.saving != nil {
		a.finishSave(false)
	}
	if a.copying != nil {
		a.finishCopy()
	}
	if a.trashing() {
		a.finishTrash()
	}
	now := time.Now()
	if !a.buttonHintAt.IsZero() && !now.Before(a.buttonHintAt) {
		a.buttonHintAt = time.Time{}
		a.paint = true
	}
	a.pollDownloads()
	a.pollRefresh()
	if a.slowSaving() && !a.saving.slow {
		a.saving.slow, a.paint = true, true
	}
	a.pollGitJob()
	a.pollGit(now)
	a.pollSync(now)
	a.pollMerge(now)
	a.restoreMerge()
	a.pollWorld()
	a.pollHistory()
	if a.clearingCaches != nil {
		a.pollClearCaches()
	}
	a.pollAvatars()
	a.pollReview()
	a.restoreKept()
	a.pollOverview(a.overview())
	a.pollDiff(now)
	a.pollGitProgress(now)
	a.animateScroll(now)
	if a.goTypes.pending != nil {
		a.pollGoTypes()
	}
	if a.prefs.FileBlame || a.prefs.LineBlame || a.blame.key.root != nil {
		a.tickBlame(now)
	}
	if a.prefs.EnableLSP {
		a.tickDiagnostics(now)
	}
	if a.commitHint != nil {
		a.tickCommitHint(now)
	}
	a.tickInspector(a.inspection(), now)
	a.tickRootCopy(now)
	a.tickProblemCopy(now)
	a.animateTip(now)
	if a.lsp != nil {
		a.tickHover(now)
		if a.lsp.semantic != nil {
			a.tickSemantic(now)
		}
	}
	a.animateTabs(now)
	if !a.startSearch.IsZero() && now.After(a.startSearch) {
		a.runSearch()
	}
	if a.output != nil {
		a.drain()
	}
	a.animateSearch(now)
	a.animateLoading(now)
	if a.notice != "" && now.After(a.until) {
		a.notice = ""
		a.paint = true
	}
	select {
	case err := <-a.openResult:
		a.openResult = nil
		if err != nil {
			a.notify(iconWarning, "Could not open in the default app · "+err.Error())
		}
	case err := <-a.writing:
		a.writing = nil
		if err != nil {
			a.notify(iconWarning, "Draft checkpoint failed · "+err.Error())
			a.checkpoint = now.Add(5 * time.Second)
		}
	default:
	}
	if a.writing == nil && !a.checkpoint.IsZero() && now.After(a.checkpoint) {
		a.startCheckpoint()
		a.checkpoint = time.Time{}
	}
	for _, t := range a.Tabs {
		d := t.doc
		if d == nil || d.src.ready == nil {
			continue
		}
		if !d.src.indexStarted && a.paint && a.win != nil && d == a.doc() {
			continue // render starts this one after the first swap
		}
		if done, e := d.pollIndex(); done {
			a.paint = true
			if e != nil {
				if a.revision != nil && d == a.revision.draft {
					a.closeRevision()
				}
				a.notify(iconWarning, e.Error())
			}
			if d.pending >= 0 {
				if d == a.doc() {
					a.scrollTo(a.editorColumns(), 0)
					a.revealJump(d.root.prefix(d.pending).lines)
				}
				d.pending = -1
			}
			a.finishJump(d, e)
		}
	}
	if a.wrapWork != nil {
		a.advanceWrap()
	}
	a.pollMinimap(now)
	a.pollWatch()
	a.pollExtensions(now)
}

// These animations share the display's frame clock.
func (a *app) animating() bool {
	return a.web.fading || a.scrolling() || !a.tabRow.last.IsZero() || a.tipMotion != nil ||
		a.session != nil && a.groups != nil && a.groups.animating
}

func (a *app) wait() int {
	if a.paint || a.web.repaint || a.macros.replay != nil {
		return 0
	}
	if a.assist != nil && !a.assist.due.IsZero() {
		return 16
	}
	if a.wrapWork != nil || a.animating() {
		return 1
	}
	for i := range a.extraMaps {
		if m := &a.extraMaps[i]; m.result != nil || !m.due.IsZero() {
			return 8
		}
	}
	if !a.rootCopied.IsZero() {
		return 16
	}
	if h := a.commitHint; h != nil && (!h.leave.IsZero() || !h.copiedUntil.IsZero()) {
		return 16
	}
	if v := a.inspection(); v != nil && (!v.copiedUntil.IsZero() || !v.picked.copied.IsZero()) {
		return 16
	}
	if a.lsp != nil {
		if a.lsp.hover.busy() {
			return 16
		}
		if !a.lsp.diagnostics.due.IsZero() || a.lsp.diagnostics.pending != nil || a.lsp.semantic.busy() {
			return 32
		}
	}
	if a.clearingCaches != nil || a.goTypes.pending != nil || a.scanning != nil || a.saving != nil || a.copying != nil || a.moving != nil || a.trashing() || a.output != nil || !a.startSearch.IsZero() || a.minimap.result != nil {
		return 8
	}
	for _, t := range a.Tabs {
		if t.doc != nil && t.doc.src.ready != nil {
			return 12
		}
	}
	if a.avatars.pending > 0 || a.syncUI.busy != nil || a.blame.pending != nil || !a.blame.due.IsZero() || a.revision.busy() || a.overview().busy() || a.history.busy() || a.graph.busy() || a.gitJob != nil || a.review != nil && a.review.loading != nil || a.git.result != nil || a.git.panel.results != nil || a.changes.result != nil || !a.changes.due.IsZero() || !a.minimap.due.IsZero() {
		return 32
	}
	if a.loading.shown && a.focused {
		return 32
	}
	if n := a.extensionWait(); n < 500 {
		return n
	}
	if c := a.syncUI.editor; c != nil && !c.saveAt.IsZero() {
		return 80
	}
	if !a.checkpoint.IsZero() || a.notice != "" || a.downloading() || a.refreshing != nil {
		return 80
	}
	// Keep checking asynchronous completions that don't post SDL events.
	if a.writing != nil || a.openResult != nil || a.lsp != nil || a.syncUI.peer != nil || !a.buttonHintAt.IsZero() || a.git.requested && a.remote == nil {
		return 500
	}
	if !a.focused || a.git.next.IsZero() {
		return 30000
	}
	// An unrelated input event must not postpone a scheduled Git refresh.
	now := time.Now()
	wait := 30000
	if a.settings == nil {
		wait = clamp(int((a.git.next.Sub(now)+time.Millisecond-1)/time.Millisecond), 0, wait)
	}
	for _, due := range [...]time.Time{a.syncUI.next, a.syncUI.auto} {
		if due.After(now) {
			wait = min(wait, int((due.Sub(now)+time.Millisecond-1)/time.Millisecond))
		}
	}
	return wait
}
