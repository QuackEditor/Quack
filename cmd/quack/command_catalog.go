package main

type commandID int

const (
	existingKey commandID = iota
	selectLines
	deleteLines
	joinLines
	moveUp
	moveDown
	duplicateUp
	duplicateDown
	sortAscending
	sortDescending
	uppercase
	lowercase
	removeCursor
	matchBracket
	copyLocation
	nextChange
	prevChange
	nextFind
	prevFind
	nextResult
	prevResult
	keepTab
	revealFile
	reopenTab
	goBack
	goForward
	tabNumber
	openCopied
	swapEnds
	insertAbove
	insertBelow
	addAbove
	addBelow
	pasteLines
	nextMatchingFile
	prevMatchingFile
	copyMatches
	toggleChange
	nextChangedFile
	prevChangedFile
	newFile
	newFolder
	recoverDeleted
	addWorkspaceRoot
	addRemoteWorkspaceRoot
	openWorkspaceFile
	exportWorkspaceFile
	sharedWindow
	setupRemoteTools
	workspaceGitGraph
	openFolder
	copyPath
	closeSaved
	trimSpaces
	splitSelection
	selectBrackets
	lastEdit
	unsavedTabs
	changedFiles
	pickGitFile
	copyOriginal
	skipMatch
	replaceSelection
	replaceProject
	pickerChoice
	pickerHeading
	findHex
	restoreHead
	restoreIndex
	compareSave
	compareFile
	compareTab
	closeCompare
	refreshCompare
	recordMacro
	stopMacro
	playMacro
	saveMacro
	pickMacro
	insertSnippet
	goSymbol
	matchCase
	wholeWord
	regularExpression
	searchGlobs
	showProjectSettings
	reloadProjectSettings
	filterIn
	filterOut
	copyToFile
	moveToFile
	recentCommands
	toggleLastTab
	pinTab
	jumpHistory
	switchTest
	completeWord
	triggerHints
	acceptCompletion
	acceptCompletionWord
	allMatches
	growSelection
	shrinkSelection
	undoMovement
	subLeft
	subRight
	subSelectLeft
	subSelectRight
	toTabs
	toSpaces
	toggleLSP
	lspDefinition
	lspTypeDefinition
	lspImplementation
	lspReferences
	lspRename
	lspSignature
	lspActions
	lspRefactor
	lspExtract
	lspInline
	lspRewrite
	lspOrganizeImports
	lspFixAll
	lspSymbols
	toggleSemantic
	toggleGitView
	toggleLineBlame
	toggleFileBlame
	pickKeyboardMode
	toggleFullscreen
	toggleZen
	foldBlock
	unfoldBlock
	foldLevel
	foldLevel1
	foldLevel2
	foldLevel3
	foldLevel4
	foldLevel5
	foldLevel6
	foldAll
	unfoldAll
	toggleWordWrap
	defaultWordWrap
	switchProject
	openNewWindow
	reopenWindow
	restartQuack
	checkoutBranch
	pickEncoding
	pickLanguage
	toggleGraph
	searchCommits
	mergeOther
	rebaseOnto
	rebaseEdit
	amendCommit
	undoLastCommit
	stashWork
	listStashes
	newTab
	runTask
	runLastTask
	cancelTask
	toggleTerminal
	newTerm
	localTerm
	splitTerm
	nextTerm
	prevTerm
	copyTerm
	pasteTerm
	closeTerm
	toggleProblems
	toggleOutput
	showProblemsPanel
	showOutputPanel
	splitRight
	splitDown
	nextGroup
	prevGroup
	moveNextGroup
	movePrevGroup
	growGroup
	shrinkGroup
	maximizeGroup
	joinEditors
	resolveConflicts
	mergeUseCurrent // in the order of mergeAction
	mergeUseIncoming
	mergeUseBoth
	mergePrevious
	mergeNext
	mergeSave
	mergeResolve
	mergeUndo
	loadExtension
	installExtension
	finishInstall
	manageExtensions
	reloadExtensions
	cancelExtensions
	changePrograms
)

type modifiers uint8

const (
	ctrl modifiers = 1 << iota
	shift
	alt
)

type command struct {
	name, key string
	mod       modifiers
	id        commandID
}

const switchProjectLabel = "Switch Project"

