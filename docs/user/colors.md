# Read code with semantic colors

Distinguish names by what they mean in the program.

**Semantic Highlighting** is on by default when LSP is enabled. Quack draws built-in colors immediately, then uses the server to refine the colors of types and function or method calls. In JavaScript and TypeScript, `light` keeps its variable color in both `const light = x => x` and `array.map(light)`.

It gets the function color in `light(color)` and `function light(color) {}`. Constructors such as `Map` in `new Map()` use the type color.

## Examples by language

In Rust, `parse::<u32>` keeps its reference color in `items.map(parse::<u32>)` and gets the function color in `parse::<u32>(text)`. Tuple structs such as `Point(x, y)` and callable traits such as `Fn(u32)` use the type color.

In C and C++, Quack uses local declarations to recognize typedefs, aliases and constructors while clangd starts. In `node.as<int>()`, `as` gets the function color. A reference such as `auto f = parse<int>` keeps its normal identifier color. Types supplied by headers or macros may still change color when clangd resolves them.

In Python, Quack colors class names, aliases and expressions inside f-strings locally. For example, `Path` uses the type color in `Path(name)`, and `resolve` uses the function color in `f"{path.resolve()}"`. Pyright provides hover information and diagnostics but does not advertise semantic tokens.

## Refresh or turn off colors

Quack asks for visible lines after you pause. For servers that only color whole files, such as clangd, it reuses results while scrolling and requests incremental updates when available. If a file repeatedly takes too long to color, Quack refreshes it on save until the server responds quickly again.

Files without server support keep their built-in highlighting.

Switch off **Semantic highlighting** in Settings or run **Disable Semantic Highlighting** in the command palette to keep diagnostics, hover and navigation without the extra coloring. Quack remembers your choice when you restart or toggle LSP.
