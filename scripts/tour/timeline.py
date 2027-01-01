"""Lily Hop, 120 BPM. Times in seconds, positions in Quack logical pixels."""

from bisect import bisect_right
from math import cos, hypot, inf, pi, sin

FPS = 60
END = 120
shots = []
clicks = []
keys = []
drags = []
headings = []
camera = []


def cut(t, frame, x=None, y=None, kind="click"):
    shots.append((t, frame))
    if x is not None:
        clicks.append((t, x, y, kind))


def typein(t, name, word, interval=0.125):
    for i, char in enumerate(word):
        at = t + i * interval
        cut(at, name + str(i + 1))
        keys.append((at, char))


def drag(t, name, frames, x, y, endx, endy):
    end = t + frames / FPS
    drags.append((t, end, name, frames, x, y, endx, endy))
    cut(t, name + "0", x, y, "press")
    cut(end, name + "End")


def screen(t, shots=shots, drags=drags):
    for start, end, name, n, *_ in drags:
        if start <= t < end:
            return name + str(round(n * (t - start) / (end - start)))
    return shots[max(0, bisect_right(shots, (t, chr(65535))) - 1)][1]


def ease(t, a, b):
    v = max(0, min(1, (t - a) / (b - a)))
    return v * v * (3 - 2 * v)


def cursor(t, clicks=clicks, drags=drags):
    for start, end, name, n, x, y, u, v in drags:
        if start <= t < end + 0.26:
            f = 0.5 - 0.5 * cos(pi * min(1, (t - start) / (end - start)))
            return (
                x + (u - x) * f,
                y + (v - y) * f,
                1 - ease(t, end + 0.09, end + 0.26),
                t - start,
                t < end,
            )
    i = bisect_right(clicks, (t, inf))
    prev = clicks[i - 1] if i else None
    if i < len(clicks):
        at, x, y, kind = clicks[i]
        if prev and prev[3] != "press" and at - prev[0] <= 1.55:
            last, X, Y, _ = prev
            u = ease(t, max(last + 0.12, at - 0.75), at - 0.02)
            bend = sin(u * pi) * min(56, min(y, Y) * 0.55, 0.17 * hypot(x - X, y - Y))
            return (
                X + (x - X) * u + 0.34 * bend,
                Y + (y - Y) * u - bend,
                1,
                t - last if prev[3] != "hover" else -1,
                False,
            )
        if at - t < 0.65:
            u = ease(t, at - 0.65, at - 0.025)
            return (
                x + (190 if x < 768 else -193) * (1 - u),
                y + (124 if y < 408 else -135) * (1 - u) - 31 * sin(u * pi),
                ease(t, at - 0.65, at - 0.45),
                -1,
                False,
            )
    if prev:
        at, x, y, kind = prev
        duration = 1.28 if kind == "hover" else 0.51
        if t - at < duration:
            return (
                x,
                y,
                1 - ease(t, at + duration - 0.19, at + duration),
                t - at if kind != "hover" else -1,
                False,
            )


def view(t):
    i = bisect_right(camera, (t, inf)) - 1
    if i < 0:
        return camera[0][1:]
    if i + 1 == len(camera):
        return camera[-1][1:]
    start, *a = camera[i]
    end, *b = camera[i + 1]
    u = ease(t, start, end)
    return [x + (y - x) * u for x, y in zip(a, b)]


headings += [
    (3.9, "Open a few files", ""),
    (7.5, "Slide a tab into place", ""),
    (10, "Change both tempos at once", "Ctrl D"),
    (13.45, "Back to the beat", "Ctrl Z"),
    (15, "Skim 323 lines", "Minimap"),
]
cut(0, "read")
for i, (frame, y) in enumerate(
    [("read", 59), ("dusk", 140), ("light", 194), ("pond", 221), ("duck", 86)]
):
    cut(4.5 + 0.625 * i, frame, 65, y, "double")
drag(8.25, "tabs", 84, 866, 22, 345, 22)
cut(10.75, "select", 718, 477, "double")
cut(11.5, "pair")
keys.extend([(11.47, "D"), (13.5, "Z")])
typein(12, "tempo", "108", 0.211)
cut(13.5, "undo")
cut(15, "map", 858, 20)
drag(16, "glide", 240, 1475, 74, 1475, 572)
cut(20.3, "mapStop")
camera += [
    (3.2, 1.18, 657, 332),
    (4.5, 1.5, 468, 216),
    (6, 1.42, 488, 243),
    (7, 1.28, 599, 251),
    (8.2, 1.56, 674, 212),
    (9.72, 1.56, 467, 215),
    (10.84, 1.82, 675, 440),
    (11.58, 1.9, 682, 453),
    (13, 1.96, 672, 470),
    (13.58, 1.78, 682, 421),
    (14.9, 1.38, 817, 217),
    (15.92, 1.48, 1120, 228),
    (17.35, 1, 768, 408),
    (19.9, 1, 768, 408),
]

