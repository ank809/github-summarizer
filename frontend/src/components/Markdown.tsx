"use client";

import { memo, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeHighlight from "rehype-highlight";

export interface Citation {
  path: string;
  start?: number;
  end?: number;
}

const FILE_EXT =
  /\.(go|ts|tsx|js|jsx|mjs|cjs|py|rb|rs|java|kt|swift|c|h|cc|cpp|hpp|cs|php|ex|exs|scala|dart|lua|sh|bash|zsh|sql|md|mdx|json|ya?ml|toml|xml|html|css|scss|vue|svelte|proto|graphql|tf|mod|lock|txt|cfg|ini|env|gradle)$/i;
const CITE = /^([\w@.+\-[\]()]+(?:\/[\w@.+\-[\]()]+)*)(?::(\d+)(?:\s*[-–]\s*(\d+))?)?$/;

/** Recognises inline code like `src/app.ts:42` or `internal/api/server.go:10-20`. */
export function parseCitation(text: string): Citation | null {
  const m = CITE.exec(text.trim());
  if (!m) return null;
  const [, path, s, e] = m;
  const hasSlash = path.includes("/");
  const hasLine = s !== undefined;
  // Needs a known file extension, or a directory plus a line number.
  if (!FILE_EXT.test(path) && !(hasSlash && hasLine)) return null;
  if (path.startsWith("http") || path.includes("..")) return null;
  return { path, start: s ? Number(s) : undefined, end: e ? Number(e) : s ? Number(s) : undefined };
}

function textOf(children: ReactNode): string {
  if (typeof children === "string") return children;
  if (Array.isArray(children)) return children.map(textOf).join("");
  return "";
}

interface Props {
  children: string;
  onCite?: (c: Citation) => void;
}

function MarkdownImpl({ children, onCite }: Props) {
  const components: Components = {
    code({ className, children: codeChildren, ...rest }) {
      const text = textOf(codeChildren);
      const isBlock = /language-/.test(className ?? "") || text.includes("\n");
      if (!isBlock && onCite) {
        const cite = parseCitation(text);
        if (cite) {
          const where = cite.start ? (cite.end && cite.end !== cite.start ? `lines ${cite.start} to ${cite.end}` : `line ${cite.start}`) : "";
          return (
            <button
              type="button"
              className="cite"
              onClick={() => onCite(cite)}
              title={`Open ${cite.path}${where ? ` at ${where}` : ""}`}
            >
              {text}
            </button>
          );
        }
      }
      return (
        <code className={className} {...rest}>
          {codeChildren}
        </code>
      );
    },
    a({ href, children: linkChildren }) {
      const external = href?.startsWith("http");
      return (
        <a href={href} target={external ? "_blank" : undefined} rel={external ? "noreferrer" : undefined}>
          {linkChildren}
        </a>
      );
    },
  };

  return (
    <div className="prose">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[[rehypeHighlight, { detect: false, ignoreMissing: true }]]}
        components={components}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}

export const Markdown = memo(MarkdownImpl);
