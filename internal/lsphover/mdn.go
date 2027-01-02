package lsphover

import "strings"

// TypeScript includes MDN links in lib.dom, but its ECMAScript declarations
// often have only a signature and prose. Match known standard-library owners
// and members, never just the word under the pointer (e.g. a local "map").
const jsDocs = "https://developer.mozilla.org/en-US/docs/Web/JavaScript/Reference/Global_Objects/"

const arrayMembers = "at copyWithin entries every fill filter find findIndex findLast findLastIndex forEach from includes indexOf join keys lastIndexOf length map of reduce reduceRight reverse slice some sort toLocaleString toReversed toSorted toString values with"

var jsMembers = map[string]string{
	"Array":       arrayMembers + " concat flat flatMap isArray pop push shift splice toSpliced unshift",
	"TypedArray":  arrayMembers + " buffer byteLength byteOffset BYTES_PER_ELEMENT set subarray",
	"ArrayBuffer": "byteLength detached isView maxByteLength resizable resize slice transfer transferToFixedLength",
	"DataView":    "buffer byteLength byteOffset getFloat32 getFloat64 getInt8 getInt16 getInt32 getUint8 getUint16 getUint32 setFloat32 setFloat64 setInt8 setInt16 setInt32 setUint8 setUint16 setUint32",
	"Math":        "E LN10 LN2 LOG10E LOG2E PI SQRT1_2 SQRT2 abs acos acosh asin asinh atan atan2 atanh cbrt ceil clz32 cos cosh exp expm1 floor fround hypot imul log log10 log1p log2 max min pow random round sign sin sinh sqrt tan tanh trunc",
	"JSON":        "parse stringify rawJSON isRawJSON",
	"Map":         "clear delete entries forEach get groupBy has keys set size values",
	"WeakMap":     "delete get has set",
	"Set":         "add clear delete difference entries forEach has intersection isDisjointFrom isSubsetOf isSupersetOf keys size symmetricDifference union values",
	"WeakSet":     "add delete has",
	"Promise":     "all allSettled any catch finally race reject resolve then try withResolvers",
	"String":      "at charAt charCodeAt codePointAt concat endsWith fromCharCode fromCodePoint includes indexOf isWellFormed lastIndexOf length localeCompare match matchAll normalize padEnd padStart raw repeat replace replaceAll search slice split startsWith substring toLocaleLowerCase toLocaleUpperCase toLowerCase toString toUpperCase toWellFormed trim trimEnd trimStart valueOf",
	"Number":      "EPSILON MAX_SAFE_INTEGER MAX_VALUE MIN_SAFE_INTEGER MIN_VALUE NEGATIVE_INFINITY NaN POSITIVE_INFINITY isFinite isInteger isNaN isSafeInteger parseFloat parseInt toExponential toFixed toLocaleString toPrecision toString valueOf",
	"Object":      "assign create defineProperties defineProperty entries freeze fromEntries getOwnPropertyDescriptor getOwnPropertyDescriptors getOwnPropertyNames getOwnPropertySymbols getPrototypeOf groupBy hasOwn hasOwnProperty is isExtensible isFrozen isSealed keys preventExtensions seal setPrototypeOf toString valueOf values",
	"Date":        "now parse UTC getDate getDay getFullYear getHours getMilliseconds getMinutes getMonth getSeconds getTime getTimezoneOffset toISOString toJSON toLocaleDateString toLocaleString toLocaleTimeString toString valueOf",
	"RegExp":      "exec flags global ignoreCase lastIndex multiline source test toString",
	"Function":    "apply bind call length name toString",
	"Error":       "cause message name toString",
	"Boolean":     "toString valueOf",
	"BigInt":      "asIntN asUintN toLocaleString toString valueOf",
	"Symbol":      "description for iterator keyFor toString valueOf",
}

func jsReference(signature string) string {
	kind, path, ok := strings.Cut(signature, " ")
	if !ok {
		return ""
	}
	owner := path
	if i := strings.IndexAny(owner, ":<.( \n"); i >= 0 {
		owner = owner[:i]
	}
	rest := path[len(owner):]
	switch kind {
	case "function":
		switch owner {
		case "parseFloat", "parseInt", "isNaN", "isFinite", "encodeURI", "encodeURIComponent", "decodeURI", "decodeURIComponent":
			return jsDocs + owner
		}
		return ""
	case "var", "interface", "(method)", "(property)", "(constructor)", "(accessor)":
	default:
		return ""
	}
	owner = strings.TrimSuffix(owner, "Constructor")
	switch owner {
	case "ReadonlyArray", "ReadonlyMap", "ReadonlySet":
		owner = strings.TrimPrefix(owner, "Readonly")
	}
	base := owner
	switch owner {
	case "Uint8Array", "Uint8ClampedArray", "Uint16Array", "Uint32Array", "Int8Array", "Int16Array", "Int32Array", "Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array":
		base = "TypedArray"
	}
	members, known := jsMembers[base]
	if !known {
		return ""
	}
	if kind == "var" && rest != ": "+owner && rest != ": "+owner+"Constructor" && !strings.HasPrefix(rest, ": new ") {
		return ""
	}
	if kind == "var" || kind == "interface" || kind == "(constructor)" {
		return jsDocs + owner
	}
	// Skip a generic receiver such as Map<string, Array<number>>.
	if strings.HasPrefix(rest, "<") {
		depth := 0
		for i, c := range rest {
			if c == '<' {
				depth++
			}
			if c == '>' && rest[i-1] != '=' {
				depth--
				if depth == 0 {
					rest = rest[i+1:]
					break
				}
			}
		}
	}
	member, ok := strings.CutPrefix(rest, ".")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(member, "<(:? "); i >= 0 {
		member = member[:i]
	}
	for _, name := range strings.Fields(members) {
		if member == name {
			return jsDocs + base + "/" + member
		}
	}
	return ""
}
