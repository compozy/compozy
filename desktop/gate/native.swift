import AppKit
import Foundation

let mode = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : ""
setvbuf(stdout, nil, _IOLBF, 0)
func now() -> Int { Int(Date().timeIntervalSince1970 * 1000) }
let app = NSApplication.shared
if mode == "click" {
  let point = CGPoint(x: Double(CommandLine.arguments[2])!, y: Double(CommandLine.arguments[3])!)
  for type in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
    CGEvent(mouseEventSource: nil, mouseType: type, mouseCursorPosition: point, mouseButton: .left)?
      .post(tap: .cghidEventTap)
    usleep(60_000)
  }
  print("{\"trusted\":\(AXIsProcessTrusted())}")
} else if mode == "watch" {
  app.setActivationPolicy(.prohibited)
  NSWorkspace.shared.notificationCenter.addObserver(
    forName: NSWorkspace.didActivateApplicationNotification, object: nil, queue: .main
  ) { note in
    let target = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
    print("{\"at\":\(now()),\"app\":\"\(target?.localizedName ?? "?")\",\"pid\":\(target?.processIdentifier ?? 0)}")
  }
  print("{\"at\":\(now()),\"app\":\"\(NSWorkspace.shared.frontmostApplication?.localizedName ?? "?")\",\"pid\":0}")
  app.run()
} else if mode == "cover" || mode == "front" {
  // cover: an opaque window above all apps that never takes the focus.
  // front: another application that has the focus and a text field.
  let front = mode == "front"
  app.setActivationPolicy(front ? .regular : .accessory)
  let screen = NSScreen.main!.frame
  let area = front ? NSRect(x: 40, y: 40, width: 360, height: 160) : screen
  let window = NSWindow(
    contentRect: area, styleMask: front ? [.titled] : [.borderless], backing: .buffered, defer: false)
  window.backgroundColor = .darkGray
  window.isOpaque = true
  window.level = front ? .normal : .floating
  let field = NSTextField(frame: NSRect(x: 20, y: 60, width: 300, height: 24))
  if front {
    window.contentView?.addSubview(field)
    window.makeKeyAndOrderFront(nil)
    window.makeFirstResponder(field)
    app.activate(ignoringOtherApps: true)
    Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { _ in
      print("{\"at\":\(now()),\"length\":\(field.stringValue.count),\"active\":\(app.isActive)}")
    }
  } else {
    window.orderFrontRegardless()
    print("{\"at\":\(now()),\"cover\":true}")
  }
  app.run()
}
