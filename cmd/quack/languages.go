package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"sync"
)

// The editor, minimap, status bar and Markdown fences share these profiles.
// The existing web lexers have their own state machines.
const (
	goCode syntaxKind = tsxCode + 1 + iota
	rustCode
	pythonCode
	cCode
	cppCode
	csharpCode
	javaCode
	swiftCode
	sqlCode
	shellCode
	powershellCode
	phpCode
	kotlinCode
	luaCode
	asmCode
	rubyCode
	dartCode
	rCode
	nixCode
	gdCode
	vbCode
	vbaCode
	groovyCode
	perlCode
	matlabCode
	zigCode
	lispCode
	elixirCode
	objcCode
	haskellCode
	scalaCode
	pascalCode
	fortranCode
	erlangCode
	juliaCode
	clojureCode
	gleamCode
	adaCode
	fsharpCode
	ocamlCode
	cobolCode
	prologCode
	solidityCode
	mojoCode
	odinCode
	elmCode
	jsonCode
	yamlCode
	tomlCode
	iniCode
	editorConfigCode
	gitConfigCode
	desktopCode
	systemdCode
	dockerCode
	makeCode
	glslCode
	modCode
	sumCode
)

type comments struct{ line, open, close string }

var (
	slash   = comments{"//", "/*", "*/"}
	hash    = comments{line: "#"}
	dash    = comments{"--", "{-", "-}"}
	semi    = comments{line: ";"}
	percent = comments{line: "%"}
)

type features uint16

const (
	foldCase features = 1 << iota
	directive
	annotation
	dollar
	tripleDouble
	tripleSingle
	backtick
	doubledQuotes
	dataKeys
	dotfile // ext lists exact dotfile names, without the leading dot
)

type language struct {
	name, ext                 string
	comments                  comments
	flags                     features
	keywords, types, literals string
	once                      sync.Once
	words                     map[string]wordClass
}

const (
	cKeywords   = "auto break case const continue default do else enum extern for goto if inline register restrict return sizeof static struct switch typedef union volatile while "
	cTypes      = "bool char double float int long short signed unsigned void int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t size_t ptrdiff_t FILE "
	cppKeywords = cKeywords + "alignas alignof and and_eq asm bitand bitor catch class compl concept consteval constexpr constinit const_cast co_await co_return co_yield decltype delete dynamic_cast explicit export friend mutable namespace new noexcept not not_eq operator or or_eq private protected public reinterpret_cast requires static_assert static_cast template this thread_local throw try typeid typename using virtual xor xor_eq override final"
	nativeTypes = cTypes + "wchar_t va_list jmp_buf uchar ushort uint ulong int8 int16 int32 int64 uint8 uint16 uint32 uint64 " +
		"gchar guchar gboolean gint guint glong gulong gshort gushort gfloat gdouble gint8 gint16 gint32 gint64 guint8 guint16 guint32 guint64 gsize gssize gpointer gconstpointer "
	cppTypes       = nativeTypes + "char8_t char16_t char32_t"
	objcTypes      = cTypes + "char8_t char16_t char32_t wchar_t string string_view vector array map unordered_map set pair tuple optional variant unique_ptr shared_ptr weak_ptr span"
	pythonKeywords = "and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield self cls "
	pythonTypes    = "bool bytearray bytes complex dict float frozenset int list memoryview object range set slice str tuple type "
	pyValues       = "True False None NotImplemented Ellipsis"
	javaKeywords   = "abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public return static strictfp super switch synchronized this throw throws transient try volatile while var record sealed permits yield module requires exports opens provides uses to with "
	javaTypes      = "boolean byte char double float int long short void String Object Integer Double Boolean List Map Set "
	basicKeywords  = "addhandler and andalso as byref byval call case catch class const continue default declare delegate dim do each else elseif end enum error event exit finally for friend function get gosub goto handles if implements imports in inherits interface is let loop me mod module namespace new next not on option or orelse overrides private property protected public readonly redim rem resume return select set shared static step stop structure sub then throw to try typeof until using wend while with xor "
	basicTypes     = "boolean byte char currency date decimal double integer long object short single string variant"
	booleanValues  = "true false"
	iniValues      = booleanValues + " yes no on off"
	nullableValues = "true false null"
	nilValues      = "true false nil"
)

