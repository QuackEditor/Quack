# Choose a file language

Change the language when a file opens with the wrong colors.

Quack detects the language when you open or rename a file. To override it, click the language name at the bottom right and choose **Change language…**, or run **Change Language** from the command palette. Type a language name or extension to filter the list. Click a result or press Enter.

Quack remembers the choice for that file in the project, even after a restart. Choose **Plain text** to turn off highlighting or **Auto-detect** to follow the filename, extension associations and shebang again. Changing the highlighter also changes comment markers and quote pairing. Language servers still use the file path.

## Supported languages

Quack covers the languages in the [2026 Stack Overflow Developer Survey](https://survey.stackoverflow.co/2026/technology/data) with lightweight rules for keywords, types, literals, comments and calls.

| Area | Languages and formats |
| --- | --- |
| Systems | C, C++, Go, Rust, Zig, Assembly, Odin, Ada, Objective-C |
| Applications | C#, Java, Swift, Kotlin, Dart, Scala, Groovy, F#, Visual Basic, VBA, Delphi, GDScript |
| Scripting | Python, MicroPython, Bash and other shells, PowerShell, PHP, Ruby, Lua, Perl, Nix |
| Data and science | SQL, R, MATLAB, Julia, Fortran, Mojo |
| Web | JavaScript, TypeScript, JSX, TSX, HTML, CSS, SVG, XML, Vue, Svelte, Markdown |
| Other languages | Clojure, COBOL, Elixir, Elm, Erlang, Gleam, Haskell, Lisp, OCaml, Prolog, Solidity, GLSL |
| Configuration | JSON, YAML, TOML, INI, EditorConfig, Git config, desktop entries, systemd units, Dockerfile, Makefile |

## Special file types

Quack uses INI highlighting for `.ini`, `.cfg` and `.conf` files. It recognizes both `key=value` and `key: value`. A space after a value can introduce a `#` or `;` comment. Colors such as `#ffcc00` and URL fragments stay part of the value.

In `.gitconfig` and `.gitmodules`, `#` and `;` start comments outside double quotes. In `.editorconfig`, desktop entries (`.desktop`) and systemd units, both characters stay literal inside values. Quack also recognizes systemd overrides such as `worker.service.d/local.conf`.

Scripts without a recognized extension can use a shebang such as `#!/usr/bin/env python3`. MicroPython uses Python rules. For ambiguous extensions, Quack checks the first 512 bytes for Objective-C markers in `.m` files and Prolog rules in `.pl` files. The defaults are MATLAB and Perl.

HTML and SVG support embedded CSS and JavaScript. Markdown highlights headings, lists, emphasis, links and code. Give a fenced block a language tag such as `rust`, `go`, `python`, `cpp`, `c#`, `swift`, `ini` or `tsx` to highlight the code inside.

Highlighting is approximate. Quack looks back at most 8 KiB for context, so a jump into a long comment or code block can miss its opening marker. Lines over 1 KiB are highlighted near the visible columns only.

If Quack can't identify a language by filename, extension or shebang, it displays the file as plain text without syntax highlighting.

## Markdown images

In **Markdown Preview**, use `![Description](images/photo.jpg)` to show an image relative to the Markdown file. Local images must stay inside the project. Choose **Load remote images** to show public HTTPS images for that preview. Quack displays PNG, JPEG, WebP and the first frame of GIF files.

If an image cannot load, its description stays visible. Copying a selection includes the description.
