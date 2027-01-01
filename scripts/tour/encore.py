"""Encore picture and sound cues. Seconds, then Quack logical pixels."""

from bisect import bisect_right

from timeline import FPS

END = 136
shots, drags, keys, clicks, chapters, captions, lenses = [], [], [], [], [], [], []


def scene(t, name, text, zoom=1, x=768, y=408):
    chapters.append((t, name))
    subtitle(t, text)
    focus(t, zoom, x, y)


def subtitle(t, text):
    captions.append((t, text))


def focus(t, zoom, x, y):
    lenses.append((t, (zoom, x, y)))


def current(track, t):
    return track[max(0, bisect_right(track, t, key=lambda row: row[0]) - 1)]


def cut(t, shot, *pos, key=None):
    shots.append((t, shot))
    if pos:
        clicks.append((t, *pos, "click") if len(pos) == 2 else (t, *pos))
    if key:
        keys.append((t, key))


def typein(t, prefix, word, interval=0.1):
    for i, char in enumerate(word):
        cut(t + i * interval, prefix + str(i + 1), key=char)


def drag(t, name, n, x, y, u, v):
    end = t + n / FPS
    drags.append((t, end, name, n, x, y, u, v))
    cut(t, name + "0", x, y, "press")
    cut(end, name + "End")


scene(4, "Tabs", "Double-click to keep a file open", 1.45, 490, 250)
cut(0, "read")
for i, (frame, y) in enumerate([("dusk", 140), ("light", 194), ("pond", 221), ("duck", 86)]):
    cut(5.25 + 0.46 * i, frame, 65, y, "double")
subtitle(7, "Drag a tab to move it to the front")
drag(7.7, "tabs", 84, 866, 22, 345, 22)

scene(10, "Minimap", "Grab the minimap to skim 323 lines")
cut(10, "map")
drag(11.45, "glide", 240, 1475, 74, 1475, 572)
cut(15.6, "mapStop")

scene(16, "Split editors", "Pull a tab to the right edge")
cut(16, "duet")
drag(17.5, "tear", 96, 287, 21, 1460, 368)
subtitle(19.25, "Keep both files in view")
focus(19.25, 1.22, 817, 330)

scene(21, "Terminal", "Ctrl + Backtick opens a shell below your code")
cut(22.45, "localPrompt", key="grave")
focus(23, 1.7, 516, 604)
typein(23.15, "localEcho", "echo Quack", 0.115)
cut(24.5, "localOutput", key="Enter")
subtitle(25.28, "Split the terminal to run two shells")
focus(25.28, 1, 768, 408)
cut(26.1, "localSplit", 1516, 640)

scene(27, "Quick Open", "Fold the code and jump straight to a file", 1.35, 550, 230)
cut(27, "findFoldQ")
cut(28.27, "foldQ", key="Enter")
cut(29, "iconSearch", key="P")
subtitle(29, "Open a binary file and inspect the bytes")
cut(29.78, "hexQ", key="Enter")
focus(29.78, 1.58, 1120, 302)
subtitle(31.15, "Search across the project")
focus(31.15, 1.45, 405, 240)
typein(31.15, "searchQ", "Duck", 0.15)
cut(31.83, "resultsQ")
subtitle(32.7, "Preview a replacement in one file")
focus(32.7, 1.52, 1100, 580)
cut(32.7, "replaceQ", key="H")

scene(34.5, "Multiple cursors", "Ctrl + D selects the next match", 1.66, 668, 448)
cut(34.5, "tabsEnd")
cut(35.85, "select", 718, 477, "double")
cut(36.5, "pair", key="D")
subtitle(37, "Change both tempos in one go")
typein(37.25, "tempo", "108", 0.22)
cut(38.65, "undo", key="Z")

