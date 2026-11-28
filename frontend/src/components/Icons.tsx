import type { SVGProps } from "react";

type P = SVGProps<SVGSVGElement>;

const base = (p: P) => ({
  width: 16,
  height: 16,
  viewBox: "0 0 16 16",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.5,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true,
  ...p,
});

/** A page with a highlighter stroke across it: the app's mark. */
export function Logo(p: P) {
  return (
    <svg viewBox="0 0 24 24" width={24} height={24} aria-hidden {...p}>
      <rect x="4" y="2.5" width="16" height="19" rx="2.5" fill="none" stroke="currentColor" strokeWidth="1.8" />
      <rect x="6.5" y="9" width="11" height="4" rx="1" fill="#FFE25C" />
      <path d="M8 7h8M8 11h7M8 15.5h8M8 18.5h5" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
    </svg>
  );
}

export const ArrowLeft = (p: P) => (
  <svg {...base(p)}>
    <path d="M13 8H3M7 4 3 8l4 4" />
  </svg>
);

export const NoteIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M4 1.75h5.5L12.5 4.75v9.5H4z" />
    <path d="M6.25 8h4M6.25 10.75h4M9.5 1.75v3h3" />
  </svg>
);

export const FileIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M4 1.75h5.5L12.5 4.75v9.5H4z" />
    <path d="M6.5 9.5 5.25 10.75 6.5 12M9.5 9.5l1.25 1.25L9.5 12" />
  </svg>
);

export const SearchIcon = (p: P) => (
  <svg {...base(p)}>
    <circle cx="7" cy="7" r="4.25" />
    <path d="m10.25 10.25 3.5 3.5" />
  </svg>
);

export const FolderIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M1.75 4.25v8.5h12.5v-7H8L6.5 4.25z" />
  </svg>
);

export const TreeIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M3 2.5v9.5M3 5h4.5M3 12h4.5" />
    <rect x="8.5" y="3.25" width="5" height="3.5" rx="1" />
    <rect x="8.5" y="10.25" width="5" height="3.5" rx="1" />
  </svg>
);

export const MapIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M1.75 3.5 5.5 2l5 1.75 3.75-1.5v10.5l-3.75 1.5-5-1.75-3.75 1.5z" />
    <path d="M5.5 2v10.25M10.5 3.75V14" />
  </svg>
);

export const ListIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M5.5 4h8M5.5 8h8M5.5 12h8M2.5 4h.01M2.5 8h.01M2.5 12h.01" />
  </svg>
);

export const ChatIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M2.25 3.25h11.5v7.5H7.5L4.25 13.5v-2.75h-2z" />
  </svg>
);

export const SparkIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M8 1.75v3M8 11.25v3M1.75 8h3M11.25 8h3M3.6 3.6l2 2M10.4 10.4l2 2M3.6 12.4l2-2M10.4 5.6l2-2" />
  </svg>
);

export const PlusIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M8 3v10M3 8h10" />
  </svg>
);

export const CloseIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="m4 4 8 8M12 4l-8 8" />
  </svg>
);

export const TrashIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M2.75 4.25h10.5M6.25 4.25V2.5h3.5v1.75M4.25 4.25l.6 9.25h6.3l.6-9.25" />
  </svg>
);

export const ExternalIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M9.5 2.5h4v4M13.5 2.5 7.5 8.5M12 9.5v4H2.5V4h4" />
  </svg>
);

export const ChevronIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="m6 3.5 4.5 4.5L6 12.5" />
  </svg>
);

export const CheckIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="m3 8.5 3.25 3.25L13 4.75" />
  </svg>
);

export const AlertIcon = (p: P) => (
  <svg {...base(p)}>
    <circle cx="8" cy="8" r="6.25" />
    <path d="M8 4.75v3.75M8 11h.01" />
  </svg>
);

export const CircleIcon = (p: P) => (
  <svg {...base(p)}>
    <circle cx="8" cy="8" r="4.5" />
  </svg>
);

export const MenuIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" />
  </svg>
);

export const RefreshIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M13.25 4.5v3h-3M2.75 11.5v-3h3" />
    <path d="M12.6 7.5A4.75 4.75 0 0 0 4 5.1M3.4 8.5A4.75 4.75 0 0 0 12 10.9" />
  </svg>
);

export const StopIcon = (p: P) => (
  <svg {...base(p)}>
    <rect x="4" y="4" width="8" height="8" rx="1.5" fill="currentColor" stroke="none" />
  </svg>
);

export const SendIcon = (p: P) => (
  <svg {...base(p)}>
    <path d="M8 13V3M3.75 7.25 8 3l4.25 4.25" />
  </svg>
);
