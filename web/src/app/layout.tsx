import "./globals.css";
import type { Metadata } from "next";
import { Providers } from "./providers";

export const metadata: Metadata = {
  title: "CDP Console",
  description: "Customer Data Platform — ops console",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body className="min-h-screen bg-[#faf9f5] text-stone-900 antialiased">
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}