// Entries without a key are palette-only. Existing shortcuts are routed
// through key so they retain the same dialog, focus and binary-file rules.
var commands = []command{
	{"New Tab", "N", ctrl, newTab},
	{"Split Editor Right", "\\", ctrl | alt, splitRight},
	{"Split Editor Down", "-", ctrl | alt, splitDown},
	{"Focus Next Editor Group", "PageDown", ctrl | alt, nextGroup},
	{"Focus Previous Editor Group", "PageUp", ctrl | alt, prevGroup},
	{"Move Tab to Next Editor Group", "PageDown", ctrl | alt | shift, moveNextGroup},
	{"Move Tab to Previous Editor Group", "PageUp", ctrl | alt | shift, movePrevGroup},
	{"Grow Editor Group", "]", ctrl | alt, growGroup},
	{"Shrink Editor Group", "[", ctrl | alt, shrinkGroup},
	{"Toggle Maximized Editor Group", "M", ctrl | alt, maximizeGroup},
	{"Join All Editor Groups", "", 0, joinEditors},
	{"New File", "", 0, newFile},
	{"New Folder", "", 0, newFolder},
	{"Recover Deleted File...", "", 0, recoverDeleted},
	{"Add Folder to Workspace...", "", 0, addWorkspaceRoot},
	{"Add SSH Folder to Workspace...", "", 0, addRemoteWorkspaceRoot},
	{"Open Workspace...", "", 0, openWorkspaceFile},
	{"Save Workspace As...", "", 0, exportWorkspaceFile},
	{"Open Folder in New Window", "", 0, sharedWindow},
	{"Set Up Remote Tools...", "", 0, setupRemoteTools},
	{"Workspace Git Graph", "", 0, workspaceGitGraph},
	{"New Window", "", 0, openNewWindow},
	{"Reopen Window", "", 0, reopenWindow},
	{"Restart Quack", "", 0, restartQuack},
	{switchProjectLabel, "", 0, switchProject},
	{"Quick Open", "P", ctrl, existingKey},
	{"Find in File", "F", ctrl, existingKey},
	{"Find in Project", "F", ctrl | shift, existingKey},
	{"Replace in Project", "H", ctrl | shift, replaceProject},
	{"Replace All in Selection", "R", ctrl | alt, replaceSelection},
	{"Find Hex Bytes", "F", ctrl | alt, findHex},
	{"Skip Occurrence", "D", ctrl | shift, skipMatch},
	{"Replace in File", "H", ctrl, existingKey},
	{"Go to Line, Column or Percentage", "G", ctrl, existingKey},
	{"Jump to Last Edit", "Backspace", ctrl | shift, lastEdit},
	{"Show Unsaved Tabs", "", 0, unsavedTabs},
	{"Open Git Changed File", "", 0, changedFiles},
	{"Toggle Git Changes in Tree", "G", ctrl | shift, toggleGitView},
	{"Toggle Current Line Blame", "", 0, toggleLineBlame},
	{"Toggle File Blame", "", 0, toggleFileBlame},
	{"Copy Original Git Lines", "", 0, copyOriginal},
	{"Go Back", "Left", alt, goBack},
	{"Go Forward", "Right", alt, goForward},
	{"Reopen Closed Tab", "T", ctrl | shift, reopenTab},
	{"Reveal Active File in Tree", "E", ctrl | shift, revealFile},
	{"Keep Preview Open", "Return", ctrl | shift, keepTab},
	{"Open Containing Folder", "", 0, openFolder},
	{"Copy Absolute Path", "", 0, copyPath},
	{"Open Copied Location", "", 0, openCopied},
	{"Insert Line Above", "", 0, insertAbove},
	{"Insert Line Below", "", 0, insertBelow},
	{"Add Cursor Above", "Up", ctrl | alt, addAbove},
	{"Add Cursor Below", "Down", ctrl | alt, addBelow},
	{"Paste One Line per Cursor", "", 0, pasteLines},
	{"Swap Selection Ends", "", 0, swapEnds},
	{"Copy File Location", "C", ctrl | shift, copyLocation},
	{"Jump to Matching Bracket", "\\", ctrl | shift, matchBracket},
	{"Copy", "C", ctrl, existingKey},
	{"Cut", "X", ctrl, existingKey},
	{"Undo", "Z", ctrl, existingKey},
	{"Redo", "Z", ctrl | shift, existingKey},
	{"Select All", "A", ctrl, existingKey},
	{"Toggle Full Screen", "F11", 0, toggleFullscreen},
	{"Toggle Zen Mode", "F11", shift, toggleZen},
	{"Fold", "[", ctrl | shift, foldBlock},
	{"Unfold", "]", ctrl | shift, unfoldBlock},
	{"Fold All", "", 0, foldAll},
	{"Unfold All", "", 0, unfoldAll},
	{"Fold 1", "", 0, foldLevel1},
	{"Fold 2", "", 0, foldLevel2},
	{"Fold 3", "", 0, foldLevel3},
	{"Fold 4", "", 0, foldLevel4},
	{"Fold 5", "", 0, foldLevel5},
	{"Fold 6", "", 0, foldLevel6},
	{"Fold by Level", "", 0, foldLevel},
	{"Toggle Word Wrap", "Z", alt, toggleWordWrap},
	{"Use Default Word Wrap", "", 0, defaultWordWrap},
	{"Toggle Line Comment", "/", ctrl, existingKey},
	{"Select Next Occurrence", "D", ctrl, existingKey},
	{"Paste and Indent", "V", ctrl, existingKey},
	{"Paste Without Reindenting", "V", ctrl | shift, existingKey},
	{"Trim Trailing Whitespace", "", 0, trimSpaces},
	{"Split Selection into Cursors", "L", ctrl | shift, splitSelection},
	{"Select Inside Brackets", "", 0, selectBrackets},
	{"Select Line", "L", ctrl, selectLines},
	{"Delete Line", "K", ctrl | shift, deleteLines},
	{"Join Lines", "J", ctrl, joinLines},
	{"Move Line Up", "Up", alt, moveUp},
	{"Move Line Down", "Down", alt, moveDown},
	{"Duplicate Line Down", "Down", alt | shift, duplicateDown},
	{"Duplicate Line Up", "Up", alt | shift, duplicateUp},
	{"Remove Last Cursor", "U", ctrl, removeCursor},
	{"Sort Lines Ascending", "", 0, sortAscending},
	{"Sort Lines Descending", "", 0, sortDescending},
	{"Convert to Uppercase", "", 0, uppercase},
	{"Convert to Lowercase", "", 0, lowercase},
	{"Find Next", "F3", 0, nextFind},
	{"Find Previous", "F3", shift, prevFind},
	{"Next Project Result", "F4", 0, nextResult},
	{"Previous Project Result", "F4", shift, prevResult},
	{"Next Matching File", "", 0, nextMatchingFile},
	{"Previous Matching File", "", 0, prevMatchingFile},
	{"Copy Matching Paths", "", 0, copyMatches},
	{"Toggle Current Git Change", "", 0, toggleChange},
	{"Next Changed File in Git", "F8", 0, nextChangedFile},
	{"Previous Changed File in Git", "F8", shift, prevChangedFile},
	{"Next Git Change", "F7", 0, nextChange},
	{"Previous Git Change", "F7", shift, prevChange},
	{"Save File", "S", ctrl, existingKey},
	{"Save All", "S", ctrl | shift, existingKey},
	{"Close Other Saved Tabs", "", 0, closeSaved},
	{"Close Tab", "W", ctrl, existingKey},
	{"Open Settings", ",", ctrl, existingKey},
	{"Keyboard Mode", "M", ctrl | shift, pickKeyboardMode},
	{"Select All Occurrences", "D", ctrl | alt, allMatches},
	{"Expand Selection", "Right", alt | shift, growSelection},
	{"Shrink Selection", "Left", alt | shift, shrinkSelection},
	{"Undo Cursor Movement", "U", ctrl | shift, undoMovement},
	{"Move to Previous Subword", "Left", ctrl | alt, subLeft},
	{"Move to Next Subword", "Right", ctrl | alt, subRight},
	{"Select to Previous Subword", "Left", ctrl | alt | shift, subSelectLeft},
	{"Select to Next Subword", "Right", ctrl | alt | shift, subSelectRight},
	{"Convert Indentation to Tabs", "", 0, toTabs},
	{"Convert Indentation to Spaces", "", 0, toSpaces},
	{"Change File Encoding", "", 0, pickEncoding},
	{"Change Language", "", 0, pickLanguage},
	{"Recent Commands", "", 0, recentCommands},
	{"Switch to Last Used Tab", "Q", alt, toggleLastTab},
	{"Pin or Unpin Tab", "", 0, pinTab},
	{"Search Jump History", "", 0, jumpHistory},
	{"Switch Between Source and Test", "", 0, switchTest},
	{"Complete Nearby Word", "Space", ctrl, completeWord},
	{"Request Inline Hint", "Space", ctrl | alt, triggerHints},
	{"Accept Completion and Request Next", "Return", ctrl, acceptCompletion},
	{"Accept Next Word of Completion", "\\", ctrl, acceptCompletionWord},
	{"Copy Selection to New File", "", 0, copyToFile},
	{"Move Selection to New File", "", 0, moveToFile},
	{"Toggle Match Case", "", 0, matchCase},
	{"Toggle Whole Word", "", 0, wholeWord},
	{"Show Effective File Settings", "", 0, showProjectSettings},
	{"Reload Project Settings", "", 0, reloadProjectSettings},
	{"Filter Project Search Files", "", 0, searchGlobs},
	{"Toggle Regular Expressions in Project Search", "", 0, regularExpression},
	{"Filter Lines Containing", "", 0, filterIn},
	{"Filter Lines Excluding", "", 0, filterOut},
	{"Go to Symbol", "", 0, goSymbol},
	{"Show Problems Panel", "", 0, showProblemsPanel},
	{"Show Output Panel", "", 0, showOutputPanel},
	{"Run Task", "B", ctrl | shift, runTask},
	{"Run Last Task", "F5", ctrl, runLastTask},
	{"Stop Task", "", 0, cancelTask},
	{"Toggle Terminal", "`", ctrl, toggleTerminal},
	{"New Terminal", "", 0, newTerm},
	{"New Local Terminal", "", 0, localTerm},
	{"Split Terminal", "", 0, splitTerm},
	{"Next Terminal", "", 0, nextTerm},
	{"Previous Terminal", "", 0, prevTerm},
	{"Copy Terminal Selection", "", 0, copyTerm},
	{"Paste into Terminal", "", 0, pasteTerm},
	{"Close Terminal", "", 0, closeTerm},
	{"Toggle Problems Panel", "", 0, toggleProblems},
	{"Toggle Output Panel", "", 0, toggleOutput},
	{"Insert Snippet", "", 0, insertSnippet},
	{"Start Recording Macro", "", 0, recordMacro},
	{"Stop Recording Macro", "", 0, stopMacro},
	{"Replay Macro", "", 0, playMacro},
	{"Save Macro", "", 0, saveMacro},
	{"Run Saved Macro", "", 0, pickMacro},
	{"Compare with Last Save", "", 0, compareSave},
	{"Compare with File", "", 0, compareFile},
	{"Compare with Tab", "", 0, compareTab},
	{"Close Comparison", "", 0, closeCompare},
	{"Refresh Comparison", "", 0, refreshCompare},
	{"Restore from Last Commit", "", 0, restoreHead},
	{"Restore from Staged", "", 0, restoreIndex},
}

