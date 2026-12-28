/** s cut to max characters in the middle ("notifications.br…ion.localhost"). */
export function middle(s: string, max: number): string {
  if (s.length <= max || max < 5) return s
  const keep = max - 1
  const head = Math.ceil(keep / 2)
  return s.slice(0, head) + "…" + s.slice(s.length - (keep - head))
}