scene(39.5, "Language servers", "Hover for documentation and type information", 1.46, 752, 555)
cut(39.5, "humHover")
cut(40.9, "humInfo", 486, 555, "hover")
subtitle(42.65, "Catch mistakes while you type")
cut(42.65, "errors", key="g")
cut(43.2, "errorHover", 693, 555, "hover")
focus(44.6, 1.46, 766, 622)
cut(44.6, "panel", 1126, 802)
subtitle(44.6, "Jump from Problems to the line that needs a fix")
cut(45.75, "jump1", 493, 668)
focus(45.75, 1.6, 739, 290)
cut(46.1, "sel1")
typein(46.25, "fixA", "Song", 0.12)
cut(47, "one")
cut(47.6, "sel2", key="D")
typein(47.8, "fixB", "Hum", 0.13)
cut(48.5, "zero")

scene(49, "Git history", "Follow branches through the commit graph", 1.7, 375, 242)
cut(49, "graph")
cut(50.35, "optionsGit", key="P")
focus(50.35, 1.36, 765, 353)
subtitle(50.35, "Fetch, pull, push or stash your changes")
cut(52.15, "gold", 237, 241)
focus(52.15, 1.36, 523, 294)
subtitle(52.15, "Inspect a commit in a side-by-side diff")
cut(52.75, "split", 67, 182)
focus(52.75, 1, 768, 408)
cut(54, "changesQ", key="G")
subtitle(54, "Stage a change and write the commit message")
cut(55, "stageQ", 178, 86)
focus(55.45, 1.62, 430, 611)
cut(56, "messageQ")
keys.extend((55.55 + i * 0.055, ch) for i, ch in enumerate("Give Pip a new name"))

scene(57.5, "Merge conflicts", "Compare both branches with the result below")
cut(57.5, "conflict")
cut(59.3, "bothReady", 1299, 390, "hover")
cut(60, "both", 1299, 390)
subtitle(60, "Keep the lanterns and the fireflies")
focus(60.4, 1.52, 615, 490)
focus(62, 1, 768, 408)
cut(62.65, "resolved", 1461, 390)
cut(63.2, "next", 89, 112)
subtitle(62, "Mark it resolved and finish the merge")
cut(63.8, "merged")
cut(64.3, "rebaseEditor", key="Enter")
subtitle(64.3, "Reorder commits with interactive rebase")
focus(64.3, 1.68, 452, 200)

scene(66, "Workspaces", "Keep local and SSH folders in one window", 1.72, 427, 210)
cut(66, "rootsQ")
cut(67.7, "remoteQ", 83, 114, "right")
subtitle(69, "Connect over SSH and keep drafts locally")
cut(69.7, "remoteQ", 171, 137, "hover")

cut(71, "duoQ")
focus(71, 1, 768, 408)
subtitle(71, "Switch repositories from the status bar")
cut(71.64, "repoPick", 52, 800)
focus(72, 1.56, 765, 240)
cut(73.15, "repoChanges", key="G")
focus(73.15, 1.25, 768, 365)
subtitle(73.15, "Review changes across repositories")

scene(75, "Project tasks", "Set per-project rules and commands in settings.json", 1.64, 768, 244)
cut(75, "projectJson")
cut(77.4, "taskListQ", key="B")
subtitle(77.4, "Ctrl + Shift + B lists tasks for this folder")
cut(78.7, "taskAllowQ", key="Enter")
cut(79.85, "gitPrefs")
focus(79.85, 1.38, 767, 385)
subtitle(79.85, "Choose local initials and restrict unfamiliar projects")

scene(82, "Code navigation", "Jump to a symbol in a file or across the project", 1.52, 767, 234)
cut(82, "goSymbol")
cut(83.4, "outlineQ", key="Enter")
focus(83.4, 1.58, 421, 210)
cut(84.85, "codePrefs", 325, 330)
focus(84.85, 1.4, 768, 352)
subtitle(84.85, "Set up semantic colors, hints and diagnostics")

scene(87, "Themes", "Choose a theme in Preferences", 1.4, 768, 356)
cut(87, "newPrefQ")
for i, x in enumerate([793, 987, 1177, 618, 991]):
    cut(88.5 + i * 1.05, "theme" + str(i + 1), x, 458 if i == 4 else 380)