var gitCommands = []command{
	{name: "Git: Checkout Branch", id: checkoutBranch},
	{name: "Git: Toggle Branch Panel", id: toggleGraph},
	{name: "Git: Search History", id: searchCommits},
	{name: "Git: Merge Branch", id: mergeOther},
	{name: "Git: Rebase onto Branch", id: rebaseOnto},
	{name: "Git: Interactive Rebase", id: rebaseEdit},
	{name: "Git: Amend Last Commit", id: amendCommit},
	{name: "Git: Undo Last Commit", id: undoLastCommit},
	{name: "Git: Stash Changes", id: stashWork},
	{name: "Git: Stashes", id: listStashes},
}

// Only the three version choices have independent shortcut settings.
// The remaining actions use keys shared with the editor.
var mergeCommands = [...]command{
	{"Merge: Use Current Version", "1", alt, mergeUseCurrent},
	{"Merge: Use Incoming Version", "2", alt, mergeUseIncoming},
	{"Merge: Use Both Versions", "3", alt, mergeUseBoth},
	{"Merge: Undo", "Z", ctrl, mergeUndo},
	{"Merge: Next Conflict", "F7", 0, mergeNext},
	{"Merge: Previous Conflict", "F7", shift, mergePrevious},
	{"Merge: Save Result", "S", ctrl, mergeSave},
	{"Merge: Mark Resolved", "Return", ctrl, mergeResolve},
}

var resolveCommand = command{name: "Git: Resolve Conflicts", id: resolveConflicts}
var refreshCommand = command{"Refresh Files", "R", ctrl, existingKey}

func appendLSPCommands(list []command) []command {
	list = append(list, refactorCommands[:]...)
	for _, action := range symbolActions {
		c := action.command
		c.name = "LSP: " + c.name
		list = append(list, c)
	}
	return list
}

// These groups are contiguous in the command ID table above.
func (id commandID) isLSP() bool      { return id >= lspDefinition && id <= lspSymbols }
func (id commandID) isTask() bool     { return id >= runTask && id <= cancelTask }
func (id commandID) isTerminal() bool { return id >= toggleTerminal && id <= closeTerm }
func (id commandID) isGroup() bool    { return id >= splitRight && id <= joinEditors }