var languages = [...]language{
	plainCode: {name: "Plain text", ext: "txt"},
	htmlCode:  {name: "HTML", ext: "html htm svg xml xhtml vue svelte"},
	cssCode:   {name: "CSS", ext: "css scss"},
	markdown:  {name: "Markdown", ext: "md markdown mdx"},
	jsCode:    {name: "JavaScript", ext: "js mjs cjs"},
	tsCode:    {name: "TypeScript", ext: "ts mts cts"},
	jsxCode:   {name: "JSX", ext: "jsx"},
	tsxCode:   {name: "TSX", ext: "tsx"},
	goCode: {name: "Go", ext: "go", comments: slash, flags: backtick,
		keywords: "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var",
		types:    "any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr",
		literals: "true false nil iota"},
	rustCode: {name: "Rust", ext: "rs", comments: slash,
		keywords: "as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type union unsafe use where while yield macro_rules",
		types:    "bool char str f32 f64 i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize String Vec Option Result Box",
		literals: "true false None"},
	pythonCode: {name: "Python", ext: "py pyw pyi pyx", comments: hash, flags: annotation | tripleSingle | tripleDouble,
		keywords: pythonKeywords, types: pythonTypes + "classmethod enumerate filter map property reversed staticmethod super zip", literals: pyValues},
	cCode: {name: "C", ext: "c", comments: slash, flags: directive,
		keywords: cKeywords + "alignas alignof constexpr static_assert thread_local typeof _Alignas _Alignof _Atomic _Generic _Noreturn _Static_assert _Thread_local",
		types:    nativeTypes + "_Bool _Complex", literals: "true false NULL nullptr"},
	cppCode: {name: "C++", ext: "cpp cc cxx c++ h hh hpp hxx h++ ipp tpp inl ixx cppm cu cuh", comments: slash, flags: directive,
		keywords: cppKeywords, types: cppTypes, literals: "true false nullptr NULL"},
	csharpCode: {name: "C#", ext: "cs csx", comments: slash, flags: directive | tripleDouble,
		keywords: "abstract as async await base break case catch checked class const continue default delegate do else enum event explicit extern finally fixed for foreach goto if implicit in init interface internal is lock namespace new operator out override params partial private protected public readonly record ref required return sealed sizeof stackalloc static struct switch this throw try typeof unchecked unsafe using virtual volatile while yield get set where from select orderby group by into join let on equals global file nameof not and or with",
		types:    "bool byte char decimal double dynamic float int long nint nuint object sbyte short string uint ulong ushort var void Task",
		literals: nullableValues},
	javaCode: {name: "Java", ext: "java", comments: slash, flags: annotation | tripleDouble,
		keywords: javaKeywords, types: javaTypes, literals: nullableValues},
	swiftCode: {name: "Swift", ext: "swift", comments: slash, flags: annotation | directive | tripleDouble,
		keywords: "actor any as associatedtype async await break case catch class continue convenience default defer deinit didSet do else enum extension fallthrough fileprivate final for func get guard if import in indirect init inout internal is lazy let mutating nonisolated open operator override private protocol public repeat required rethrows return self Self set some static struct subscript super switch throw throws try typealias var weak where while willSet",
		types:    "Any AnyObject Bool Character Double Float Int String UInt Void", literals: nilValues},
	sqlCode: {name: "SQL", ext: "sql ddl dml psql mysql", comments: comments{"--", "/*", "*/"}, flags: foldCase | doubledQuotes,
		keywords: "add all alter analyze and any as asc auto_increment begin between by cascade case cast check collate column commit conflict constraint create cross database default delete desc distinct do drop else end except exists explain fetch first foreign from full function grant group having if in index inner insert intersect into is join key left like ilike limit natural not nulls offset on or order outer over partition primary procedure recursive references replace returning right rollback row rows schema select set table temporary then transaction trigger truncate union unique update using values view when where window with",
		types:    "bigint binary blob boolean char date datetime decimal double float int integer json jsonb numeric real serial smallint text time timestamp uuid varchar",
		literals: "null true false current_date current_timestamp"},
	shellCode: {name: "Shell", ext: "sh bash zsh dash ksh fish bashrc zshrc profile", comments: hash, flags: dollar | backtick,
		keywords: "if then elif else fi case esac in for do done while until function select time coproc break continue declare export local readonly return shift source trap unset set alias test echo printf read exec eval exit cd sudo",
		literals: booleanValues},
	powershellCode: {name: "PowerShell", ext: "ps1 psd1 psm1", comments: comments{"#", "<#", "#>"}, flags: dollar | foldCase,
		keywords: "begin break catch class continue data define do dynamicparam else elseif end enum exit filter finally for foreach from function if in param process return switch throw trap try until using var while workflow where-object foreach-object select-object",
		types:    "bool byte datetime double float hashtable int long object string void", literals: "$true $false $null"},
	phpCode: {name: "PHP", ext: "php php3 php4 php5 phtml", comments: slash, flags: dollar | foldCase,
		keywords: "abstract and array as break callable case catch class clone const continue declare default die do echo else elseif empty endfor endforeach endif endswitch endwhile enum eval exit extends final finally fn for foreach function global goto if implements include include_once instanceof interface isset list match namespace new or parent print private protected public readonly require require_once return self static switch throw trait try unset use var while xor yield",
		types:    "bool float int iterable mixed never object string void", literals: nullableValues},
	kotlinCode: {name: "Kotlin", ext: "kt kts", comments: slash, flags: annotation | tripleDouble,
		keywords: "abstract actual annotation as break by catch class companion const constructor continue crossinline data delegate do dynamic else enum expect external field file final finally for fun get if import in infix init inline inner interface internal is lateinit noinline object open operator out override package param private protected public reified return sealed set super suspend tailrec this throw try typealias val var vararg when where while",
		types:    "Any Boolean Byte Char Double Float Int Long Nothing Short String Unit", literals: nullableValues},
	luaCode: {name: "Lua", ext: "lua luau", comments: comments{"--", "--[[", "]]"},
		keywords: "and break do else elseif end for function goto if in local not or repeat return then until while", literals: nilValues},
	asmCode: {name: "Assembly", ext: "asm s nasm inc", comments: semi, flags: foldCase,
		keywords: "adc add addr align and asr b bl blr bx call cbz cmp cmov db dd dec dq dw end extern global inc int ja jb je jg jge jl jle jmp jne jnz jz ldr lea lsl lsr mov movq movl movzx mul neg nop not or pop push rep ret section shl shr str sub svc syscall test xor",
		types:    "byte word dword qword ptr ax bx cx dx sp bp si di eax ebx ecx edx esp ebp esi edi rax rbx rcx rdx rsp rbp rsi rdi rip lr pc"},
	rubyCode: {name: "Ruby", ext: "rb rbw rake gemspec ru", comments: hash, flags: backtick,
		keywords: "alias and begin break case class def defined do else elsif end ensure for if in module next not or redo rescue retry return self super then undef unless until when while yield require require_relative attr_reader attr_writer attr_accessor include private protected public", literals: nilValues},
	dartCode: {name: "Dart", ext: "dart", comments: slash, flags: annotation | tripleDouble | tripleSingle,
		keywords: "abstract as assert async await base break case catch class const continue covariant default deferred do else enum export extends extension external factory final finally for get hide if implements import in interface is late library mixin new of on operator part required rethrow return sealed set show static super switch sync this throw try typedef var when while with yield",
		types:    "bool double dynamic int num void String Object List Map Future", literals: nullableValues},
	rCode: {name: "R", ext: "r rprofile", comments: hash, flags: backtick,
		keywords: "if else repeat while function for in next break library source", types: "integer double complex character logical numeric list", literals: "TRUE FALSE NULL NA NaN Inf"},
	nixCode: {name: "Nix", ext: "nix", comments: comments{"#", "/*", "*/"},
		keywords: "assert builtins else if import in inherit let or rec then with", literals: nullableValues},
	gdCode: {name: "GDScript", ext: "gd", comments: hash, flags: annotation | tripleDouble | tripleSingle,
		keywords: "and as assert await break class class_name const continue elif else enum extends for func if in is match not or pass return self signal static super var void while yield",
		types:    "bool float int String Array Dictionary Vector2 Vector3", literals: nullableValues},
	vbCode: {name: "Visual Basic", ext: "vb vbnet", comments: comments{line: "'"}, flags: foldCase | doubledQuotes,
		keywords: basicKeywords + "async await iterator yield", types: basicTypes, literals: "true false nothing"},
	vbaCode: {name: "VBA", ext: "vba bas frm cls", comments: comments{line: "'"}, flags: foldCase | doubledQuotes,
		keywords: basicKeywords + "each explicit preserve redim", types: basicTypes, literals: "true false nothing empty null"},
	groovyCode: {name: "Groovy", ext: "groovy gradle gvy", comments: slash, flags: annotation | tripleDouble | tripleSingle,
		keywords: javaKeywords + "as def in trait", types: javaTypes, literals: nullableValues},
	perlCode: {name: "Perl", ext: "pl pm t", comments: hash, flags: dollar | backtick,
		keywords: "my our local state sub package use require no if elsif else unless while until for foreach last next redo goto return die warn print say shift push pop map grep split chomp bless", literals: "undef"},
	matlabCode: {name: "MATLAB", ext: "m matlab", comments: comments{"%", "%{", "%}"},
		keywords: "arguments break case catch classdef continue else elseif end for function global if otherwise parfor persistent return spmd switch try while properties methods", literals: "true false NaN Inf"},
	zigCode: {name: "Zig", ext: "zig zon", comments: comments{line: "//"}, flags: annotation,
		keywords: "addrspace align allowzero and anyframe anytype asm async await break callconv catch comptime const continue defer else enum errdefer error export extern fn for if inline linksection noalias noinline nosuspend opaque or orelse packed pub resume return struct suspend switch test threadlocal try union unreachable usingnamespace var volatile while",
		types:    "bool f16 f32 f64 i8 i16 i32 i64 isize u8 u16 u32 u64 usize void noreturn type anyerror", literals: "true false null undefined"},
	lispCode: {name: "Lisp", ext: "lisp lsp cl el scm ss rkt", comments: comments{";", "#|", "|#"}, flags: foldCase,
		keywords: "and case cond defclass defconstant defmacro defmethod defparameter defun defvar define do dolist dotimes else eval if lambda let loop or progn quote require return set setq unless when", literals: "t nil"},
	elixirCode: {name: "Elixir", ext: "ex exs", comments: hash, flags: annotation | tripleDouble | tripleSingle,
		keywords: "after alias and case catch cond def defdelegate defguard defimpl defmacro defmodule defp defprotocol defstruct do else end fn for if import in not or quote raise receive require rescue try unless unquote use when with", literals: nilValues},
	objcCode: {name: "Objective-C", ext: "mm objc", comments: slash, flags: directive,
		keywords: cppKeywords + " id instancetype self super", types: objcTypes + " BOOL NSInteger NSUInteger NSString", literals: "YES NO nil NULL true false"},
	haskellCode: {name: "Haskell", ext: "hs lhs", comments: dash,
		keywords: "case class data default deriving do else family forall foreign hiding if import in infix infixl infixr instance let module newtype of qualified then type where", types: "Bool Char Double Float IO Int Integer String", literals: "True False Nothing"},
	scalaCode: {name: "Scala", ext: "scala sc", comments: slash, flags: annotation | tripleDouble,
		keywords: "abstract case catch class def do else enum export extends final finally for given if implicit import inline lazy match new object opaque override package private protected return sealed super then this throw trait try type val var while with yield using",
		types:    "Boolean Byte Char Double Float Int Long Short String Unit", literals: nullableValues},
	pascalCode: {name: "Delphi", ext: "pas dpr dpk pp", comments: comments{"//", "{", "}"}, flags: foldCase | doubledQuotes,
		keywords: "and array as asm begin case class const constructor destructor div do downto else end except exports file finalization finally for function goto if implementation in inherited initialization interface is label library mod nil not object of on or out overload override packed private procedure program property protected public record repeat set then to try type unit until uses var virtual while with xor",
		types:    "boolean byte char double integer real string word", literals: nilValues},
	fortranCode: {name: "Fortran", ext: "f for f77 f90 f95 f03 f08 f18", comments: comments{line: "!"}, flags: foldCase | doubledQuotes,
		keywords: "allocate call case class contains cycle deallocate dimension do else elseif end endif enddo exit function if implicit in intent interface module none only out parameter print program read result return select stop subroutine then type use while write",
		types:    "character complex double integer logical precision real", literals: booleanValues},
	erlangCode: {name: "Erlang", ext: "erl hrl", comments: percent,
		keywords: "after and andalso begin case catch cond div end export fun if let module not of or orelse receive rem try when xor", literals: "true false ok undefined"},
	juliaCode: {name: "Julia", ext: "jl", comments: comments{"#", "#=", "=#"}, flags: annotation | tripleDouble | backtick,
		keywords: "abstract baremodule begin break catch const continue do else elseif end export finally for function global if import in let local macro module mutable primitive quote return struct try type using where while", literals: "true false nothing missing NaN Inf"},
	clojureCode: {name: "Clojure", ext: "clj cljs cljc edn", comments: semi,
		keywords: "and case catch cond def defn defmacro defprotocol defrecord do doseq else finally fn for if import in let loop new ns or quote recur require set throw try when", literals: nilValues},
	gleamCode: {name: "Gleam", ext: "gleam", comments: comments{line: "//"},
		keywords: "as assert case const fn if import let opaque panic pub todo type use", types: "Bool BitArray Float Int List String", literals: "True False Nil"},
	adaCode: {name: "Ada", ext: "ada ads adb", comments: comments{line: "--"}, flags: foldCase | doubledQuotes,
		keywords: "abort abs abstract accept access alias all and array at begin body case constant declare delay do else elsif end entry exception exit for function generic goto if in is limited loop mod new not of or others out overriding package pragma private procedure raise range record rem return reverse select subtype task then type use when while with xor", types: "boolean character float integer natural string", literals: nullableValues},
	fsharpCode: {name: "F#", ext: "fs fsi fsx", comments: comments{"//", "(*", "*)"}, flags: tripleDouble | directive,
		keywords: "abstract and as async class default do done downcast elif else end exception extern finally for fun function if in inherit inline interface internal let match member module mutable namespace new of open override private public rec return static struct then to try type upcast use val when while with yield", types: "bool byte char decimal float int int64 list string unit", literals: "true false null None"},
	ocamlCode: {name: "OCaml", ext: "ml mli", comments: comments{open: "(*", close: "*)"},
		keywords: "and as assert begin class constraint do done downto else end exception external for fun function functor if in include inherit initializer lazy let match method module mutable new object of open or private rec sig struct then to try type val virtual when while with", types: "bool char float int list string unit", literals: "true false None"},
	cobolCode: {name: "COBOL", ext: "cob cbl cpy", comments: comments{line: "*>"}, flags: foldCase | doubledQuotes,
		keywords: "accept add call close compute data display division else end end-if environment evaluate exit fd file from go identification if into move open perform pic picture procedure program-id read section select stop run then to until when working-storage write", literals: "zero spaces true false"},
	prologCode: {name: "Prolog", ext: "pro prolog", comments: comments{"%", "/*", "*/"},
		keywords: "is mod not dynamic module use_module initialization", literals: "true false fail"},
	solidityCode: {name: "Solidity", ext: "sol", comments: slash,
		keywords: "abstract as break calldata constant constructor continue contract delete do else emit enum error event external fallback for function if immutable import indexed interface internal is library mapping memory modifier new override payable pragma private public pure receive require return returns revert solidity storage struct this unchecked using view virtual while",
		types:    "address bool bytes bytes32 int int256 string uint uint8 uint256", literals: booleanValues},
	mojoCode: {name: "Mojo", ext: "mojo 🔥", comments: hash, flags: annotation | tripleDouble | tripleSingle,
		keywords: pythonKeywords + "fn let var struct trait alias raises owned borrowed inout mut", types: pythonTypes + "Int Float32 Float64 Bool String", literals: pyValues},
	odinCode: {name: "Odin", ext: "odin", comments: slash, flags: backtick | directive,
		keywords: "asm auto_cast bit_field bit_set break case cast context continue defer distinct do dynamic else enum fallthrough for foreign if import in map matrix not_in or_else or_return package proc return struct switch transmute typeid union using when where",
		types:    "bool byte f32 f64 i8 i16 i32 i64 int rune string u8 u16 u32 u64 uint", literals: nilValues},
	elmCode: {name: "Elm", ext: "elm", comments: dash,
		keywords: "alias as case else exposing if import in infix let module of port then type", types: "Bool Char Float Int List String", literals: "True False Nothing"},

	jsonCode:         {name: "JSON", ext: "json jsonc jsonl ndjson json5", comments: slash, flags: dataKeys, literals: nullableValues},
	yamlCode:         {name: "YAML", ext: "yaml yml", comments: hash, flags: dataKeys | foldCase, literals: nullableValues},
	tomlCode:         {name: "TOML", ext: "toml", comments: hash, flags: dataKeys | tripleSingle | tripleDouble, literals: booleanValues},
	iniCode:          {name: "INI", ext: "ini cfg conf", comments: semi, flags: foldCase, literals: iniValues},
	editorConfigCode: {name: "EditorConfig", ext: "editorconfig", comments: hash, flags: dotfile | foldCase, literals: booleanValues},
	gitConfigCode:    {name: "Git config", ext: "gitconfig gitmodules", comments: hash, flags: dotfile | foldCase, literals: iniValues},
	desktopCode:      {name: "Desktop Entry", ext: "desktop", comments: hash, literals: booleanValues},
	systemdCode:      {name: "systemd", ext: "service socket device mount automount swap target path timer slice scope", comments: hash, flags: foldCase, literals: iniValues},
	dockerCode: {name: "Dockerfile", ext: "dockerfile", comments: hash, flags: foldCase | dollar,
		keywords: "add arg as cmd copy entrypoint env expose from healthcheck label maintainer onbuild run shell stopsignal user volume workdir"},
	makeCode: {name: "Makefile", ext: "mk mak", comments: hash, flags: dollar,
		keywords: "define endef ifdef ifndef ifeq ifneq else endif include export unexport override private vpath"},
	glslCode: {name: "GLSL", ext: "glsl vert frag geom comp tesc tese", comments: slash, flags: directive,
		keywords: cKeywords + "uniform attribute varying in out inout layout precision highp mediump lowp discard smooth flat buffer shared",
		types:    cTypes + "vec2 vec3 vec4 ivec2 ivec3 ivec4 mat2 mat3 mat4 sampler2D samplerCube", literals: booleanValues},
	modCode: {name: "Go module", ext: "mod", comments: comments{line: "//"},
		keywords: "module go toolchain godebug require exclude replace retract tool ignore use"},
	// Checksums have no comments, and their base64 may contain //.
	sumCode: {name: "Go checksums", ext: "sum"},
}

