"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { api, ApiError, isBusy, repoPath, type RepoMeta } from "@/lib/api";
import { ChatView } from "./ChatView";
import { ReadingView } from "./ReadingView";

type LoadState = "loading" | "ok" | "missing" | "offline";

/** /r/[owner]/[name]: shows reading progress until the notes are ready, then the chat. */
export function Workspace() {
  const { owner, name } = useParams<{ owner: string; name: string }>();
  const [meta, setMeta] = useState<RepoMeta | null>(null);
  const [state, setState] = useState<LoadState>("loading");
  const [offlineMsg, setOfflineMsg] = useState("");
  const [acting, setActing] = useState(false);
  const [pollKey, setPollKey] = useState(0);
  const base = repoPath(owner, name);

  const load = useCallback(async () => {
    try {
      const m = await api<RepoMeta>(base);
      setMeta(m);
      setState("ok");
      return m;
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) setState("missing");
      else {
        setOfflineMsg((err as Error).message);
        setState((s) => (s === "ok" ? s : "offline"));
      }
      return null;
    }
  }, [base]);

  // Poll while the repository is being read; stop once it's ready or failed.
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      const m = await load();
      if (!alive) return;
      if (!m || isBusy(m.status)) timer = setTimeout(tick, m ? 1200 : 3000);
    };
    tick();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [load, pollKey]);

  useEffect(() => {
    if (meta) document.title = `${meta.fullName} · Repo Reader`;
  }, [meta]);

  const start = async (refresh: boolean) => {
    setActing(true);
    try {
      const m = await api<RepoMeta>("/repos", { method: "POST", body: JSON.stringify({ url: `${owner}/${name}`, refresh }) });
      setMeta(m);
      setState("ok");
      setPollKey((k) => k + 1);
    } catch (err) {
      window.alert((err as Error).message);
    } finally {
      setActing(false);
    }
  };

  const cancel = async () => {
    setActing(true);
    try {
      await api<void>(`${base}/cancel`, { method: "POST" });
      setPollKey((k) => k + 1);
    } finally {
      setActing(false);
    }
  };

  if (state === "loading") return <WorkspaceSkeleton />;

  if (state === "offline" && !meta) {
    return (
      <div className="centered">
        <div className="centered-inner">
          <h1>Can&apos;t reach the backend</h1>
          <p>{offlineMsg} This page retries every few seconds.</p>
          <Link href="/" className="btn">
            Back to library
          </Link>
        </div>
      </div>
    );
  }

  if (state === "missing" || !meta) {
    return (
      <div className="centered">
        <div className="centered-inner">
          <h1>
            {owner}/{name} hasn&apos;t been read yet
          </h1>
          <p>Reading it downloads the latest commit, writes notes about every part of the code, and opens a chat about it.</p>
          <div className="reading-actions" style={{ justifyContent: "center" }}>
            <button type="button" className="btn btn-primary" onClick={() => start(false)} disabled={acting}>
              Read repository
            </button>
            <Link href="/" className="btn">
              Back to library
            </Link>
          </div>
        </div>
      </div>
    );
  }

  if (meta.status === "ready") {
    return (
      <ChatView
        meta={meta}
        onReadAgain={() => {
          if (window.confirm(`Read ${meta.fullName} again from the latest commit? The notes are rewritten; conversations are kept.`)) start(true);
        }}
      />
    );
  }

  return <ReadingView meta={meta} onRetry={() => start(true)} onCancel={cancel} busyAction={acting} />;
}

export function WorkspaceSkeleton() {
  return (
    <main className="reading" aria-busy="true">
      <div className="skeleton-line" style={{ width: "6rem" }} />
      <div style={{ marginTop: "2.5rem" }}>
        <div className="skeleton-line" style={{ width: "40%", height: "2.5rem" }} />
        <div className="skeleton-line" style={{ width: "60%" }} />
      </div>
    </main>
  );
}
