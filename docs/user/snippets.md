# Reuse text and repeat edits

Insert a template or record a sequence of actions.

## Insert a snippet

Choose **Insert Snippet** to search built-in and custom templates. With one cursor, insert a template and type over the first field. Tab advances, Shift+Tab goes back, and Esc leaves the text in place. Quack uses the document’s indentation and line endings.

## Make your own template

To add a template, put `snippets.json` beside [settings.json](settings.md). Use a file extension without a dot, or `*` for every language. Fields are visited in numeric order. `$0` sets the final cursor position. Use `\t` for each indentation level and `\n` for a line break.

```json
{
  "ts": {
    "Export function": "export function ${1:name}(${2}) {\n\t${3}\n}$0"
  }
}
```

## Record and replay a macro

Try putting quotes around a list of names, one per line.

1. With one cursor on the first line, choose **Start Recording Macro**.
2. Press Home and then Shift+End. Type a quote to wrap the selection.
3. Press Down and Home to reach the next line. Choose **Stop Recording Macro**.
4. Choose **Replay Macro** to quote the next name. Esc stops a long replay. One Undo reverses the completed part.

The macro repeats actions on the text under the cursor. This includes **Delete Line**, Vim’s `d` and `c` and Emacs kill commands. You can replay it in another keyboard mode. If a Vim action needs a range it cannot find, such as `ci(` outside parentheses, replay stops.

File and menu actions, Replace and edits with multiple cursors stay out of the recording. Quack warns you if a key typed with a single cursor makes an edit it cannot record.

Recordings last for this window. **Save Macro** stores the recording by name in `macros.json` beside the settings file. **Run Saved Macro** searches those names. Recordings can include typed or pasted text. Avoid saving secrets in macros.
