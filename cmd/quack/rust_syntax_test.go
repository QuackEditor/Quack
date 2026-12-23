package main

import (
	"strings"
	"testing"
)

func TestRustCalls(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "calls.rs", `fn visit<F: FnMut(Item) -> bool>(f: F) {
    let light = |x| x;
    let items = iter.map(light).collect::<Vec<Option<Point>>>();
    if node.matches::<Child>() { light(Point(1)); }
    let test = node.is::<Child>;
    let parser = parse::<usize>;
    let cb: Box<dyn Fn(i32)> = Box::new(light);
    let next = move || lock.char();
    let code: char = 'x';
    run::<fn(&str) -> Option<Item>, [u8; 8]>();
}`, map[string]ink{
		"visit": p.function, "FnMut": p.teal, "matches": p.function, "light": p.fg, "collect": p.function,
		"node": p.fg, "parse": p.fg, "Point": p.teal, "new": p.function, "char": p.function,
		"run": p.function,
	})
	checkTokens(t, "calls.rs", "let f = iter.map(light); let other = test::<u8>; let x = lhs < b > (c);", map[string]ink{
		"light": p.fg, "test": p.fg, "lhs": p.fg,
	})
	checkTokens(t, "calls.rs", "fn apply(f: impl FnOnce(char)) { light(42); }", map[string]ink{
		"FnOnce": p.teal, "char": p.teal, "light": p.function,
	})
	checkTokens(t, "calls.rs", "fn wrap(f: Box<dyn Fn(i32)>) { let g = f; }", map[string]ink{"Fn": p.teal})
	checkTokens(t, "calls.rs", "let n = 1.max(2); let r = 0..LIMIT; let different = left!=right;", map[string]ink{
		"max": p.function, "LIMIT": p.teal, "left": p.fg, "!=": p.teal,
	})
}

func TestRustContexts(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "item.rs", `pub union bits { signed: i32 }
impl Vector for __m128i {
    fn splat() -> *const ffi::handle { ptr as *mut raw }
}`, map[string]ink{
		"union": p.purple, "bits": p.teal, "__m128i": p.teal,
		"ffi": p.fg, "handle": p.teal, "raw": p.teal,
	})
	checkTokens(t, "item.rs", "for union in items { union.push(value); }", map[string]ink{"union": p.fg, "items": p.fg})
	checkTokens(t, "item.rs", "let xs = a.union(&other);", map[string]ink{"union": p.function})
	checkTokens(t, "item.rs", `let r#match = |n| n; r#type::<u32>(1);
macro_rules! example { () => {} }
example!();`, map[string]ink{"r#match": p.fg, "r#type": p.function, "example": p.function, "example!": p.function})
	checkTokens(t, "item.rs", "let unfinished = parse::<Vec<_>", map[string]ink{"parse": p.fg})
}

func TestRustDraftNames(t *testing.T) {
	p := &themes[0]
	head := `// fn Mock() {}
/* /* nested */ fn Wrong() {} */
const TEXT: &str = "first
fn Hidden() {}";
const RAW: &str = r#"
fn Quote() {}"#;
type handle = usize;
union bits { signed: i32 }
struct X(i32);
fn C(n: i32) -> X { X(n) }
`
	body := "fn f(n: &mut handle) { let a = bits { signed: C(2) }; let b = X(4); consume(C); }"
	d := document{root: tiny(head + strings.Repeat("// filler\n", 1000) + body)}
	line := d.root.lines() - 1
	state := d.syntaxAt(rustCode, line, p)
	if state.rustNames == nil || len(*state.rustNames) != 3 {
		t.Fatalf("rust names %v", state.rustNames)
	}
	names := state.rustNames
	wants := []ink{p.function, p.fg}
	for b := []byte(body); len(b) > 0; {
		n, c := state.next(p, b, len(b) == len(body))
		switch string(b[:n]) {
		case "handle", "bits", "X":
			if c != p.teal {
				t.Errorf("%s lost type color", b[:n])
			}
		case "C":
			if len(wants) == 0 {
				t.Fatal("unexpected C")
			}
			if c != wants[0] {
				t.Errorf("C color %x, want %x", c, wants[0])
			}
			wants = wants[1:]
		}
		b = b[n:]
	}
	if len(wants) != 0 {
		t.Fatal("missing C")
	}
	d.root = d.root.replace(d.root.len(), d.root.len(), " ")
	if d.syntaxAt(rustCode, line, p).rustNames != names {
		t.Fatal("unrelated edit discarded name cache")
	}
	at := strings.Index(head, "fn C")
	d.root = d.root.replace(at, at+len("fn C"), "fn callback")
	if got := d.syntaxAt(rustCode, line, p).rustNames; got == nil || (*got)["C"] != 0 || (*names)["C"] != wordFunction {
		t.Fatal("stale or mutated Rust declarations")
	}
}

func TestRustNamesAcrossPiecesAndPages(t *testing.T) {
	// Split a declaration inside its name at a page boundary, then insert
	// another character in the middle to exercise both kinds of fragment.
	root := tiny(strings.Repeat(" ", pageSize-5) + "\nfn Capital() {}\n")
	root = root.replace(pageSize, pageSize, "X")
	names := rustDeclarations(root, nil)
	if names == nil || (*names)["CXapital"] != wordFunction {
		t.Fatalf("lost split declaration: %v", names)
	}
}
