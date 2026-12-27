import type { Metadata } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import type { ReactNode } from "react";

import { Providers } from "@/components/providers";
import { AppShell } from "@/components/shell/shell";
import { BRAND_ASSETS, BRAND_NAME } from "@/lib/brand";
import { getSessionSnapshot } from "@/lib/session";
import { getPanelVersion } from "@/lib/version";

import "./globals.css";

export const dynamic = "force-dynamic";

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

export const metadata: Metadata = {
  title: BRAND_NAME,
  description: "Decoupled control panel for the lightr deployment engine.",
  icons: {
    icon: [
      { url: BRAND_ASSETS.faviconSvg, type: "image/svg+xml" },
      { url: BRAND_ASSETS.faviconIco, sizes: "any" },
    ],
    apple: BRAND_ASSETS.iconPng,
  },
};

export default async function RootLayout({
  children,
}: {
  children: ReactNode;
}) {
  const [snapshot, panelVersion] = await Promise.all([
    getSessionSnapshot(),
    Promise.resolve(getPanelVersion()),
  ]);

  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={`${geistSans.variable} ${geistMono.variable}`}
    >
      <body className="font-sans">
        <Providers>
          <AppShell
            panelVersion={panelVersion}
            initialStatus={snapshot.status}
            user={snapshot.user}
            orgs={snapshot.orgs}
            activeOrg={snapshot.activeOrg}
          >
            {children}
          </AppShell>
        </Providers>
      </body>
    </html>
  );
}
