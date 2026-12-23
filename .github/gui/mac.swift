// Drive the same window that supplies the captured frames. The hosted runner
// must already grant event posting and screen recording. Never change TCC.
import AppKit
import ScreenCaptureKit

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

func waitForWindow() -> (CGWindowID, CGRect) {
    for _ in 0..<150 {
        if let current = window() {return current}
        usleep(100000)
    }
    reply("missing window")
    exit(1)
}
let (id, rect) = waitForWindow()
guard CGPreflightPostEventAccess(), CGPreflightScreenCaptureAccess() else {
    reply("blocked macOS input or screen capture permission")
    exit(2)
}
func activate(_ target: pid_t = pid) {
    // Let AppKit deliver activation changes while the SDL window starts up.
    for attempt in 0..<40 {
        if attempt % 10 == 0 {
            NSRunningApplication(processIdentifier: target)?.activate(options: [])
        }
        RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.05))
        if NSWorkspace.shared.frontmostApplication?.processIdentifier == target {return}
    }
    reply("blocked could not switch foreground application")
    exit(2)
}

// A single screencapture invocation can miss a one-frame flash. Stream just
// Quack's window and retain the same 320x240 patch of code across activations.
final class FocusFrames: NSObject, SCStreamOutput {
    var pixels = Data()
    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        guard let buffer = sample.imageBuffer,
              CVPixelBufferLockBaseAddress(buffer, .readOnly) == kCVReturnSuccess else {return}
        defer { CVPixelBufferUnlockBaseAddress(buffer, .readOnly) }
        let base = CVPixelBufferGetBaseAddress(buffer)!.assumingMemoryBound(to: UInt8.self)
        let stride = CVPixelBufferGetBytesPerRow(buffer)
        for y in 100..<340 {
            pixels.append(base + y*stride + 310*4, count: 320*4)
        }
    }
}

@MainActor func recordFocus() async throws {
    let content = try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: true)
    guard let target = content.windows.first(where: { $0.windowID == id }),
          let finder = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.finder").first
    else { reply("missing focus target"); exit(1) }
    let config = SCStreamConfiguration()
    config.width = Int(rect.width)
    config.height = Int(rect.height)
    config.pixelFormat = kCVPixelFormatType_32BGRA
    config.showsCursor = false
    config.ignoreShadowsSingleWindow = true
    config.minimumFrameInterval = CMTime(value: 1, timescale: 120)
    let stream = SCStream(filter: SCContentFilter(desktopIndependentWindow: target),
                          configuration: config, delegate: nil)
    let frames = FocusFrames()
    try stream.addStreamOutput(frames, type: .screen, sampleHandlerQueue: .main)
    try await stream.startCapture()
    try await Task.sleep(nanoseconds: 300_000_000)
    for _ in 0..<3 {
        activate(finder.processIdentifier)
        try await Task.sleep(nanoseconds: 250_000_000)
        activate()
        try await Task.sleep(nanoseconds: 350_000_000)
    }
    try await stream.stopCapture()
    try frames.pixels.write(to: URL(fileURLWithPath: CommandLine.arguments[2]))
}

activate()
reply("ready \(id) \(bounds(rect))")
while let line = readLine() {
    if line == "focus" {
        activate()
    }
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else {
        reply("blocked Quack is not in the foreground")
        exit(2)
    }
    let parts = line.components(separatedBy: " ")
    switch parts[0] {
    case "focus":
        break
    case "refocus":
        try await recordFocus()
    case "resize":
        // The transparent corner of a rounded window can miss the resize grip.
        let right = parts[1] == "right"
        let edge = right ? CGPoint(x:rect.maxX-1, y:rect.midY) : CGPoint(x:rect.midX, y:rect.maxY-1)
        if parts[2] == "start" {
            mouse(.mouseMoved, edge)
            mouse(.leftMouseDown, edge)
            for delta in [8, 24, 48, 80] {
                mouse(.leftMouseDragged, CGPoint(x:edge.x-(right ? CGFloat(delta) : 0),
                                                 y:edge.y-(right ? 0 : CGFloat(delta))))
            }
        } else {
            mouse(.leftMouseDragged, edge)
            mouse(.leftMouseUp, edge)
        }
    case "workarea":
        let screen = NSScreen.screens[0]
        var area = screen.visibleFrame
        area.origin.y = screen.frame.maxY - area.maxY
        reply(bounds(area))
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
