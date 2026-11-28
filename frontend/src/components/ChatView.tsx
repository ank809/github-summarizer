"use client";

import Link from "next/link";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import {
  api,
  encodePath,
  fmt,
  readEvents,
  repoPath,
  timeAgo,
  type ChatMessage,
  type ChatSession,
  type ChatSummary,
  type NoteInfo,
  type Part,
  type RepoMeta,
} from "@/lib/api";
import { Drawer } from "./Drawer";
import {
  ArrowLeft,
  ChatIcon,
  ChevronIcon,
  ExternalIcon,
  FileIcon,
  FolderIcon,
  ListIcon,
  MapIcon,
  MenuIcon,
  NoteIcon,
  PlusIcon,
  RefreshIcon,
  SearchIcon,
  SendIcon,
  SparkIcon,
  StopIcon,
  TrashIcon,
  TreeIcon,
} from "./Icons";
import { Markdown, type Citation } from "./Markdown";

type Panel = { kind: "note"; path: string; title: string } | { kind: "source"; path: string; start?: number; end?: number };

interface Props {
  meta: RepoMeta;
  onReadAgain: () => void;
}

export function ChatView({ meta, onReadAgain }: Props) {
  const base = repoPath(meta.owner, meta.name);
  const [chats, setChats] = useState<ChatSummary[]>([]);
  const [chatId, setChatId] = useState<string | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [loadingChat, setLoadingChat] = useState(false);
  const [draft, setDraft] = useState("");
  const [streaming, setStreaming] = useState(false);
  const [panel, setPanel] = useState<Panel | null>(null);
  const [navOpen, setNavOpen] = useState(false);
  const abortRef = useRef<AbortController | null>(null);
  const threadRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  const refreshChats = useCallback(async () => {
    try {
      setChats(await api<ChatSummary[]>(`${base}/chats`));
    } catch {
      /* the list is a convenience; the chat still works */
    }
  }, [base]);

  const setUrlChat = (id: string | null) => {
    const url = new URL(window.location.href);
    if (id) url.searchParams.set("chat", id);
    else url.searchParams.delete("chat");
    window.history.replaceState(null, "", url);
  };

  const openChat = useCallback(
    async (id: string) => {
      abortRef.current?.abort();
      setLoadingChat(true);
      setNavOpen(false);
      try {
        const sess = await api<ChatSession>(`${base}/chats/${id}`);
        setChatId(sess.id);
        setMessages(sess.messages ?? []);
        setUrlChat(sess.id);
        stickRef.current = true;
      } catch {
        setChatId(null);
        setMessages([]);
        setUrlChat(null);
      } finally {
        setLoadingChat(false);
      }
    },
    [base],
  );

  useEffect(() => {
    refreshChats();
    const initial = new URL(window.location.href).searchParams.get("chat");
    if (initial) openChat(initial);
  }, [refreshChats, openChat]);

  useEffect(() => () => abortRef.current?.abort(), []);

  // Keep the newest content in view unless the reader has scrolled up.
  useLayoutEffect(() => {
    const el = threadRef.current;
    if (el && stickRef.current) el.scrollTop = el.scrollHeight;
  }, [messages]);

  const onScroll = () => {
    const el = threadRef.current;
    if (el) stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 120;
  };

  const newChat = () => {
    abortRef.current?.abort();
    setChatId(null);
    setMessages([]);
    setUrlChat(null);
    setNavOpen(false);
    inputRef.current?.focus();
  };

  const deleteChat = async (id: string) => {
    if (!window.confirm("Delete this conversation?")) return;
    try {
      await api<void>(`${base}/chats/${id}`, { method: "DELETE" });
      if (id === chatId) newChat();
      refreshChats();
    } catch (err) {
      window.alert((err as Error).message);
    }
  };

  const updateLast = (fn: (m: ChatMessage) => ChatMessage) =>
    setMessages((ms) => (ms.length ? [...ms.slice(0, -1), fn(ms[ms.length - 1])] : ms));

  async function ask(question: string) {
    const q = question.trim();
    if (!q || streaming) return;
    setDraft("");
    stickRef.current = true;
    const now = new Date().toISOString();
    setMessages((ms) => [
      ...ms,
      { role: "user", parts: [{ type: "text", text: q }], createdAt: now },
      { role: "assistant", parts: [], createdAt: now, pending: true },
    ]);
    setStreaming(true);
    const controller = new AbortController();
    abortRef.current = controller;

    // Buffer deltas and apply them once per frame.
    let queue: ((parts: Part[]) => Part[])[] = [];
    let frame = 0;
    const flush = () => {
      frame = 0;
      const ops = queue;
      queue = [];
      if (ops.length) updateLast((m) => ({ ...m, parts: ops.reduce((p, op) => op(p), m.parts) }));
    };
    const push = (op: (parts: Part[]) => Part[]) => {
      queue.push(op);
      if (!frame) frame = requestAnimationFrame(flush);
    };
    let step = 0;

    try {
      const res = await fetch(`/api${base}/chat`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ chatId, message: q }),
        signal: controller.signal,
      });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.error ?? `The backend answered with ${res.status}.`);
      }
      for await (const ev of readEvents(res)) {
        switch (ev.type) {
          case "chat":
            if (ev.chatId !== chatId) {
              setChatId(ev.chatId);
              setUrlChat(ev.chatId);
            }
            break;
          case "step":
            step = ev.step;
            break;
          case "step_reset":
            push((p) => p.filter((x) => x.step !== ev.step));
            break;
          case "thinking":
          case "text": {
            const kind = ev.type;
            const s = step;
            push((p) => {
              const last = p[p.length - 1];
              if (last && last.type === kind && last.step === s) {
                return [...p.slice(0, -1), { ...last, text: (last.text ?? "") + ev.text }];
              }
              return [...p, { type: kind, text: ev.text, step: s }];
            });
            break;
          }
          case "tool_start": {
            const s = step;
            push((p) => [...p, { type: "tool", toolId: ev.id, tool: ev.name, input: ev.input, running: true, step: s }]);
            break;
          }
          case "tool_end":
            push((p) => p.map((x) => (x.toolId === ev.id ? { ...x, running: false, summary: ev.summary, isError: ev.isError } : x)));
            break;
          case "done":
            if (frame) cancelAnimationFrame(frame);
            queue = [];
            updateLast(() => ({ ...ev.message, pending: false }));
            refreshChats();
            break;
          case "error":
            flush();
            updateLast((m) => ({ ...m, pending: false, error: ev.message }));
            break;
        }
      }
    } catch (err) {
      flush();
      const aborted = (err as Error).name === "AbortError";
      updateLast((m) => ({
        ...m,
        pending: false,
        error: aborted ? "Stopped. This question wasn't saved to the conversation." : (err as Error).message,
      }));
    } finally {
      if (frame) {
        cancelAnimationFrame(frame);
        flush();
      }
      updateLast((m) => (m.pending ? { ...m, pending: false } : m));
      setStreaming(false);
      abortRef.current = null;
    }
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      ask(draft);
    }
  };

  // Grow the composer with its content.
  useLayoutEffect(() => {
    const el = inputRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 192)}px`;
  }, [draft]);

  const notes = meta.notes ?? [];
  const fixed = notes.filter((n) => n.kind !== "module");
  const modules = notes.filter((n) => n.kind === "module");
  const openNote = (n: Pick<NoteInfo, "path" | "title">) => {
    setPanel({ kind: "note", path: n.path, title: n.title });
    setNavOpen(false);
  };
  // A reference to a memory note (OVERVIEW.md, modules/x.md) opens the note, not the source.
  const onCite = useCallback(
    (c: Citation) => {
      const note = meta.notes?.find((n) => n.path === c.path);
      setPanel(note ? { kind: "note", path: note.path, title: note.title } : { kind: "source", ...c });
    },
    [meta.notes],
  );
  const closePanel = useCallback(() => setPanel(null), []);
  const activeNote = panel?.kind === "note" ? panel.path : null;
  const title = chats.find((c) => c.id === chatId)?.title;

  return (
    <div className={`workspace ${navOpen ? "nav-open" : ""}`}>
      {navOpen && <div className="scrim" onClick={() => setNavOpen(false)} aria-hidden />}
      <aside className="sidebar" aria-label="Repository">
        <div className="sidebar-repo">
          <Link href="/" className="back-link">
            <ArrowLeft /> Library
          </Link>
          <h1 className="sidebar-title">
            <span>{meta.owner}/</span>
            {meta.name}
          </h1>
          {meta.description && <p className="sidebar-desc">{meta.description}</p>}
          <ul className="sidebar-facts">
            <li>{fmt(meta.stats.files)} files</li>
            {meta.commit && <li>commit {meta.commit.slice(0, 7)}</li>}
            <li>
              <a href={meta.url} target="_blank" rel="noreferrer">
                GitHub <ExternalIcon width={11} height={11} />
              </a>
            </li>
          </ul>
        </div>

        <nav aria-label="Conversations">
          <div className="sidebar-section-head">
            <h2 className="sidebar-heading">Conversations</h2>
            <button type="button" className="btn btn-quiet btn-small" onClick={newChat}>
              <PlusIcon width={13} height={13} /> New
            </button>
          </div>
          {chats.length === 0 ? (
            <p className="sidebar-desc" style={{ padding: "0.2rem 0.55rem" }}>
              Questions you ask are saved here.
            </p>
          ) : (
            <ul className="nav-list">
              {chats.map((c) => (
                <li key={c.id} style={{ display: "flex", alignItems: "center" }}>
                  <button
                    type="button"
                    className={`nav-item ${c.id === chatId ? "is-active" : ""}`}
                    onClick={() => openChat(c.id)}
                    title={c.title}
                  >
                    <span className="nav-item-icon">
                      <ChatIcon />
                    </span>
                    <span className="nav-item-label">{c.title || "Untitled"}</span>
                    <span className="nav-item-meta">{timeAgo(c.updatedAt)}</span>
                  </button>
                  <button type="button" className="icon-btn" onClick={() => deleteChat(c.id)} aria-label={`Delete conversation ${c.title}`}>
                    <TrashIcon width={13} height={13} />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </nav>

        <nav aria-label="Memory">
          <div className="sidebar-section-head">
            <h2 className="sidebar-heading">Memory</h2>
          </div>
          <ul className="nav-list">
            {fixed.map((n) => (
              <li key={n.path}>
                <button type="button" className={`nav-item ${activeNote === n.path ? "is-active" : ""}`} onClick={() => openNote(n)}>
                  <span className="nav-item-icon">{n.kind === "overview" ? <MapIcon /> : n.kind === "index" ? <ListIcon /> : <TreeIcon />}</span>
                  <span className="nav-item-label">{n.title}</span>
                </button>
              </li>
            ))}
          </ul>
          {modules.length > 0 && (
            <details className="nav-group" open={modules.length <= 12}>
              <summary>
                <ChevronIcon className="chev" width={12} height={12} />
                <span className="nav-item-label">Module notes</span>
                <span className="nav-item-meta">{modules.length}</span>
              </summary>
              <ul className="nav-list">
                {modules.map((n) => (
                  <li key={n.path}>
                    <button
                      type="button"
                      className={`nav-item is-mono ${activeNote === n.path ? "is-active" : ""}`}
                      onClick={() => openNote(n)}
                      title={n.summary || n.title}
                    >
                      <span className="nav-item-icon">
                        <FolderIcon width={14} height={14} />
                      </span>
                      <span className="nav-item-label">{n.title}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </details>
          )}
        </nav>

        <div className="sidebar-foot">
          <span>
            Saved in <code>memory/{meta.id}/</code>
          </span>
          <button type="button" className="btn btn-small" onClick={onReadAgain}>
            <RefreshIcon width={13} height={13} /> Read again from the latest commit
          </button>
        </div>
      </aside>

      <section className="main" aria-label="Chat">
        <header className="main-bar">
          <button type="button" className="icon-btn menu-btn" onClick={() => setNavOpen(true)} aria-label="Open sidebar">
            <MenuIcon />
          </button>
          <div className="main-bar-title">{chatId ? title ?? "Conversation" : "New conversation"}</div>
          {chatId && (
            <button type="button" className="btn btn-quiet btn-small" onClick={newChat}>
              <PlusIcon width={13} height={13} /> New conversation
            </button>
          )}
        </header>

        <div className="thread" ref={threadRef} onScroll={onScroll}>
          <div className="thread-inner">
            {loadingChat ? (
              <div>
                <div className="skeleton-line" style={{ width: "55%" }} />
                <div className="skeleton-line" style={{ width: "80%" }} />
              </div>
            ) : messages.length === 0 ? (
              <EmptyState meta={meta} onAsk={ask} />
            ) : (
              <Turns messages={messages} onCite={onCite} onOpenNote={openNote} />
            )}
          </div>
        </div>

        <div className="composer-wrap">
          <form
            className="composer"
            onSubmit={(e) => {
              e.preventDefault();
              ask(draft);
            }}
          >
            <label htmlFor="composer" className="visually-hidden">
              Ask a question about {meta.fullName}
            </label>
            <textarea
              id="composer"
              ref={inputRef}
              rows={1}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={onKeyDown}
              placeholder={`Ask about ${meta.fullName}`}
              autoFocus
            />
            {streaming ? (
              <button type="button" className="btn" onClick={() => abortRef.current?.abort()}>
                <StopIcon width={12} height={12} /> Stop
              </button>
            ) : (
              <button type="submit" className="btn btn-primary" disabled={!draft.trim()}>
                <SendIcon width={14} height={14} /> Ask
              </button>
            )}
          </form>
          <p className="composer-hint">Enter to send, Shift+Enter for a new line. Click a file reference in an answer to open the source.</p>
        </div>
      </section>

      {panel && (
        <PanelView
          key={`${panel.kind}:${panel.path}:${panel.kind === "source" ? panel.start ?? "" : ""}`}
          panel={panel}
          meta={meta}
          base={base}
          onClose={closePanel}
        />
      )}
    </div>
  );
}

function EmptyState({ meta, onAsk }: { meta: RepoMeta; onAsk: (q: string) => void }) {
  const fallback = [
    "What does this project do, and how is it structured?",
    "Walk me through what happens when it starts up.",
    "Where would I add a new feature, and which files would change?",
  ];
  const questions = meta.suggestedQuestions?.length ? meta.suggestedQuestions : fallback;
  return (
    <div className="empty">
      <h2 className="empty-title">
        Ask about <code>{meta.name}</code>
      </h2>
      <p className="empty-lede">
        Answers draw on {meta.notes?.filter((n) => n.kind === "module").length ?? 0} module notes and the source itself, with references you can open.
      </p>
      <ul className="suggestions">
        {questions.map((q) => (
          <li key={q}>
            <button type="button" className="suggestion" onClick={() => onAsk(q)}>
              <span className="suggestion-text">{q}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

function Turns({
  messages,
  onCite,
  onOpenNote,
}: {
  messages: ChatMessage[];
  onCite: (c: Citation) => void;
  onOpenNote: (n: { path: string; title: string }) => void;
}) {
  const turns: { q: ChatMessage; a?: ChatMessage }[] = [];
  for (const m of messages) {
    if (m.role === "user") turns.push({ q: m });
    else if (turns.length) turns[turns.length - 1].a = m;
  }
  return (
    <>
      {turns.map((t, i) => (
        <article key={`${t.q.createdAt}-${i}`} className="turn">
          <h3 className="question">{t.q.parts.map((p) => p.text).join("")}</h3>
          {t.a && <Answer message={t.a} onCite={onCite} onOpenNote={onOpenNote} />}
        </article>
      ))}
    </>
  );
}

function Answer({
  message,
  onCite,
  onOpenNote,
}: {
  message: ChatMessage;
  onCite: (c: Citation) => void;
  onOpenNote: (n: { path: string; title: string }) => void;
}) {
  // Group runs of tool calls and thinking into one "work" block between prose.
  const blocks: ({ kind: "work"; parts: Part[] } | { kind: "text"; text: string })[] = [];
  for (const p of message.parts ?? []) {
    if (p.type === "text") {
      const last = blocks[blocks.length - 1];
      if (last?.kind === "text") last.text += p.text ?? "";
      else blocks.push({ kind: "text", text: p.text ?? "" });
    } else {
      const last = blocks[blocks.length - 1];
      if (last?.kind === "work") last.parts.push(p);
      else blocks.push({ kind: "work", parts: [p] });
    }
  }
  const lastIsText = blocks[blocks.length - 1]?.kind === "text";

  return (
    <div>
      {blocks.map((b, i) =>
        b.kind === "work" ? (
          <div key={i} className="work">
            {b.parts.map((p, j) => (
              <WorkLine key={p.toolId ?? `${i}-${j}`} part={p} live={!!message.pending} onCite={onCite} onOpenNote={onOpenNote} />
            ))}
          </div>
        ) : (
          <Markdown key={i} onCite={onCite}>
            {b.text}
          </Markdown>
        ),
      )}
      {message.pending && blocks.length === 0 && (
        <div className="work">
          <div className="work-line">
            <span className="spinner" aria-hidden />
            <span className="work-line-text">Reading the notes</span>
          </div>
        </div>
      )}
      {message.pending && lastIsText && <span className="cursor" aria-hidden />}
      {message.error && (
        <div className="answer-error" role="alert">
          {message.error}
        </div>
      )}
    </div>
  );
}

function describeRunning(p: Part) {
  const input = p.input ?? {};
  const s = (k: string) => (typeof input[k] === "string" ? (input[k] as string) : "");
  switch (p.tool) {
    case "read_note":
      return `Reading note ${s("path")}`;
    case "read_file":
      return `Opening ${s("path")}`;
    case "search_code":
      return `Searching for "${s("query")}"`;
    case "list_files":
      return `Listing ${s("path") || "the repository"}`;
    default:
      return p.tool ?? "Working";
  }
}

function WorkLine({
  part,
  live,
  onCite,
  onOpenNote,
}: {
  part: Part;
  live: boolean;
  onCite: (c: Citation) => void;
  onOpenNote: (n: { path: string; title: string }) => void;
}) {
  if (part.type === "thinking") {
    return (
      <details className="thinking">
        <summary className="work-line">
          <span className="work-line-icon">
            <SparkIcon width={13} height={13} />
          </span>
          <span className="work-line-text">Thinking</span>
        </summary>
        <div className="thinking-body">{part.text}</div>
      </details>
    );
  }
  const icon =
    part.tool === "read_note" ? <NoteIcon /> : part.tool === "search_code" ? <SearchIcon /> : part.tool === "list_files" ? <FolderIcon /> : <FileIcon />;
  const label = part.summary || describeRunning(part);
  const input = part.input ?? {};
  const path = typeof input.path === "string" ? input.path : "";
  const open =
    part.isError || !path
      ? undefined
      : part.tool === "read_note"
        ? () => onOpenNote({ path, title: path })
        : part.tool === "read_file"
          ? () =>
              onCite({
                path,
                start: typeof input.start_line === "number" ? input.start_line : undefined,
                end: typeof input.end_line === "number" ? input.end_line : undefined,
              })
          : undefined;

  return (
    <div className={`work-line ${part.isError ? "is-error" : ""}`}>
      <span className="work-line-icon">{part.running && live ? <span className="spinner" style={{ width: "0.75rem", height: "0.75rem" }} /> : icon}</span>
      {open ? (
        <button type="button" onClick={open} title={`Open ${path}`}>
          <span className="work-line-text">{label}</span>
        </button>
      ) : (
        <span className="work-line-text">{label}</span>
      )}
    </div>
  );
}

function PanelView({ panel, meta, base, onClose }: { panel: Panel; meta: RepoMeta; base: string; onClose: () => void }) {
  const [content, setContent] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // The parent remounts this component per panel (via key), so state starts empty.
  useEffect(() => {
    let alive = true;
    const url = panel.kind === "note" ? `${base}/notes/${encodePath(panel.path)}` : `${base}/source/${encodePath(panel.path)}`;
    api<{ content: string }>(url)
      .then((r) => alive && setContent(r.content))
      .catch((e: Error) => alive && setError(e.message));
    return () => {
      alive = false;
    };
  }, [panel.kind, panel.path, base]);

  if (panel.kind === "note") {
    const title = meta.notes?.find((n) => n.path === panel.path)?.title ?? panel.title;
    return (
      <Drawer title={title} subtitle={`memory/${meta.id}/${panel.path}`} onClose={onClose}>
        {error ? <p className="drawer-state">{error}</p> : content === null ? <Loading /> : <Markdown>{content}</Markdown>}
      </Drawer>
    );
  }

  const lineHash = panel.start ? `#L${panel.start}${panel.end && panel.end !== panel.start ? `-L${panel.end}` : ""}` : "";
  const ghUrl = `${meta.url}/blob/${meta.commit ?? "HEAD"}/${encodePath(panel.path)}${lineHash}`;
  const range = panel.start ? (panel.end && panel.end !== panel.start ? `lines ${panel.start} to ${panel.end}` : `line ${panel.start}`) : "";
  return (
    <Drawer
      title={panel.path.split("/").pop() ?? panel.path}
      subtitle={`${panel.path}${range ? `, ${range}` : ""}`}
      onClose={onClose}
      actions={
        <a className="btn btn-quiet btn-small" href={ghUrl} target="_blank" rel="noreferrer">
          GitHub <ExternalIcon width={11} height={11} />
        </a>
      }
    >
      {error ? <p className="drawer-state">{error}</p> : content === null ? <Loading /> : <Source content={content} start={panel.start} end={panel.end} />}
    </Drawer>
  );
}

function Loading() {
  return (
    <p className="drawer-state">
      <span className="spinner" aria-hidden /> Loading
    </p>
  );
}

function Source({ content, start, end }: { content: string; start?: number; end?: number }) {
  const ref = useRef<HTMLDivElement>(null);
  const lines = content.split("\n");
  const from = start ?? 0;
  const to = end ?? start ?? 0;

  useEffect(() => {
    if (!from) return;
    ref.current?.querySelector(`[data-line="${from}"]`)?.scrollIntoView({ block: "center" });
  }, [from, content]);

  return (
    <div className="source" ref={ref}>
      <div className="source-scroll">
        {lines.map((line, i) => {
          const n = i + 1;
          const cited = from > 0 && n >= from && n <= to;
          return (
            <div key={n} data-line={n} className={`source-line ${cited ? "is-cited" : ""}`}>
              <span className="source-no">{n}</span>
              <span className="source-code">{line || " "}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}