// Resolve extensions once. Avoid building keyword maps for unused languages.
var extensions, fences = func() (map[string]syntaxKind, map[string]syntaxKind) {
	exts := make(map[string]syntaxKind)
	tags := map[string]syntaxKind{
		"golang": goCode, "go.mod": modCode, "go.work": modCode, "go.sum": sumCode, "py3": pythonCode, "python3": pythonCode, "micropython": pythonCode,
		"csharp": csharpCode, "csharp-script": csharpCode, "fsharp": fsharpCode, "objc": objcCode,
		"objectivec": objcCode, "cplusplus": cppCode, "shellscript": shellCode, "pwsh": powershellCode,
		"vbnet": vbCode, "visualbasic": vbCode, "postgresql": sqlCode, "mysql": sqlCode, "sqlite": sqlCode,
	}
	for i := range languages {
		lang := &languages[i]
		for _, ext := range strings.Fields(lang.ext) {
			exts["."+ext] = syntaxKind(i)
			tags[ext] = syntaxKind(i)
		}
		tags[strings.ToLower(lang.name)] = syntaxKind(i)
	}
	return exts, tags
}()

func languageByName(name string) (syntaxKind, string) {
	base := filepath.Base(name)
	switch base {
	case "bun.lock", "composer.lock", "deno.lock", "flake.lock", "Pipfile.lock":
		return jsonCode, languages[jsonCode].name
	case "Cargo.lock", "pdm.lock", "poetry.lock", "uv.lock":
		return tomlCode, languages[tomlCode].name
	case "Podfile.lock", "pubspec.lock", "yarn.lock":
		return yamlCode, languages[yamlCode].name
	case "mix.lock":
		return elixirCode, languages[elixirCode].name
	case "go.mod":
		return modCode, "Go module"
	case "go.work":
		return modCode, "Go workspace"
	case "go.sum":
		return sumCode, "Go checksums"
	case "Makefile", "GNUmakefile", "makefile":
		return makeCode, "Makefile"
	case "Dockerfile", "Containerfile":
		return dockerCode, "Dockerfile"
	case "Gemfile", "Rakefile", "Podfile":
		return rubyCode, "Ruby"
	case "Jenkinsfile":
		return groovyCode, "Groovy"
	}
	ext := strings.ToLower(filepath.Ext(base))
	kind := extensions[ext]
	if languages[kind].flags&dotfile != 0 && len(base) != len(ext) {
		kind = plainCode
	}
	switch ext {
	case ".conf":
		// Unit overrides like worker.service.d/local.conf follow systemd rules.
		dir := strings.ToLower(filepath.Base(filepath.Dir(name)))
		if unit, ok := strings.CutSuffix(dir, ".d"); ok && extensions[filepath.Ext("."+unit)] == systemdCode {
			kind = systemdCode
		}
	case ".h":
		return kind, "C/C++"
	case ".bash":
		return kind, "Bash"
	case ".zsh":
		return kind, "Zsh"
	case ".svg":
		return kind, "SVG"
	case ".xml":
		return kind, "XML"
	case ".scss":
		return kind, "SCSS"
	case ".vue":
		return kind, "Vue"
	case ".svelte":
		return kind, "Svelte"
	}
	return kind, languages[kind].name
}

