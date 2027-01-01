# Change a keyboard shortcut

Record a shortcut or start with another editor’s preset.

**Settings → Shortcuts** lists the commands with their current shortcuts. Type to filter by name or by shortcut, such as `tab` or `ctrl+k`. Press Esc to leave the filter and `Ctrl+F` to return to it.

Click a shortcut in Settings, or right-click a command in the command palette or **Recent Commands** and choose **Set Keyboard Shortcut**. Press the new keys and then Enter to save or Esc to cancel. A shortcut can have two strokes, such as `Ctrl+K Ctrl+C`.

It starts with Ctrl, Alt or a function key. Quack tells you which command would lose its shortcut before you save. While you edit, click the trash icon or press Delete to remove the shortcut, or click the arrow to go back to the preset's.

Your own shortcuts have keys in the accent color.

![Keyboard modes, shortcut preset and command search in Settings](images/bindings.png)

## Start with a preset

Choose a **Preset** to start from the shortcuts of **VS Code**, **Sublime Text**, **JetBrains** or **Visual Studio**. Commands that the other editor doesn't have keep Quack's shortcuts where those are free. Your own changes stay when you switch presets.

All of this works in every keyboard mode. In Vim and Emacs, your own shortcuts come first, then the mode's keys, then the preset. The list leaves out shortcuts that the mode uses for something else.

## Edit the shortcut file

Your changes are saved in `shortcuts.json` beside [settings.json](settings.md), by command name. You can also edit it by hand. An empty shortcut removes it. Open windows read the file when they start.

```json
{
  "Delete Line": "Ctrl+D",
  "Toggle Line Comment": "Ctrl+K Ctrl+C",
  "Quit": ""
}
```
