// Server-sent events over fetch: EventSource can't send the token header.

export interface SSEvent {
  event: string;
  data: string;
}

/** parseSSE takes what has arrived so far and returns the complete events
 * and the unfinished rest. */
export function parseSSE(buf: string): { events: SSEvent[]; rest: string } {
  const events: SSEvent[] = [];
  buf = buf.replace(/\r\n/g, "\n");
  let end: number;
  while ((end = buf.indexOf("\n\n")) >= 0) {
    const block = buf.slice(0, end);
    buf = buf.slice(end + 2);
    let event = "message";
    const data: string[] = [];
    for (const line of block.split("\n")) {
      if (line === "" || line.startsWith(":")) continue;
      const i = line.indexOf(":");
      const field = i < 0 ? line : line.slice(0, i);
      let value = i < 0 ? "" : line.slice(i + 1);
      if (value.startsWith(" ")) value = value.slice(1);
      if (field === "event") event = value;
      else if (field === "data") data.push(value);
    }
    if (data.length) events.push({ event, data: data.join("\n") });
  }
  return { events, rest: buf };
}

/** readSSE calls onEvent for each event until the stream ends or signal aborts. */
export async function readSSE(body: ReadableStream<Uint8Array>, onEvent: (e: SSEvent) => void): Promise<void> {
  const reader = body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return;
    buf += dec.decode(value, { stream: true });
    const { events, rest } = parseSSE(buf);
    buf = rest;
    events.forEach(onEvent);
  }
}
