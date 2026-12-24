import { describe, expect, it } from "vitest";
import { parseSSE, readSSE } from "../src/lib/sse";

describe("sse", () => {
  it("splits events and keeps the rest", () => {
    const r = parseSSE('event: snapshot\ndata: {"a":1}\n\n: ping\n\nevent: error\ndata: x');
    expect(r.events).toEqual([{ event: "snapshot", data: '{"a":1}' }]);
    expect(r.rest).toBe("event: error\ndata: x");
  });
  it("joins data lines and handles CRLF", () => {
    expect(parseSSE("data: a\r\ndata: b\r\n\r\n").events).toEqual([{ event: "message", data: "a\nb" }]);
  });
  it("reads a stream cut at odd places", async () => {
    const text = 'event: snapshot\ndata: {"n":1}\n\nevent: snapshot\ndata: {"n":2}\n\n';
    const bytes = new TextEncoder().encode(text);
    const body = new ReadableStream<Uint8Array>({
      start(c) {
        for (let i = 0; i < bytes.length; i += 7) c.enqueue(bytes.slice(i, i + 7));
        c.close();
      },
    });
    const got: string[] = [];
    await readSSE(body, (e) => got.push(e.data));
    expect(got).toEqual(['{"n":1}', '{"n":2}']);
  });
});
