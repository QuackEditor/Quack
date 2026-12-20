// Drive the same window that supplies the captured frames. The hosted runner
// must already grant event posting and screen recording. Never change TCC.
import AppKit

let pid = pid_t(CommandLine.arguments[1])!
func window(replacing old: CGWindowID? = nil) -> (CGWindowID, CGRect)? {
    guard let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String:Any]] else {return nil}
    var found: (CGWindowID, CGRect)?
    for item in windows {
        guard item[kCGWindowOwnerPID as String] as? Int32 == pid,
              let id = item[kCGWindowNumber as String] as? CGWindowID,
              let bounds = item[kCGWindowBounds as String] as? NSDictionary,
              let rect = CGRect(dictionaryRepresentation: bounds), rect.width >= 500 else {continue}
        if id == old {return nil}
        if found == nil {found = (id, rect)}
    }
    return found
}

func reply(_ message: String) {
    print(message)
    fflush(stdout)
}

func bounds(_ rect: CGRect) -> String {
    return "\(Int(rect.minX)) \(Int(rect.minY)) \(Int(rect.width)) \(Int(rect.height))"
}

func mouse(_ kind: CGEventType, _ pos: CGPoint, _ button: CGMouseButton = .left) {
    let event = CGEvent(mouseEventSource:nil, mouseType:kind, mouseCursorPosition:pos, mouseButton:button)!
    event.setIntegerValueField(.mouseEventClickState, value:1)
    event.post(tap:.cghidEventTap)
    usleep(65000)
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

func waitForWindow(replacing old: CGWindowID? = nil) -> (CGWindowID, CGRect) {
    for _ in 0..<150 {
        if let current = window(replacing: old) {return current}
        usleep(100000)
    }
    reply("missing window")
    exit(1)
}
var (id, rect) = waitForWindow()
guard CGPreflightPostEventAccess(), CGPreflightScreenCaptureAccess() else {
    reply("blocked macOS input or screen capture permission")
    exit(2)
}
func activate() {
    // Let AppKit deliver activation changes while the SDL window starts up.
    for attempt in 0..<40 {
        if attempt % 10 == 0 {
            NSRunningApplication(processIdentifier: pid)?.activate(options: [])
        }
        RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.05))
        if NSWorkspace.shared.frontmostApplication?.processIdentifier == pid {return}
    }
}
activate()
reply("ready \(id) \(bounds(rect))")
while let line = readLine() {
    if line == "replacement" {
        (id, rect) = waitForWindow(replacing: id)
        activate()
        reply("ready \(id) \(bounds(rect))")
        continue
    }
    if line == "focus" {
        activate()
    }
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else {
        reply("blocked QuEdit is not in the foreground")
        exit(2)
    }
    let parts = line.components(separatedBy: " ")
    switch parts[0] {
    case "focus":
        break
    case "workarea":
        reply(bounds(NSScreen.screens[0].visibleFrame))
        continue
    case "geometry", "click", "drag":
        guard let (current, rect) = window(), current == id else {reply("missing window"); exit(1)}
        if parts[0] == "geometry" {
            reply(bounds(rect))
            continue
        }
        let pos = CGPoint(x:rect.minX+Double(parts[1])!, y:rect.minY+Double(parts[2])!)
        mouse(.mouseMoved, pos)
        if parts[0] == "drag" {
            let dx = Double(parts[3])!, dy = Double(parts[4])!
            let end = CGPoint(x:pos.x+dx, y:pos.y+dy)
            mouse(.leftMouseDown, pos)
            mouse(.leftMouseDragged, CGPoint(x:pos.x+dx/2, y:pos.y+dy/2))
            mouse(.leftMouseDragged, end)
            mouse(.leftMouseUp, end)
        } else if parts[3] == "2" {
            mouse(.otherMouseDown, pos, .center)
            mouse(.otherMouseUp, pos, .center)
        } else if parts[3] == "3" {
            mouse(.rightMouseDown, pos, .right)
            mouse(.rightMouseUp, pos, .right)
        } else {
            mouse(.leftMouseDown, pos)
            mouse(.leftMouseUp, pos)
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
