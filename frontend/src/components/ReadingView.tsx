"use client";

import Link from "next/link";
import { fmt, fmtBytes, fmtTokens, type NoteInfo, type RepoMeta } from "@/lib/api";
import { AlertIcon, ArrowLeft, CheckIcon, CircleIcon, ExternalIcon } from "./Icons";

const LANG_COLORS = ["#2b45d0", "#e0b400", "#1f8a85", "#8e3b8a", "#cf5c36", "#7a8090"];

type StepState = "pending" | "active" | "done" | "failed";

interface Props {
  meta: RepoMeta;
  onRetry: () => void;
  onCancel: () => void;
  busyAction: boolean;
}

/** Live progress while a repository is downloaded, scanned, and written up. */
export function ReadingView({ meta, onRetry, onCancel, busyAction }: Props) {
  const notes = meta.notes ?? [];
  const modules = notes.filter((n) => n.kind === "module");
  const modulesDone = modules.filter((n) => n.status === "done" || n.status === "failed").length;
  const failed = meta.status === "error";

  const reached = {
    queued: -1,
    cloning: 0,
    scanning: 1,
    writing: 2,
    overview: 3,
    ready: 4,
    error: -1,
  }[meta.status];
  // Where a failed read stopped, inferred from what it had produced.
  const failedAt = !meta.commit ? 0 : !meta.stats.files ? 1 : modules.length === 0 || modulesDone < modules.length ? 2 : 3;
  const stateOf = (i: number): StepState => {
    if (failed) return i < failedAt ? "done" : i === failedAt ? "failed" : "pending";
    if (i < reached) return "done";
    if (i === reached) return "active";
    return "pending";
  };
  const lastLog = meta.log?.[meta.log.length - 1]?.message;

  const steps: { title: string; detail: string }[] = [
    {
      title: "Download",
      detail: meta.commit
        ? `Downloaded ${meta.branch ?? "the default branch"} at ${meta.commit.slice(0, 7)}`
        : meta.status === "queued"
          ? "Waiting to start"
          : "Cloning the latest commit from GitHub",
    },
    {
      title: "Scan files",
      detail:
        meta.stats.files > 0
          ? `${fmt(meta.stats.files)} files found; ${fmt(meta.stats.analyzed)} read in full (${fmtBytes(meta.stats.analyzedBytes)}, ${fmt(meta.stats.lines)} lines)`
          : "Sorting source from binaries, lockfiles, and vendored code",
    },
    {
      title: "Write module notes",
      detail: modules.length > 0 ? `${modulesDone} of ${modules.length} notes written` : "One note per part of the codebase",
    },
    {
      title: "Write the overview",
      detail: stateOf(3) === "done" ? "Overview and index saved" : "Combining the notes into one overview and an index",
    },
  ];

  const langs = (meta.stats.languages ?? []).filter((l) => l.lang !== "Markdown" && l.lang !== "JSON" && l.lang !== "Text");
  const langTotal = langs.reduce((s, l) => s + l.bytes, 0);
  const topLangs = langs.slice(0, 6);

  return (
    <main className="reading">
      <Link href="/" className="back-link">
        <ArrowLeft /> Library
      </Link>

      <header className="reading-head">
        <h1 className="repo-title">
          <span className="repo-title-owner">{meta.owner}/</span>
          {meta.name}
        </h1>
        {meta.description && <p className="repo-desc">{meta.description}</p>}
        <ul className="facts">
          <li>
            <a href={meta.url} target="_blank" rel="noreferrer">
              View on GitHub <ExternalIcon width={12} height={12} />
            </a>
          </li>
          {meta.stars ? <li>{fmt(meta.stars)} stars</li> : null}
          {meta.language && <li>{meta.language}</li>}
          {meta.usage.inputTokens > 0 && (
            <li>
              {fmtTokens(meta.usage.inputTokens + meta.usage.cacheReadTokens + meta.usage.cacheWriteTokens)} tokens in, {fmtTokens(meta.usage.outputTokens)} out
            </li>
          )}
        </ul>
      </header>

      <div className="reading-grid">
        <section aria-label="Progress">
          <ol className="steps">
            {steps.map((s, i) => {
              const st = stateOf(i);
              return (
                <li key={s.title} className={`step is-${st}`} aria-current={st === "active" ? "step" : undefined}>
                  <div>
                    <div className="step-title">{s.title}</div>
                    <div className="step-detail">{st === "active" && lastLog && i !== 2 ? lastLog : s.detail}</div>
                    {i === 2 && modules.length > 0 && st !== "pending" && (
                      <div className="meter" aria-hidden>
                        <div className="meter-fill" style={{ width: `${Math.round((modulesDone / modules.length) * 100)}%` }} />
                      </div>
                    )}
                  </div>
                </li>
              );
            })}
          </ol>

          {failed ? (
            <div className="error-box" role="alert">
              <p>{meta.error ?? "Reading stopped."}</p>
              <div className="reading-actions">
                <button type="button" className="btn btn-primary" onClick={onRetry} disabled={busyAction}>
                  Try again
                </button>
                <Link href="/" className="btn">
                  Back to library
                </Link>
              </div>
            </div>
          ) : (
            <div className="reading-actions">
              <button type="button" className="btn btn-danger" onClick={onCancel} disabled={busyAction}>
                Stop reading
              </button>
            </div>
          )}

          {topLangs.length > 0 && langTotal > 0 && (
            <div style={{ marginTop: "2.25rem" }}>
              <div className="sidebar-heading">Languages</div>
              <div className="langbar" aria-hidden>
                {topLangs.map((l, i) => (
                  <span key={l.lang} style={{ width: `${(l.bytes / langTotal) * 100}%`, background: LANG_COLORS[i] }} />
                ))}
              </div>
              <ul className="langs">
                {topLangs.map((l, i) => (
                  <li key={l.lang}>
                    <i style={{ background: LANG_COLORS[i] }} />
                    {l.lang} {Math.max(1, Math.round((l.bytes / langTotal) * 100))}%
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>

        <section aria-labelledby="notes-title">
          <div className="notes-board-head">
            <h2 id="notes-title" className="notes-board-title">
              Notes
            </h2>
            <span className="notes-board-count">
              {modules.length > 0 ? `saved to memory/${meta.id}/` : "appear here as they're written"}
            </span>
          </div>
          {modules.length === 0 ? (
            <div style={{ paddingTop: "1.25rem" }}>
              <div className="skeleton-line" style={{ width: "70%" }} />
              <div className="skeleton-line" style={{ width: "55%" }} />
              <div className="skeleton-line" style={{ width: "62%" }} />
            </div>
          ) : (
            <ul className="notes-board">
              {modules.map((n) => (
                <NoteRow key={n.path} note={n} />
              ))}
            </ul>
          )}

          {(meta.log?.length ?? 0) > 0 && (
            <details className="activity">
              <summary>Activity log</summary>
              <ol>
                {[...(meta.log ?? [])].reverse().map((l, i) => (
                  <li key={`${l.at}-${i}`}>
                    <time dateTime={l.at}>{new Date(l.at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })}</time>
                    <span>{l.message}</span>
                  </li>
                ))}
              </ol>
            </details>
          )}
        </section>
      </div>
    </main>
  );
}

function NoteRow({ note }: { note: NoteInfo }) {
  const icon =
    note.status === "done" ? (
      <CheckIcon />
    ) : note.status === "writing" ? (
      <span className="spinner" style={{ width: "0.8rem", height: "0.8rem" }} />
    ) : note.status === "failed" ? (
      <AlertIcon />
    ) : (
      <CircleIcon />
    );
  return (
    <li className={`note-row is-${note.status}`}>
      <span className="note-row-icon" aria-label={note.status}>
        {icon}
      </span>
      <span className="note-row-label">
        <span className={note.status === "done" ? "marked marked-in" : undefined}>{note.title}</span>
        {note.summary && <span className="note-row-summary">{note.summary}</span>}
      </span>
      <span className="note-row-files">{note.files ? `${note.files} files` : ""}</span>
    </li>
  );
}
