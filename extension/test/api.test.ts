import { describe, expect, it } from "vitest";
import { Api, ApiError } from "../src/lib/api";

function fakeFetch(status: number, body: unknown, seen: any[] = []) {
  return (async (url: string, init: RequestInit) => {
    seen.push({ url, init });
    return new Response(typeof body === "string" ? body : JSON.stringify(body), { status });
  }) as unknown as typeof fetch;
}

describe("api client", () => {
  it("sends the token and JSON", async () => {
    const seen: any[] = [];
    const api = new Api("pvt_x", fakeFetch(200, { done: false, token: "t" }, seen));
    const r = await api.down("shop/a", true);
    expect(r.token).toBe("t");
    expect(seen[0].url).toBe("https://preview.localhost/api/previews/shop/a/down");
    expect(seen[0].init.headers.Authorization).toBe("Bearer pvt_x");
    expect(JSON.parse(seen[0].init.body)).toEqual({ volumes: true });
  });
  it("turns errors into ApiError with the status", async () => {
    const api = new Api(undefined, fakeFetch(401, { error: "not paired" }));
    await expect(api.snapshot()).rejects.toMatchObject({ status: 401, message: "not paired" });
  });
  it("says when the API can't be reached", async () => {
    const api = new Api("t", (async () => { throw new TypeError("Failed to fetch"); }) as unknown as typeof fetch);
    const e = await api.snapshot().catch((e) => e);
    expect(e).toBeInstanceOf(ApiError);
    expect(e.status).toBe(0);
    expect(e.message).toContain("preview.localhost");
  });
});