# Review the large change, then go back to merge a different branch.
headings += [
    (20.9, "Seven branches on one pond", "Git history"),
    (24.5, "Who caught the golden hour?", ""),
    (26.25, "Inspect a commit", ""),
    (28.5, "Compare side by side", "Split"),
    (30.65, "Scroll both versions together", "Minimaps"),
    (35.7, "Bring in the fireflies", "Merge"),
]
cut(21.3, "log", 40, 800)
cut(22.5, "graph", 229, 425)
cut(24.8, "graph", 237, 241, "hover")
cut(25.28, "goldHover")
cut(26.25, "gold", 237, 241)
cut(28.5, "split", 67, 182)
drag(31, "twin", 240, 1504, 142, 1504, 546)
cut(35.32, "twinStop")
cut(35.86, "exitDiff")
keys.append((35.86, "Esc"))
cut(36.56, "graphWide")
camera += [
    (21.23, 1.58, 372, 650),
    (22.35, 1.56, 370, 556),
    (23.4, 1.32, 444, 311),
    (24.4, 1.37, 435, 305),
    (25.24, 1.54, 503, 192),
    (26.36, 1.48, 517, 231),
    (27.3, 1.36, 657, 257),
    (28.42, 1.38, 516, 245),
    (29.25, 1.06, 783, 367),
    (30.1, 1.09, 826, 355),
    (30.97, 1.49, 1113, 232),
    (32.28, 1, 768, 408),
    (35.31, 1, 768, 408),
    (36.55, 1.54, 419, 390),
    (37.45, 1.59, 425, 238),
]
cut(37.78, "context", 221, 103, "right")
cut(38.56, "menu", 344, 169, "hover")
cut(39.1, "askMerge", 344, 169)
cut(40.13, "mergeReady", 605, 197, "hover")
cut(40.77, "collision", 605, 197)
cut(42.15, "duskReady")
cut(42.96, "conflict", 66, 78)
cut(45.65, "bothReady", 1299, 390, "hover")
cut(46.43, "both", 1299, 390)
cut(49.36, "mark", 1461, 390, "hover")
cut(49.98, "resolved", 1461, 390)
cut(50.96, "continue", 89, 112, "hover")
cut(51.75, "next", 89, 112)
cut(52.95, "post")
keys.append((52.95, "Esc"))
drag(53.42, "corner", 105, 246, 413, 532, 248)
cut(55.62, "merged", 345, 290, "hover")
headings += [
    (40.75, "One conflict at dusk", "dusk.go"),
    (43.15, "Lanterns or fireflies?", ""),
    (46.32, "Let’s keep both.", ""),
    (49.3, "Ready to merge", ""),
    (52.92, "Together on main", ""),
]
camera += [
    (38.43, 1.77, 402, 184),
    (39.84, 1.69, 748, 217),
    (40.68, 1.72, 741, 212),
    (41.53, 1.65, 392, 214),
    (42.79, 1.61, 375, 213),
    (43.86, 1.04, 789, 389),
    (44.86, 1.05, 791, 343),
    (45.99, 1.32, 990, 388),
    (46.54, 1.32, 990, 388),
    (47.57, 1.76, 574, 455),
    (48.15, 1.78, 555, 451),
    (49.47, 1.36, 1030, 402),
    (49.99, 1.32, 1010, 394),
    (51, 1.58, 384, 215),
    (51.79, 1.62, 405, 215),
    (52.62, 1, 768, 408),
    (53.4, 1.23, 528, 414),
    (55.25, 1.28, 559, 336),
    (55.96, 1.46, 514, 317),
    (56.83, 1.49, 509, 323),
]

# The singer in the opening is the subject of the language server demo.
headings += [
    (57.35, "What does a duck sound like?", ""),
    (60.56, "A happy duck always sings twice.", "LSP"),
    (65.12, "Two wrong notes", ""),
    (68.04, "Follow the errors", "Problems"),
    (71.15, "A song for Pip", ""),
    (74.15, "And a hum for Lulu", ""),
    (76.03, "Back in tune", ""),
]
cut(57.5, "humHover", 301, 20)
cut(58.44, "humHover", 440, 477, "hover")
cut(58.78, "duckInfo")
cut(60.24, "humHover", 486, 555, "hover")
cut(60.58, "humInfo")
cut(62.67, "songSel", 782, 477, "double")
cut(63.33, "firstError")
cut(64.16, "humSel", 681, 555, "double")
cut(64.84, "errors")
for start, word in [(62.89, "Tune"), (64.45, "Hug")]:
    keys.extend((start + 0.118 * i, ch) for i, ch in enumerate(word))