func fileType(name string) string      { _, label := languageByName(name); return label }
func syntaxFor(name string) syntaxKind { kind, _ := languageByName(name); return kind }

// Use the sample already read for binary detection. Choosing a syntax for
// the minimap must never load or evict pages from the editor's cache.
type languageHint struct {
	script             syntaxKind
	objectiveC, prolog bool
}

func sniffLanguage(sample []byte) languageHint {
	src := sample[:min(len(sample), 512)]
	if !bytes.HasPrefix(src, []byte("#!")) {
		return languageHint{
			objectiveC: bytes.Contains(src, []byte("#import")) || bytes.Contains(src, []byte("@interface")) || bytes.Contains(src, []byte("@implementation")),
			prolog:     bytes.Contains(src, []byte(":-")),
		}
	}
	line, _, _ := bytes.Cut(src[2:], []byte{'\n'})
	for _, arg := range bytes.Fields(line) {
		cmd := filepath.Base(string(arg))
		switch cmd {
		case "python", "python2", "python3", "micropython":
			return languageHint{script: pythonCode}
		case "node", "nodejs", "bun":
			return languageHint{script: jsCode}
		case "sh", "bash", "zsh", "dash", "ksh", "fish", "ruby", "perl", "php", "lua", "pwsh", "swift":
			return languageHint{script: fences[cmd]}
		}
	}
	return languageHint{}
}

