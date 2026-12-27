import type { Metadata } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import type { ReactNode } from "react";

import { Providers } from "@/components/providers";
import { AppShell } from "@/components/shell/app-shell";
import { getPublicEnv } from "@/lib/env";
import { getPanelVersion } from "@/lib/version";

import "./globals.css";

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
  display: "swap",
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
  display: "swap",
});

export function generateMetadata(): Metadata {
  const env = getPublicEnv();
  return {
    title: env.NEXT_PUBLIC_APP_NAME,
    description: "Decoupled control panel for the lightr deployment engine.",
  };
}

export default function RootLayout({ children }: { children: ReactNode }) {
  const env = getPublicEnv();
  const panelVersion = getPanelVersion();

  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={`${geistSans.variable} ${geistMono.variable}`}
    >
      <body className="font-sans">
        <Providers>
          <AppShell
            appName={env.NEXT_PUBLIC_APP_NAME}
            panelVersion={panelVersion}
            connected={false}
            engineUrl={env.NEXT_PUBLIC_DEFAULT_ENGINE_URL}
          >
            {children}
          </AppShell>
        </Providers>
      </body>
    </html>
  );
}
