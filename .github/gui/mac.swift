// Drive the same window that supplies the captured frames. The hosted runner
// must already grant event posting and screen recording. Never change TCC.
import AppKit

let pid = pid_t(CommandLine.arguments[1])!
func window() -> (CGWindowID, CGRect)? {
    guard let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String:Any]] else {return nil}
    for item in windows {
        guard item[kCGWindowOwnerPID as String] as? Int32 == pid,
              let id = item[kCGWindowNumber as String] as? CGWindowID,
              let bounds = item[kCGWindowBounds as String] as? NSDictionary,
              let rect = CGRect(dictionaryRepresentation: bounds), rect.width >= 500 else {continue}
        return (id, rect)
    }
    return nil
}

func reply(_ message: String) {
    print(message)
    fflush(stdout)
}

let codes: [String: CGKeyCode] = [
    "Tab":48, "Escape":53, "Return":36, "F2":120,
    "s":1, "w":13, "q":12, "f":3, "z":6, "comma":43
]
func key(_ code: CGKeyCode, _ flags: CGEventFlags, _ text: String = "") {
    for down in [true,false] {
        let event = CGEvent(keyboardEventSource:nil, virtualKey:code, keyDown:down)!
        event.flags = flags
        if !text.isEmpty {
            event.keyboardSetUnicodeString(stringLength: text.utf16.count, unicodeString: Array(text.utf16))
        }
        event.post(tap:.cghidEventTap)
        usleep(22000)
    }
}

for _ in 0..<150 {
    if window() != nil {break}
    usleep(100000)
}
guard let (id, rect) = window() else {reply("missing window"); exit(1)}
guard CGPreflightPostEventAccess(), CGPreflightScreenCaptureAccess() else {
    reply("blocked macOS input or screen capture permission")
    exit(2)
}
NSRunningApplication(processIdentifier: pid)?.activate(options: [])
reply("ready \(id) \(Int(rect.width)) \(Int(rect.height))")
while let line = readLine() {
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else {
        reply("blocked QuEdit is not in the foreground")
        exit(2)
    }
    let parts = line.components(separatedBy: " ")
    switch parts[0] {
    case "click":
        let pos = CGPoint(x:rect.minX+Double(parts[1])!, y:rect.minY+Double(parts[2])!)
        for kind in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
            let event = CGEvent(mouseEventSource:nil, mouseType:kind, mouseCursorPosition:pos, mouseButton:.left)!
            event.setIntegerValueField(.mouseEventClickState, value:1)
            event.post(tap:.cghidEventTap)
            usleep(45000)
        }
    case "key":
        let chord = parts[1].components(separatedBy:"+")
        // SDL tracks physical modifier transitions separately from the flags on a key.
        var flags = CGEventFlags()
        let modifiers: [(String, CGKeyCode, CGEventFlags)] = [("ctrl",59,.maskControl),("shift",56,.maskShift)]
        func modifier(_ code: CGKeyCode, _ down: Bool, _ flags: CGEventFlags) {
            let event = CGEvent(keyboardEventSource:nil, virtualKey:code, keyDown:down)!
            event.flags = flags
            event.post(tap:.cghidEventTap)
            usleep(30000)
        }
        for (name, code, flag) in modifiers where chord.contains(name) {
            flags.insert(flag)
            modifier(code, true, flags)
        }
        key(codes[chord.last!]!,flags)
        for (name, code, flag) in modifiers.reversed() where chord.contains(name) {
            flags.remove(flag)
            modifier(code, false, flags)
        }
    case "type":
        for letter in parts[1] {key(0,[],String(letter))}
    default: exit(1)
    }
    reply("ok")
}
