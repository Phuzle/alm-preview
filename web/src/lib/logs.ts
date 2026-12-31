// The log view's buffer: merged lines of every service, sorted by time,
// at most MAX_LINES kept, resumable after a reconnect. Pure logic, tested
// with `bun test`.
import type { LogEvent } from "./api-types"

export const START_LINES = 500
export const MAX_LINES = 2000

export interface Line {
  id: number
  service: string
  time: string // RFC 3339 from Docker ("" when it had none)
  key: string // timeKey(time), for ordering
  text: string
  error: boolean
  note?: string // a line of our own: "Reconnected…"
}

// Errors are guessed from words, not from stderr (most programs log
// everything there). "0 errors" or "no errors" isn't one.
const errorWord = /\b(error|errors|err|fatal|panic|exception|traceback|failed|failure|crit(ical)?|unhandled|refused|denied|segfault|oom|killed)\b/i
const noError = /\b(0|no|zero|without)\s+(errors?|failures?)\b/i

// A structured line says its own level ("level":"info", level=warn,
// "severity_text":"INFO"); then that decides, not the words in it.
const levelField = /["']?\b(?:level|lvl|severity|severity_text|log\.level)["']?\s*[:=]\s*["']?([A-Za-z]+)/i
const errorLevel = /^(err|error|fatal|panic|crit|critical|alert|emerg|emergency)$/i

export function isErrorLine(text: string): boolean {
  const level = levelField.exec(text)
  if (level) return errorLevel.test(level[1])
  return errorWord.test(text.replace(noError, ""))
}

/** A sortable key for Docker's RFC 3339 times, whose fractions vary in length. */
export function timeKey(t: string): string {
  const m = /^(.*T\d\d:\d\d:\d\d)(?:\.(\d+))?(.*)$/.exec(t)
  if (!m) return t
  return `${m[1]}.${(m[2] ?? "").padEnd(9, "0")}${m[3]}`
}

/** Parses newline-separated JSON from a chunked answer, keeping the rest. */
export function splitNDJSON(buffer: string): { events: LogEvent[]; rest: string } {
  const parts = buffer.split("\n")
  const rest = parts.pop() ?? ""
  const events: LogEvent[] = []
  for (const p of parts) {
    if (!p.trim()) continue
    try {
      events.push(JSON.parse(p) as LogEvent)
    } catch {
      // a broken line is dropped, not shown as text we can't trust
    }
  }
  return { events, rest }
}

export class LogBuffer {
  lines: Line[] = []
  private nextId = 1
  /** Lines at the newest time, to drop the repeats a resume sends. */
  private atLast = new Set<string>()
  lastTime = "" // timeKey of the newest line
  lastRaw = "" // its time as Docker wrote it, for ?since=
  dropped = 0 // lines dropped off the top to stay at MAX_LINES
  /** Error lines per service since the buffer began; dropping old lines
   * keeps them counted. A new object on each change. */
  errorsBy: Record<string, number> = {}

  private max: number
  constructor(max = MAX_LINES) {
    this.max = max
  }

  /** Adds one line from the stream; false when it was a repeat. */
  add(ev: LogEvent): boolean {
    const service = ev.s ?? ""
    const time = timeKey(ev.t ?? "")
    const text = ev.m ?? ""
    const key = `${service}\u0000${text}`
    if (time && this.lastTime) {
      if (time < this.lastTime) {
        // older than what we have: only a repeat if a resume sent it
        if (this.resuming) return false
      } else if (time === this.lastTime && this.atLast.has(key)) {
        return false
      }
    }
    const line: Line = { id: this.nextId++, service, time: ev.t ?? "", key: time, text, error: isErrorLine(text) }
    // Keep time order: services' backlogs arrive one after another.
    let i = this.lines.length
    if (time) {
      while (i > 0 && this.lines[i - 1].key > time) i--
    }
    this.lines.splice(i, 0, line)
    if (line.error) this.errorsBy = { ...this.errorsBy, [service]: (this.errorsBy[service] ?? 0) + 1 }
    if (time > this.lastTime) {
      this.lastTime = time
      this.lastRaw = ev.t ?? ""
      this.atLast = new Set([key])
    } else if (time === this.lastTime) {
      this.atLast.add(key)
    }
    this.trim()
    return true
  }

  private resuming = false

  /** Marks a reconnect: lines older than the last one are repeats. */
  resume(note: string) {
    this.resuming = true
    this.lines.push({ id: this.nextId++, service: "", time: this.lastRaw, key: this.lastTime, text: "", error: false, note })
    this.trim()
  }

  private trim() {
    const over = this.lines.length - this.max
    if (over > 0) {
      this.lines.splice(0, over)
      this.dropped += over
    }
  }

  clear() {
    this.lines = []
    this.atLast.clear()
    this.lastTime = ""
    this.lastRaw = ""
    this.dropped = 0
    this.errorsBy = {}
    this.resuming = false
  }
}

export interface LogFilter {
  svc: string[] // empty: all
  q: string
  errors: boolean
}

export function filterLines(lines: Line[], f: LogFilter): Line[] {
  const q = f.q.trim().toLowerCase()
  return lines.filter((l) => {
    if (l.note) return true
    if (f.svc.length && !f.svc.includes(l.service)) return false
    if (f.errors && !l.error) return false
    if (q && !l.text.toLowerCase().includes(q) && !l.service.toLowerCase().includes(q)) return false
    return true
  })
}

/** A stable colour per service name, from a short palette (literal class
 * names, so Tailwind finds them). */
const palette = [
  "text-sky-700 dark:text-sky-300",
  "text-violet-700 dark:text-violet-300",
  "text-amber-700 dark:text-amber-300",
  "text-pink-700 dark:text-pink-300",
  "text-emerald-700 dark:text-emerald-300",
  "text-orange-700 dark:text-orange-300",
  "text-cyan-700 dark:text-cyan-300",
  "text-lime-700 dark:text-lime-300",
]
export function serviceColor(name: string, services: string[]): string {
  return palette[Math.max(0, services.indexOf(name)) % palette.length]
}

export function formatTime(t: string): string {
  if (!t) return ""
  const d = new Date(t)
  if (Number.isNaN(d.getTime())) return ""
  return d.toLocaleTimeString(undefined, { hour12: false })
}