subtitle(91.4, "Try Daylight, switch back and recolor the duck")
cut(94, "editQ", 325, 285)
subtitle(94, "Tune word wrap, the minimap and scrolling")

scene(96, "Shortcuts", "Switch between Regular, Vim and Emacs", 1.55, 822, 241)
cut(96, "bindingsQ")
for i, x in enumerate([1041, 1128, 919]):
    cut(97.4 + i * 0.86, "mode" + str(i + 1), x, 144)
subtitle(99.6, "Customize shortcuts or choose a preset")
cut(101, "getMacro", key="P")
focus(101, 1.64, 767, 231)
subtitle(101, "Record a macro or insert a snippet")
cut(102.5, "snippetList", key="Enter")

scene(104, "Extensions", "Install tools from the directory or Git", 1.38, 767, 340)
cut(104, "market")
cut(105.6, "reviewInstall", 1091, 374)
cut(106.6, "installed", 605, 202)
subtitle(107.4, "Format on save and complete code as you type")
cut(107.4, "format-draft-2x")
cut(109, "quackie-completion")

scene(110.5, "WebViews", "Dock an interactive extension beside your code")
cut(110.5, "codex-quack-api7-docked-draft")
subtitle(113.25, "Review pull requests and checks inside Quack")
cut(113.25, "pull-request-checks-2x")
cut(115.25, "tutorial")
subtitle(115.25, "Build your own extension in TypeScript")

scene(117, "Tests", "Find a test command in the palette", 1.6, 768, 230)
cut(117, "testFile")
cut(118.3, "palette", key="P")
typein(118.55, "find", "run test")
cut(119.7, "allow", 626, 173)
subtitle(119.7, "Review project permissions before running code")
cut(120.7, "running", 600, 201)
focus(120.7, 1.68, 437, 230)
cut(121.5, "passed")
subtitle(121.5, "Pip sings twice. Test passed!")

scene(123, "Timeline", "Compare local saves and Git revisions", 1.5, 468, 237)
cut(123, "timelineMenuQ")
cut(124.3, "timeQ", 146, 254)
cut(125.35, "oldQ", 82, 130)
focus(125.35, 1.17, 743, 324)
scene(126.7, "Draft recovery", "Reopen the window with unsaved edits intact")
cut(126.7, "reopenQ")
cut(128.2, "resumedQ", key="Enter")


def accents(trigger):
    for i, (t, _) in enumerate(chapters):
        trigger("swish", t - 0.2, 0.068)
        trigger("drop-" + str(i % 4), t + 0.14, 0.16)
        trigger("drop-" + str((i + 1) % 4), t + 1.05, 0.079)
    for t in [0.76, 1.42, 130.66]:
        trigger("splash", t, 0.176)
    for t in [19.1, 48.5, 63.8, 121.5, 132]:
        trigger("chime", t, 0.16)
    for t, phrase in [
        (0.02, "01"),
        (2.24, "pq"),
        (9.23, "10"),
        (15.47, "q"),
        (19.72, "02"),
        (24.59, "pq"),
        (28.3, "1"),
        (33.84, "p"),
        (37.8, "21"),
        (41.47, "11"),
        (43.8, "q"),
        (48.5, "3"),
        (52.79, "12"),
        (56.75, "1"),
        (60.2, "02"),
        (63.8, "q"),
        (69.7, "21"),
        (72.5, "1"),
        (76.8, "01"),
        (79.0, "p"),
        (83.7, "12"),
        (89.5, "12"),
        (92.7, "pq"),
        (98.31, "1"),
        (102.8, "02"),
        (106.8, "q"),
        (112.12, "012"),
        (115.7, "1"),
        (121.68, "11"),
        (125.3, "01"),
        (128.42, "03"),
        (130.1, "01"),
        (131.36, "p"),
        (133.07, "120"),
        (134.64, "pq"),
    ]:
        for i, ch in enumerate(phrase):
            name = {"q": "quack", "p": "peep"}.get(ch, "hum-" + ch)
            trigger(name, t + i * 0.361, 0.196 if ch.isdigit() else 0.16, -0.18 + 0.19 * i)
