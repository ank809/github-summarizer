import type { Metadata } from "next";
import { Recursive } from "next/font/google";
import "./globals.css";

// One family for everything: the CASL axis shapes headlines, the MONO axis sets code.
const recursive = Recursive({
  variable: "--font-recursive",
  subsets: ["latin"],
  axes: ["CASL", "MONO"],
  display: "swap",
});

export const metadata: Metadata = {
  title: "Repo Reader",
  description: "Read any public GitHub repository, keep notes on it, and ask it questions.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en" className={recursive.variable}>
      <body>{children}</body>
    </html>
  );
}
