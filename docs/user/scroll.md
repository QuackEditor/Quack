# Control scrolling

Adjust the scroll speed and move around wide files.

## Navigate a page

The editor, file tree and search results scroll in pixels. Quack follows one axis at a time. Clear turns switch axes immediately. For small or mixed movements, a second sample confirms the turn and both samples count. A 120 ms pause starts a fresh gesture. Shift+wheel switches immediately to horizontal scrolling in the editor.

Page Up and Page Down move one page from the caret with a one-row overlap, even if you’ve scrolled the caret out of view. If the new position is already visible, the view stays still. Hold Shift to extend the selection. Each press counts, even while the view is moving.

When the caret moves out of view, the editor scrolls smoothly to bring it back. This works horizontally, vertically and in both directions together. Click the scrollbar track or the minimap to scroll to a position, or drag the handle to follow the pointer.

All these actions use **Scroll response**. Set it to **1.00** or set **Scroll speed** to **0.00** for immediate movement.

Click a scrollbar arrow to scroll smoothly by one row. Hold it for 400 ms to keep scrolling, then release the button or move off the arrow to stop.

## Sideways scrolling and trackpads

Quack uses XInput2 on X11 and the Windows Precision Touchpad APIs where available. On older Windows systems it uses Direct Manipulation. Some touchpad drivers send only wheel steps. If scrolling jumps, [check which input Windows sends](https://github.com/QuackEditor/Quack/blob/main/docs/gui-testing.md#windows-touchpad).

Horizontal scrolling uses the widest line in the document, even when that line is offscreen. For large files, Quack indexes the first 256 KiB immediately and the rest in the background. The horizontal range updates when indexing finishes and as you edit, undo or redo.

## Resize the sidebar

Drag the divider to resize the sidebar. It keeps its share of the window when the window changes size. Double-click it to expand the sidebar as far as the editor allows. Double-click it again at full width to restore the default width. A blue dot marks an unsaved tab.

## Tune the response

**Scroll speed** sets the distance. At the default **1.00**, a wheel step at normal speed moves 64 logical pixels. Try **0.50** for half the distance or **2.00** for twice as far. Set it to **0.00** for one immediate line per wheel step. Native pixel gestures still follow your fingers at zero.

**Scroll response** sets how quickly the view reaches its target. Lower values ease in more gradually. The default is **0.30**. Set it to **1.00** for immediate movement at your chosen speed.

**Adaptive power** appears after Quack receives whole wheel steps. At **1.00**, the first step moves at 0.10× speed. Steps 30 ms apart move at normal speed. Quicker swipes can reach 3×. Higher powers make the difference between slow and fast swipes more pronounced.

Set power to **0.00** for fixed speed. Fractional wheel input and native pixel gestures bypass this adjustment automatically.

Drag a slider or use the minus and plus buttons for 0.01 increments. Speed ranges from 0 to 10, smoothing from 0.01 to 1 and power from 0 to 2.

## At the end of a file

**Overscroll bounce** lets you pull past an edge with increasing resistance. The content springs back when you stop. This works independently of smoothing and never changes the saved position beyond the edge.

**Scroll past last line** lets you scroll until the last line sits at the top of the editor. It's on by default. Turn it off to stop when the last line reaches the bottom of the window.
