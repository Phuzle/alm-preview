// A state word from the API (a preview's, a service's or a container's)
// as a pill: one tone and one word. Colour means state only
// (docs/ui-conventions.md): green is fine, grey is resting, amber needs a
// look, red is broken.

export type Tone = "ok" | "idle" | "warn" | "bad"

export interface Pill {
  tone: Tone
  word: string
  detail: string // the API's own words when they say more ("partial (2/3 running)")
}

export function pillFor(state: string | undefined | null): Pill {
  const s = (state ?? "").trim().toLowerCase()
  const pill = (tone: Tone, word: string): Pill => ({ tone, word, detail: /[(,]/.test(s) ? (state ?? "").trim() : "" })
  if (s === "" || s === "not known") return { tone: "idle", word: "Not known", detail: "" }
  if (s.startsWith("failed") || s === "dead") return pill("bad", "Broken")
  if (s.startsWith("unhealthy") || s.includes(", unhealthy")) return pill("bad", "Unhealthy")
  if (s === "missing" || s === "no container") return pill("bad", "Missing")
  if (s === "sleeping (waking)") return pill("warn", "Waking")
  if (s.startsWith("starting") || s.includes(", starting")) return pill("warn", "Starting")
  if (s.startsWith("partial")) return pill("warn", "Partial")
  if (s.startsWith("restarting")) return pill("warn", "Restarting")
  if (s === "healthy" || s.includes(", healthy")) return pill("ok", "Healthy")
  if (s.startsWith("running")) return pill("ok", "Running")
  if (s.startsWith("sleeping")) return pill("idle", "Asleep")
  if (s === "done") return pill("ok", "Done") // a one-shot job the latest up ran to the end
  if (s === "stopped" || s === "exited") return pill("idle", "Stopped")
  if (s.startsWith("down")) return pill("idle", "Down")
  if (s === "no containers") return pill("idle", "No containers")
  if (s === "created") return pill("idle", "Created")
  return { tone: "idle", word: s.charAt(0).toUpperCase() + s.slice(1), detail: "" }
}
