// Runs before the packaged page, in a WebView with no remote navigation.
(() => {
  const send = value => window.webkit.messageHandlers.quack.postMessage(value)
  const listeners = new Set()
  const decoder = new TextDecoder()
  window.quack = Object.freeze({
    postMessage(value) {
      const text = JSON.stringify(value)
      if (!text || new TextEncoder().encode(text).length > 65536) throw Error("Expected up to 64 KiB of JSON")
      send(text)
    },
    onMessage(fn) {
      listeners.add(fn)
      return { dispose() { listeners.delete(fn) } }
    },
  })
  window.addEventListener("quack", e => {
    const bytes = Uint8Array.from(atob(e.detail), c => c.charCodeAt(0))
    const packet = JSON.parse(decoder.decode(bytes))
    if (packet.theme) {
      for (const [name, value] of Object.entries(packet.theme))
        document.documentElement.style.setProperty("--quack-" + name, value)
    } else {
      for (const fn of listeners) fn(packet.payload)
    }
  })
  window.addEventListener("DOMContentLoaded", () => send("ready"), { once: true })
})()
