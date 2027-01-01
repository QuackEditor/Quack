# Set preferences for a project

Set indentation, wrapping and exclusions for a folder or language.

Quack reads local `.editorconfig` files from the file's directory up to the project root or the nearest `root = true`. It supports tab or space indentation, tab width, LF and CRLF, UTF-8 with or without a BOM, trailing whitespace and a final newline.

Quack does not transcode other character sets. Explicit saves of edited files apply whitespace and line endings after formatting on the save worker for indexed files up to 8 MiB. Staging and background saves skip this cleanup.

## Override the defaults

For project and language overrides, create `.quack/settings.json`. For example

```json
{
  "editor": { "indent_style": "space", "indent_size": 2, "word_wrap": false },
  "languages": {
    "Go": { "indent_style": "tab", "indent_size": 4 },
    "Markdown": { "word_wrap": true, "trim_trailing_whitespace": false, "format_on_save": false }
  },
  "exclude": ["vendor/**", "**/dist/**"]
}
```

Use the editor's language names. The editor block overrides EditorConfig, language rules override that block, and explicit file indentation and wrapping choices win. Set `format_on_save` to false to disable formatting or specify an extension ID to allow only that formatter.

Enable it for the file type in Quack first. The exclude list applies to project text searches. Run **Reload Project Settings** after changing these files and **Show Effective File Settings** to inspect values and sources for the current file.
