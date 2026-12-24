import type { ReactNode } from "react";

import { APP_CONFIG } from "@/config/app-config";

function Wordmark() {
  return (
    <div className="flex items-center gap-2.5 text-[28px] font-bold tracking-[-0.045em]">
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src="/logo.svg" alt="" width={36} height={36} />
      {APP_CONFIG.name}
    </div>
  );
}

export default function AuthLayout({ children }: { readonly children: ReactNode }) {
  return (
    <main className="grid min-h-dvh bg-background lg:grid-cols-[46%_1fr]">
      <aside className="relative hidden overflow-hidden bg-[#0b2065] bg-[radial-gradient(ellipse_at_66%_40%,#336cf6_0%,#163eae_42%,#091b55_92%)] p-[4vw] text-white lg:flex lg:flex-col lg:justify-between">
        <div aria-hidden="true" className="absolute inset-0 bg-[url('/lynol-prism.svg')] bg-contain bg-center bg-no-repeat" />
        <div className="relative"><Wordmark /></div>
        <div className="relative">
          <p className="text-[clamp(1.75rem,2.5vw,2.75rem)] font-semibold tracking-wide">智能安全治理平台</p>
          <p className="mt-3 flex items-center gap-3 text-xs tracking-[0.14em] text-blue-100">
            <span className="h-0.5 w-7 bg-[#53f2d4]" /> INTELLIGENT SECURITY GOVERNANCE
          </p>
        </div>
      </aside>
      <section className="flex min-w-0 flex-col items-center px-6 sm:px-12">
        <div className="my-auto w-full max-w-[384px] py-12 lg:translate-y-5">
          <div className="mb-10 flex items-center gap-3 lg:hidden">
            <Wordmark />
            <span className="border-l pl-3 text-sm text-muted-foreground">智能安全治理平台</span>
          </div>
          {children}
        </div>
        <footer className="pb-6 text-center text-xs text-muted-foreground">{APP_CONFIG.copyright}</footer>
      </section>
    </main>
  );
}
