"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, fmt, isBusy, repoPath, timeAgo, type Health, type RepoMeta } from "@/lib/api";
import { Logo, TrashIcon } from "./Icons";

const EXAMPLES = ["sindresorhus/ky", "spf13/cobra", "pallets/itsdangerous"];

export function Home() {
  const router = useRouter();
  const [url, setUrl] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [repos, setRepos] = useState<RepoMeta[] | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [offline, setOffline] = useState(false);

  const load = useCallback(async () => {
    try {
      const [list, h] = await Promise.all([api<RepoMeta[]>("/repos"), api<Health>("/health")]);
      setRepos(list);
      setHealth(h);
      setOffline(false);
      return list;
    } catch {
      setOffline(true);
      setRepos((r) => r ?? []);
      return null;
    }
  }, []);

  // Refresh the library while any repository is still being read.
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let alive = true;
    const tick = async () => {
      const list = await load();
      if (!alive) return;
      const busy = list?.some((r) => isBusy(r.status));
      timer = setTimeout(tick, busy ? 1500 : 10000);
    };
    tick();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [load]);

  async function submit(e?: FormEvent, value = url) {
    e?.preventDefault();
    const input = value.trim();
    if (!input) {
      setError("Paste a GitHub repository URL, or type owner/repo.");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const meta = await api<RepoMeta>("/repos", { method: "POST", body: JSON.stringify({ url: input }) });
      router.push(`/r/${meta.owner}/${meta.name}`);
    } catch (err) {
      setError((err as Error).message);
      setSubmitting(false);
    }
  }

  async function remove(repo: RepoMeta) {
    if (!window.confirm(`Delete the notes and conversations for ${repo.fullName}? The files in memory/${repo.id} will be removed.`)) return;
    try {
      await api<void>(`${repoPath(repo.owner, repo.name)}`, { method: "DELETE" });
      setRepos((rs) => rs?.filter((r) => r.id !== repo.id) ?? null);
    } catch (err) {
      window.alert((err as Error).message);
    }
  }

  return (
    <main className="home">
      <header className="topbar">
        <Link href="/" className="wordmark">
          <Logo className="wordmark-glyph" />
          Repo Reader
        </Link>
        {health && (
          <span className="health" title={`Notes are saved to ${health.memoryDir}`}>
            <span className={`health-dot ${health.apiKeyConfigured ? "" : "is-off"}`} />
            {health.apiKeyConfigured ? health.model : "API key missing"}
          </span>
        )}
      </header>

      {offline && (
        <p className="notice" role="status">
          The backend isn&apos;t responding. Start it with <code>go run .</code> inside <code>backend/</code>; this page reconnects on its own.
        </p>
      )}
      {health && !health.apiKeyConfigured && (
        <p className="notice" role="status">
          Add your Anthropic API key to <code>backend/.env</code> as <code>ANTHROPIC_API_KEY=…</code>, then restart the backend.
        </p>
      )}

      <section className="hero">
        <h1 className="hero-title">
          Read any GitHub repository,
          <br />
          then ask it questions.
        </h1>
        <p className="hero-lede">
          Repo Reader goes through the code, writes notes on every part of it to your <code>memory</code> folder, and answers from those notes and
          the source, with file and line references.
        </p>

        <form className="repo-form" onSubmit={submit} noValidate>
          <label htmlFor="repo-url" className="visually-hidden">
            GitHub repository URL
          </label>
          <div className={`repo-field ${error ? "has-error" : ""}`}>
            <span className="repo-prefix" aria-hidden>
              github.com/
            </span>
            <input
              id="repo-url"
              className="repo-input"
              value={url}
              onChange={(e) => {
                setUrl(e.target.value);
                if (error) setError(null);
              }}
              placeholder="owner/repository"
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              autoFocus
              aria-invalid={!!error}
              aria-describedby={error ? "repo-error" : undefined}
            />
            <button type="submit" className="btn btn-primary repo-submit" disabled={submitting}>
              {submitting ? <span className="spinner" aria-hidden /> : null}
              {submitting ? "Starting" : "Read repository"}
            </button>
          </div>
          {error && (
            <p id="repo-error" className="form-error" role="alert">
              {error}
            </p>
          )}
          <div className="examples">
            <span>Try one:</span>
            {EXAMPLES.map((ex) => (
              <button
                key={ex}
                type="button"
                className="example"
                onClick={() => {
                  setUrl(ex);
                  setError(null);
                  document.getElementById("repo-url")?.focus();
                }}
              >
                {ex}
              </button>
            ))}
          </div>
        </form>
      </section>

      <section className="library" aria-labelledby="library-title">
        <div className="section-head">
          <h2 id="library-title" className="section-title">
            Library
          </h2>
          {repos && repos.length > 0 && <span className="section-count">{repos.length} read</span>}
        </div>
        {repos === null ? (
          <div style={{ paddingTop: "1.25rem" }}>
            <div className="skeleton-line" style={{ width: "60%" }} />
            <div className="skeleton-line" style={{ width: "45%" }} />
          </div>
        ) : repos.length === 0 ? (
          <p className="library-empty">Nothing here yet. Repositories you read show up in this list, ready to chat with.</p>
        ) : (
          <ul className="library-list">
            {repos.map((r) => (
              <li key={r.id} className="library-row">
                <div style={{ minWidth: 0 }}>
                  <Link href={`/r/${r.owner}/${r.name}`} className="library-link">
                    <span className="library-name">
                      <span className="library-owner">{r.owner}/</span>
                      {r.name}
                    </span>
                  </Link>
                  {r.description && <div className="library-desc">{r.description}</div>}
                </div>
                <div className="library-stat">{r.stats.files > 0 ? `${fmt(r.stats.files)} files` : ""}</div>
                <div className="library-status">
                  <RepoStatusLabel repo={r} />
                </div>
                <button
                  type="button"
                  className="icon-btn library-delete"
                  onClick={() => remove(r)}
                  aria-label={`Delete ${r.fullName}`}
                  title="Delete notes"
                >
                  <TrashIcon />
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}

function RepoStatusLabel({ repo }: { repo: RepoMeta }) {
  if (repo.status === "ready") {
    return <span className="status status-ready">Read {timeAgo(repo.completedAt ?? repo.updatedAt)}</span>;
  }
  if (repo.status === "error") {
    return <span className="status status-error">Didn&apos;t finish</span>;
  }
  const { notesDone, notesTotal } = repo.progress;
  const label =
    repo.status === "writing" && notesTotal > 0
      ? `Writing notes, ${notesDone} of ${notesTotal}`
      : repo.status === "overview"
        ? "Writing overview"
        : repo.status === "scanning"
          ? "Scanning files"
          : "Downloading";
  return (
    <span className="status-busy">
      <span className="status">
        <span className="spinner" aria-hidden />
        {label}
      </span>
      {notesTotal > 0 && (
        <div className="meter" aria-hidden>
          <div className="meter-fill" style={{ width: `${Math.round((notesDone / notesTotal) * 100)}%` }} />
        </div>
      )}
    </span>
  );
}
