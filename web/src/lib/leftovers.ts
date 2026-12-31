// Leftover containers (T-20): what the preview page's line and Doctor's
// button say, and what the confirm lists. Pure, tested with `bun test`.

export interface LeftoverItem {
  container: string
  why?: string // "exited 1", "not started by the latest up"; Doctor's rows don't carry it
}

/** "1 leftover container", "2 leftover containers". */
export const leftoverCount = (n: number) => (n === 1 ? "1 leftover container" : `${n} leftover containers`)

/** The confirm: names each container and says what stays. */
export function leftoverText(id: string, items: LeftoverItem[]): { title: string; body: string; button: string } {
  const one = items.length === 1
  const why = one ? whySentence(items[0].why) : ""
  return {
    title: one ? `Remove ${items[0].container}?` : `Remove ${items.length} leftover containers?`,
    body: `${why}${one ? "This container" : "These containers"} of ${id} ${one ? "is" : "are"} removed with docker rm, and ${one ? "its" : "their"} logs go with ${one ? "it" : "them"}. Named volumes and images stay; anonymous volumes stay on disk but nothing uses them any more. If ${one ? "its service is" : "their services are"} still in the compose files, the next up makes ${one ? "it" : "them"} again.`,
    button: one ? "Remove container" : `Remove ${items.length} containers`,
  }
}

/** Why one container is left over, as a sentence ending in a space. */
function whySentence(why?: string): string {
  if (!why) return ""
  if (why.startsWith("exited")) return `It ${why}. `
  if (why === "not started by the latest up") return "The latest up didn't start it. "
  return `Docker says it's ${why}. `
}

/** The preview page's line: "2 leftover containers: a (exited 1), b (…)". */
export function leftoverLine(items: LeftoverItem[]): string {
  return `${leftoverCount(items.length)}: ${items.map((l) => (l.why ? `${l.container} (${l.why})` : l.container)).join(", ")}`
}

/** Whether the service row's container is a leftover. */
export const isLeftover = (items: LeftoverItem[] | undefined, container: string | undefined) =>
  !!container && (items ?? []).some((l) => l.container === container)
