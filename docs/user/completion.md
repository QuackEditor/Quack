# Finish words as you type

Use local words, language tools or an extension for suggestions.

As you type, the rest of the nearest matching word appears in gray at the cursor. When several completions are available, a counter such as `(1/5)` shows which one is selected. Press Tab to insert the suggestion. Keep pressing Tab or Shift+Tab to cycle through the same list in either direction.

Starting with Shift+Tab picks the last match. One undo restores the prefix you typed. With no match or with a selection, Tab and Shift+Tab still indent and unindent.

Press Ctrl+Enter to accept the visible hint and immediately request another at the new cursor position. If you have already cycled with Tab, Ctrl+Enter keeps your current choice and starts a fresh list.

Press Esc to hide the hint until you type again. You can turn off **Show inline hints** in **Settings → Preferences → Code assistance** and keep using Tab and Ctrl+Space.

## Choose a hint provider

To use an extension, choose **Settings → Preferences → Code assistance → Hint provider** and approve its permissions. Document read access covers open documents, including unsaved edits. Review the network hosts the extension can contact. Choose **Local words only** to stop provider requests.

The selected provider runs after a short pause or when you press Ctrl+Alt+Space, even on a blank line. While you wait, local hints still work. A provider can suggest several lines or show a replacement with removed text struck through.

Tab applies the whole suggestion and freezes the list. Late results cannot change it. One Undo restores the original text and cursor.

## Language suggestions

With **Show inline hints** enabled, pause after a word prefix or a dot for suggestions. Scroll through suggestions with the mouse wheel or drag the scrollbar. Click a result to insert it, or use the arrow keys and Tab. Press Esc to dismiss the list.

An extension hint provider takes priority over automatic server completions. If an explicit request returns no matches, Quack tries nearby words. Type `(` or `,` for signature help with the active parameter highlighted.