cut(65.48, "errors", 693, 555, "hover")
cut(65.8, "errorHover")
cut(67, "away", 716, 20)
cut(68.04, "panel", 1126, 802)
cut(69.95, "jump1", 493, 668)
cut(70.91, "sel1")
typein(71.14, "fixA", "Song", 0.15)
cut(72, "one")
cut(73.37, "jump2", 501, 667)
cut(74.12, "sel2")
typein(74.56, "fixB", "Hum", 0.16)
cut(75.64, "zero")
keys.append((76.43, "S"))
cut(77, "quack", 716, 20)
camera += [
    (57.54, 1.35, 558, 286),
    (58.58, 1.58, 598, 479),
    (59.69, 1.72, 645, 544),
    (60.69, 1.49, 745, 573),
    (62, 1.52, 748, 573),
    (63.32, 1.49, 767, 440),
    (64.86, 1.5, 788, 437),
    (65.87, 1.67, 821, 510),
    (66.18, 1.67, 821, 510),
    (67.02, 1.24, 736, 285),
    (68.01, 1.34, 966, 553),
    (69.07, 1.65, 661, 615),
    (69.96, 1.59, 656, 620),
    (70.81, 1.55, 775, 278),
    (71.9, 1.6, 777, 274),
    (73.14, 1.42, 665, 565),
    (73.41, 1.39, 665, 542),
    (74.3, 1.72, 723, 308),
    (75.47, 1.73, 719, 274),
    (76.13, 1.73, 715, 235),
    (77, 1.18, 737, 281),
    (77.76, 1.15, 704, 301),
    (78.54, 1.23, 923, 280),
]

# Hold the code steady and send a ripple from the selected color.
headings += [
    (78.38, "Fireflies after dark", ""),
    (81.35, "Monokai", ""),
    (83.5, "Nord", ""),
    (85.5, "Daylight", ""),
    (87.5, "Quack", ""),
    (89.45, "One more thing for the pond", "Extensions"),
]
cut(78.55, "appearance", 1395, 22)
cut(79.73, "monokaiHover", 660, 151, "hover")
cut(80.16, "mossPrefs", 660, 151)
cut(81.35, "moss")
keys.append((81.35, "Esc"))
cut(83.5, "ice")
cut(85.5, "sun")
cut(87.5, "night")
cut(89.45, "appearance", 1395, 22)
cut(90.51, "market", 900, 19)
cut(91.87, "install", 1091, 374, "hover")
cut(92.36, "reviewInstall", 1091, 374)
cut(93.57, "installGo", 605, 202, "hover")
cut(94.14, "installed", 605, 202)
camera += [
    (79.62, 1.56, 765, 213),
    (80.69, 1.58, 769, 217),
    (81.42, 1.17, 681, 313),
    (82.8, 1.28, 657, 316),
    (88.53, 1.28, 657, 316),
    (89.46, 1.18, 898, 316),
    (90.53, 1.33, 796, 290),
    (91.69, 1.46, 787, 347),
    (92.3, 1.49, 792, 346),
    (93.12, 1.54, 766, 262),
    (94.1, 1.56, 768, 267),
    (95.14, 1.35, 756, 304),
]
headings += [
    (92.28, "Give Pip a sound check", "Go Tests"),
    (96.71, "Does the duck sing twice?", "Ctrl Shift P"),
    (101.98, "It does.", ""),
    (104.08, "Make it your own", "quackeditor.com"),
    (108.29, "Write an extension in TypeScript", "Developer docs"),
]
cut(95.43, "night", 120, 20)
cut(96.03, "testFile", 79, 113, "double")
cut(96.78, "palette")
keys.append((96.78, "P"))
typein(97.06, "find", "run test", 0.102)
cut(98.21, "runFile", 626, 173, "hover")
cut(98.8, "allow", 626, 173)
cut(99.98, "allowGo", 600, 201, "hover")
cut(100.46, "running", 600, 201)
cut(101.73, "passed")
cut(104.08, "home")
cut(106.46, "directory", 1215, 53)
cut(108.36, "docs", 948, 164)
cut(111.48, "tutorial", 564, 488)
camera += [
    (95.42, 1.15, 645, 332),
    (96.28, 1.33, 482, 235),
    (96.81, 1.45, 754, 227),
    (98.34, 1.68, 761, 238),
    (99.5, 1.53, 760, 265),
    (100.48, 1.41, 742, 291),
    (101.4, 1.38, 467, 244),
    (102.37, 1.6, 426, 191),
    (103.42, 1.53, 472, 208),
    (104.08, 1.01, 768, 408),
    (105.05, 1.06, 783, 359),
    (106.38, 1.22, 911, 307),
    (107.37, 1.26, 792, 283),
    (108.35, 1.18, 775, 333),
    (109.71, 1.25, 764, 313),
    (111.25, 1.32, 765, 361),
    (112.29, 1.2, 724, 328),
    (113.85, 1.04, 759, 389),
]