// Cache the filename lookup across frames. Recheck it after a rename.
type detectedLanguage struct {
	name, label string
	kind        syntaxKind
}

func (d *document) languageFor(name string) (syntaxKind, string) {
	if k := d.languageOverride; k != nil {
		return *k, languages[*k].name
	}
	return d.detectLanguage(name)
}

func (d *document) detectLanguage(name string) (syntaxKind, string) {
	if d.language.name == name && d.language.label != "" {
		return d.language.kind, d.language.label
	}
	// Opening a file directly can make its parent the project root.
	// Retain the unit directory when the tab only says "local.conf".
	path := name
	if name != d.path && filepath.Base(d.path) == name {
		path = d.path
	}
	kind, label := languageByName(path)
	if d.associations != nil {
		if k, ok := (*d.associations)[strings.ToLower(filepath.Ext(name))]; ok {
			kind, label = k, languages[k].name
			d.language = detectedLanguage{name, label, kind}
			return kind, label
		}
	}
	if d.src != nil {
		hint := d.src.hint
		switch {
		case kind == matlabCode && hint.objectiveC:
			kind, label = objcCode, languages[objcCode].name
		case kind == perlCode && hint.prolog:
			kind, label = prologCode, languages[prologCode].name
		case (kind == plainCode || kind == iniCode) && hint.script != plainCode:
			kind, label = hint.script, languages[hint.script].name
		}
	}
	d.language = detectedLanguage{name, label, kind}
	return kind, label
}

func (d *document) canPair(c byte) bool {
	if c != '\'' && c != '"' && c != '`' {
		return true
	}
	kind, _ := d.languageFor(d.path)
	switch kind {
	case plainCode, markdown, editorConfigCode:
		return false
	case jsCode, tsCode, jsxCode, tsxCode:
		return true
	case jsonCode:
		return c == '"' || c == '\'' && strings.EqualFold(filepath.Ext(d.path), ".json5")
	case vbCode, vbaCode, lispCode, clojureCode, swiftCode, gleamCode, gitConfigCode, desktopCode:
		return c == '"'
	case pascalCode:
		return c == '\''
	}
	return c != '`' || languages[kind].flags&backtick != 0
}

func fenceKind(tag []byte) syntaxKind {
	var lower [32]byte
	if len(tag) > len(lower) {
		return plainCode
	}
	foldWord(lower[:], tag)
	kind := fences[string(lower[:len(tag)])]
	if kind == markdown {
		return plainCode
	}
	return kind
}
