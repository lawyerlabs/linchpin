import { describe, it, expect, vi, beforeEach } from "vitest";
import { api } from "#lib/api.ts";
import { HttpError, StreamError } from "#lib/errors.ts";

const mockFetch = vi.fn();
vi.stubGlobal("fetch", mockFetch);

/** A text/event-stream response whose body arrives in the given chunks. */
function sseResponse(chunks: string[]) {
  const encoder = new TextEncoder();
  return {
    ok: true,
    status: 200,
    headers: new Headers({ "Content-Type": "text/event-stream" }),
    body: new ReadableStream<Uint8Array>({
      start(controller) {
        for (const c of chunks) controller.enqueue(encoder.encode(c));
        controller.close();
      },
    }),
  };
}

const request = { message: "hi", history: [], page_context: "dashboard" };

describe("api.streamAIChat", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.clearTokens();
  });

  it("streams deltas and returns the done reply", async () => {
    mockFetch.mockResolvedValueOnce(
      sseResponse([
        'event: delta\ndata: {"text":"You have "}\n\n',
        // one event split across reads
        'event: delta\ndata: {"te',
        'xt":"3 invoices."}\n\n',
        'event: done\ndata: {"text":"You have 3 invoices.","navigate":{"path":"/invoices","label":"Invoices"}}\n\n',
      ]),
    );
    api.setTokens("token", "refresh");
    const deltas: string[] = [];
    const controller = new AbortController();

    const reply = await api.streamAIChat("t1", request, {
      onDelta: (t) => deltas.push(t),
      signal: controller.signal,
    });

    expect(deltas).toEqual(["You have ", "3 invoices."]);
    expect(reply.text).toBe("You have 3 invoices.");
    expect(reply.navigate?.path).toBe("/invoices");
    expect(mockFetch).toHaveBeenCalledWith(
      expect.stringContaining("/api/v1/tenants/t1/ai/chat"),
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify(request),
        signal: controller.signal,
        headers: expect.objectContaining({
          Accept: "text/event-stream",
          "Content-Type": "application/json",
          Authorization: "Bearer token",
        }),
      }),
    );
  });

  it("throws StreamError with the server message on an error event", async () => {
    mockFetch.mockResolvedValueOnce(
      sseResponse([
        'event: delta\ndata: {"text":"partial"}\n\n',
        'event: error\ndata: {"message":"The assistant could not answer. Try again."}\n\n',
      ]),
    );

    const err = await api
      .streamAIChat("t1", request, { onDelta: vi.fn() })
      .catch((e) => e);

    expect(err).toBeInstanceOf(StreamError);
    expect(err.message).toBe("The assistant could not answer. Try again.");
  });

  it("throws when the stream ends without done", async () => {
    mockFetch.mockResolvedValueOnce(
      sseResponse(['event: delta\ndata: {"text":"partial"}\n\n']),
    );

    await expect(
      api.streamAIChat("t1", request, { onDelta: vi.fn() }),
    ).rejects.toBeInstanceOf(StreamError);
  });

  it.each([400, 403, 413, 501])(
    "throws HttpError with status %i for a JSON error response",
    async (status) => {
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status,
        headers: new Headers({ "Content-Type": "application/json" }),
        json: async () => ({ error: "server says no" }),
      });

      const err = await api
        .streamAIChat("t1", request, { onDelta: vi.fn() })
        .catch((e) => e);

      expect(err).toBeInstanceOf(HttpError);
      expect(err.status).toBe(status);
      expect(err.message).toBe("server says no");
    },
  );

  it("accepts a plain JSON reply from a server that does not stream", async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      headers: new Headers({ "Content-Type": "application/json" }),
      json: async () => ({ text: "whole reply" }),
    });
    const onDelta = vi.fn();

    const reply = await api.streamAIChat("t1", request, { onDelta });

    expect(reply.text).toBe("whole reply");
    expect(onDelta).toHaveBeenCalledWith("whole reply");
  });

  it("refreshes the token once on 401 and retries", async () => {
    api.setTokens("expired", "refresh");
    mockFetch
      .mockResolvedValueOnce({ ok: false, status: 401, json: async () => ({}) })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ access_token: "fresh" }),
      })
      .mockResolvedValueOnce(
        sseResponse(['event: done\ndata: {"text":"ok"}\n\n']),
      );

    const reply = await api.streamAIChat("t1", request, { onDelta: vi.fn() });

    expect(reply.text).toBe("ok");
    expect(mockFetch).toHaveBeenNthCalledWith(
      3,
      expect.stringContaining("/ai/chat"),
      expect.objectContaining({
        headers: expect.objectContaining({ Authorization: "Bearer fresh" }),
      }),
    );
  });
});

describe("api assistant module client", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.clearTokens();
    api.setTokens("token", "refresh");
  });

  it("streams module chat turns to the assistant module path", async () => {
    mockFetch.mockResolvedValueOnce(
      sseResponse(['event: done\ndata: {"text":"ok","conversation_id":"c1"}\n\n']),
    );

    const reply = await api.streamAssistantChat("t1", { ...request, agent: "matter" }, { onDelta: vi.fn() });

    expect(reply.conversation_id).toBe("c1");
    expect(mockFetch).toHaveBeenCalledWith(
      expect.stringContaining("/api/v1/tenants/t1/modules/assistant/chat"),
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("lists, opens and deletes module conversations", async () => {
    mockFetch
      .mockResolvedValueOnce({ ok: true, status: 200, headers: new Headers({ "Content-Type": "application/json" }), json: async () => [] })
      .mockResolvedValueOnce({ ok: true, status: 200, headers: new Headers({ "Content-Type": "application/json" }), json: async () => [] })
      .mockResolvedValueOnce({ ok: true, status: 204, headers: new Headers({}), json: async () => ({}) });

    await api.listAssistantConversations("t1");
    await api.getAssistantConversation("t1", "c1");
    await api.deleteAssistantConversation("t1", "c1");

    const urls = mockFetch.mock.calls.map(([url]) => String(url));
    expect(urls[0]).toContain("/api/v1/tenants/t1/modules/assistant/conversations");
    expect(urls[1]).toContain("/api/v1/tenants/t1/modules/assistant/conversations/c1");
    expect(urls[2]).toContain("/api/v1/tenants/t1/modules/assistant/conversations/c1");
    expect(mockFetch.mock.calls[2][1]).toMatchObject({ method: "DELETE" });
  });

  it("surfaces a 503 from Product Feedback as HttpError", async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 503,
      headers: new Headers({ "Content-Type": "application/json" }),
      json: async () => ({ error: "Product Feedback is unavailable" }),
    });

    const err = await api
      .streamAssistantChat("t1", { ...request, agent: "feedback", send_feedback: true }, { onDelta: vi.fn() })
      .catch((e) => e);

    expect(err).toBeInstanceOf(HttpError);
    expect(err.status).toBe(503);
    expect(err.message).toBe("Product Feedback is unavailable");
  });
});
