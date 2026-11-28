// Types and fetch helpers for the Go backend (proxied at /api by next.config.ts).

export type RepoStatus = "queued" | "cloning" | "scanning" | "writing" | "overview" | "ready" | "error";

export interface LangStat {
  lang: string;
  files: number;
  bytes: number;
}

export interface NoteInfo {
  path: string;
  title: string;
  summary?: string;
  kind: "overview" | "index" | "tree" | "module";
  covers?: string[];
  files?: number;
  status: "pending" | "writing" | "done" | "failed";
}

export interface RepoMeta {
  id: string;
  owner: string;
  name: string;
  fullName: string;
  url: string;
  branch?: string;
  commit?: string;
  description?: string;
  stars?: number;
  language?: string;
  status: RepoStatus;
  error?: string;
  model: string;
  createdAt: string;
  updatedAt: string;
  completedAt?: string;
  stats: {
    files: number;
    analyzed: number;
    skipped: number;
    bytes: number;
    analyzedBytes: number;
    lines: number;
    languages: LangStat[] | null;
  };
  progress: { notesTotal: number; notesDone: number };
  notes: NoteInfo[] | null;
  suggestedQuestions?: string[] | null;
  usage: { inputTokens: number; outputTokens: number; cacheReadTokens: number; cacheWriteTokens: number };
  log: { at: string; message: string }[] | null;
}

export interface Health {
  ok: boolean;
  model: string;
  apiKeyConfigured: boolean;
  memoryDir: string;
}

export interface Part {
  type: "text" | "thinking" | "tool";
  text?: string;
  toolId?: string;
  tool?: string;
  input?: Record<string, unknown>;
  summary?: string;
  isError?: boolean;
  running?: boolean;
  step?: number;
}

export interface ChatMessage {
  role: "user" | "assistant";
  parts: Part[];
  createdAt: string;
  error?: string;
  pending?: boolean;
}

export interface ChatSummary {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  turns: number;
}

export interface ChatSession {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  commit: string;
  messages: ChatMessage[] | null;
}

export type ChatEvent =
  | { type: "chat"; chatId: string }
  | { type: "step"; step: number }
  | { type: "step_reset"; step: number }
  | { type: "thinking"; text: string }
  | { type: "text"; text: string }
  | { type: "tool_start"; id: string; name: string; input: Record<string, unknown> }
  | { type: "tool_end"; id: string; summary: string; isError: boolean }
  | { type: "done"; chatId: string; title: string; message: ChatMessage }
  | { type: "error"; message: string };

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      ...init,
      headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
      cache: "no-store",
    });
  } catch {
    throw new ApiError("Can't reach the backend. Start it with `go run .` in the backend folder.", 0);
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let body: unknown = undefined;
  try {
    body = text ? JSON.parse(text) : undefined;
  } catch {
    // Non-JSON usually means the proxy couldn't reach the backend.
  }
  if (!res.ok) {
    const msg =
      (body as { error?: string } | undefined)?.error ??
      (res.status >= 500 ? "Can't reach the backend. Start it with `go run .` in the backend folder." : `Request failed (${res.status}).`);
    throw new ApiError(msg, res.status);
  }
  return body as T;
}

export const repoPath = (owner: string, name: string) =>
  `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(name)}`;

export function encodePath(p: string) {
  return p.split("/").map(encodeURIComponent).join("/");
}

/** Reads a newline-delimited JSON stream and yields each event. */
export async function* readEvents(res: Response): AsyncGenerator<ChatEvent> {
  if (!res.body) return;
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let nl: number;
    while ((nl = buffer.indexOf("\n")) >= 0) {
      const line = buffer.slice(0, nl).trim();
      buffer = buffer.slice(nl + 1);
      if (line) yield JSON.parse(line) as ChatEvent;
    }
  }
  const rest = buffer.trim();
  if (rest) yield JSON.parse(rest) as ChatEvent;
}

export const isBusy = (s: RepoStatus) => s !== "ready" && s !== "error";

export function timeAgo(iso?: string) {
  if (!iso) return "";
  const diff = (Date.now() - new Date(iso).getTime()) / 1000;
  if (diff < 45) return "just now";
  if (diff < 3600) return `${Math.round(diff / 60)} min ago`;
  if (diff < 86400) return `${Math.round(diff / 3600)} h ago`;
  if (diff < 86400 * 30) return `${Math.round(diff / 86400)} d ago`;
  return new Date(iso).toLocaleDateString();
}

export const fmt = (n: number) => n.toLocaleString("en-US");

export function fmtBytes(n: number) {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}

export function fmtTokens(n: number) {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1000) return `${Math.round(n / 1000)}k`;
  return String(n);
}
