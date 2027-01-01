package main

import "math"

// Colors shared by the editor, sidebar and settings preview.
type palette struct {
	name                                                    string
	bg, pane, top, border, hover, active, lineBG, selection ink
	fg, dim, muted, blue, teal, purple, green, gold, red    ink
	function, match, thumb, searchHit                       ink
	gitNew, gitChanged                                      ink
	incoming                                                ink // beside gitNew in a merge
}

var themes = [...]palette{
	{
		name: appName,
		bg:   0x17191f, pane: 0x121419, top: 0x101217, border: 0x282c35,
		hover: 0x202530, active: 0x263345, lineBG: 0x1e222b, selection: 0x344c6d,
		fg: 0xdadfe9, dim: 0x909aaf, muted: 0x737f96, blue: 0x85bcfa,
		teal: 0x72d6cf, purple: 0xc6a0fa, green: 0xaddb9a, gold: 0xf5c580, red: 0xff8795,
		function: 0x85bcfa, match: 0x684d29, thumb: 0x414855, searchHit: 0xf5c580,
		gitNew: 0x94d6a5, gitChanged: 0xf5c580, incoming: 0x85bcfa,
	},
	{
		name: "Monokai",
		bg:   0x272822, pane: 0x20211c, top: 0x191a16, border: 0x414237,
		hover: 0x33342c, active: 0x414537, lineBG: 0x32332b, selection: 0x514f41,
		fg: 0xf8f8f2, dim: 0xb5b6a7, muted: 0x92937f, blue: 0xa6e22e,
		teal: 0x66d9ef, purple: 0xf92672, green: 0xe6db74, gold: 0xae81ff, red: 0xff6188,
		function: 0xa6e22e, match: 0x604c26, thumb: 0x56574c, searchHit: 0xd6acff,
		gitNew: 0x90d98a, gitChanged: 0xe6db74, incoming: 0x66d9ef,
	},
	{
		name: "Nord",
		bg:   0x2e3440, pane: 0x272d38, top: 0x222732, border: 0x434c5e,
		hover: 0x363e4e, active: 0x404d62, lineBG: 0x373f4e, selection: 0x485a73,
		fg: 0xeceff4, dim: 0xb0bccf, muted: 0x8899b3, blue: 0x88c0d0,
		teal: 0x8fbcbb, purple: 0x81a1c1, green: 0xa3be8c, gold: 0xb48ead, red: 0xe68c96,
		function: 0x88c0d0, match: 0x735635, thumb: 0x60718b, searchHit: 0xffd391,
		gitNew: 0xa3be8c, gitChanged: 0xebcb8b, incoming: 0x88c0d0,
	},
	{
		name: "Daylight",
		bg:   0xfafaf8, pane: 0xf0f1f3, top: 0xe9ebee, border: 0xd6d9df,
		hover: 0xe3e7ed, active: 0xd6e4f8, lineBG: 0xeef2f7, selection: 0xc2dcff,
		fg: 0x222835, dim: 0x515e71, muted: 0x697789, blue: 0x185bc4,
		teal: 0x007578, purple: 0x8946b4, green: 0x397124, gold: 0xac5100, red: 0xc12a46,
		function: 0x185bc4, match: 0xffdf96, thumb: 0xadb7c5, searchHit: 0x954100,
		gitNew: 0x26703e, gitChanged: 0x995400, incoming: 0x185bc4,
	},
}

func themeFor(name string) *palette {
	for i := range themes {
		if themes[i].name == name {
			return &themes[i]
		}
	}
	return &themes[0]
}

// Readable on the fill of an active filter in every theme.
func (p *palette) filterText() ink { return p.blue.mix(p.fg, 80) }

// The next hit in Find, between a selected match and an ordinary one.
func (p *palette) previewFill() ink { return p.active.mix(p.blue, 40) }

// WCAG contrast ratio.
func contrast(a, b ink) float64 {
	light := func(c ink) (sum float64) {
		for i, weight := range [...]float64{0.2126, 0.7152, 0.0722} {
			v := float64(c>>(16-8*i)&255) / 255
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			sum += v * weight
		}
		return
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}
