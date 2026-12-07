"use client"
import React, { Suspense, useEffect, useState } from "react"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { Bricolage_Grotesque } from "next/font/google"

// Same wordmark font as the landing page
const wordmark = Bricolage_Grotesque({ subsets: ["latin"], weight: "800" })

const GOOGLE_ERRORS: Record<string, string> = {
  washu_only: "Please sign in with your @wustl.edu Google account.",
  google_failed: "Google sign-in failed. Please try again.",
}

function GoogleMark() {
  return (
    <svg viewBox="0 0 24 24" className="h-5 w-5" aria-hidden>
      <path fill="#4285F4" d="M23.5 12.27c0-.79-.07-1.54-.2-2.27H12v4.3h6.45a5.5 5.5 0 0 1-2.4 3.62v3h3.88c2.27-2.09 3.57-5.17 3.57-8.65z" />
      <path fill="#34A853" d="M12 24c3.24 0 5.96-1.07 7.94-2.9l-3.88-3c-1.07.72-2.45 1.15-4.06 1.15-3.12 0-5.77-2.11-6.71-4.95H1.28v3.1A12 12 0 0 0 12 24z" />
      <path fill="#FBBC05" d="M5.29 14.3a7.2 7.2 0 0 1 0-4.6V6.6H1.28a12 12 0 0 0 0 10.8l4.01-3.1z" />
      <path fill="#EA4335" d="M12 4.75c1.76 0 3.34.6 4.59 1.8l3.44-3.44A11.5 11.5 0 0 0 12 0 12 12 0 0 0 1.28 6.6l4.01 3.1C6.23 6.86 8.88 4.75 12 4.75z" />
    </svg>
  )
}

const Login: React.FC = () => {
  // Errors redirected back from /api/auth/google/callback
  const errorCode = useSearchParams().get("error")
  const error = errorCode ? GOOGLE_ERRORS[errorCode] : undefined

  // Google's redirect takes a moment; show that the click registered
  const [pending, setPending] = useState(false)

  // Coming back via the browser's back button restores this page from the
  // bfcache with pending still true, so reset it.
  useEffect(() => {
    const reset = (e: PageTransitionEvent) => e.persisted && setPending(false)
    window.addEventListener("pageshow", reset)
    return () => window.removeEventListener("pageshow", reset)
  }, [])

  return (
    <div className="relative flex min-h-dvh flex-col overflow-hidden bg-gray-950 font-sans text-white">
      {/* Soft brand glow, echoing the landing hero */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 bg-[radial-gradient(60%_50%_at_50%_0%,rgba(47,143,91,0.35),transparent_70%)]"
      />

      <header className="relative mx-auto flex h-16 w-full max-w-7xl items-center justify-between px-4 sm:px-6 lg:px-8">
        <Link href="/" className={`${wordmark.className} text-2xl tracking-tight text-white`}>
          Bear Carts
        </Link>
        <Link href="/" className="text-sm font-medium text-white/70 transition-colors hover:text-white">
          ← Back home
        </Link>
      </header>

      <main className="relative flex flex-1 items-center justify-center px-4 py-16">
        <div className="hero-in w-full max-w-md">
          <h1 className="text-center text-4xl font-bold tracking-tight sm:text-5xl">Log in</h1>

          <div className="mt-10 rounded-3xl bg-white p-6 text-gray-900 shadow-2xl shadow-black/40 [animation-delay:80ms] hero-in sm:p-8">
            <p className="text-pretty text-center text-gray-600">
              Sign in with your <span className="font-semibold text-gray-900">@wustl.edu</span> Google account to request a robot.
            </p>

            {error && (
              <div
                role="alert"
                className="hero-in mt-6 rounded-2xl border border-red-200 bg-red-50 px-4 py-3 text-center text-sm font-medium text-red-700"
              >
                {error}
              </div>
            )}

            <a
              href="/api/auth/google"
              onClick={() => setPending(true)}
              aria-busy={pending}
              aria-disabled={pending}
              className={`press mt-6 flex w-full items-center justify-center gap-3 rounded-full bg-brand-600 px-8 py-4 text-base font-semibold text-white hover:bg-brand-500 ${
                pending ? "pointer-events-none" : ""
              }`}
            >
              <span className="grid h-7 w-7 place-items-center rounded-full bg-white">
                <GoogleMark />
              </span>
              <span className={`login-label ${pending ? "is-pending" : ""}`}>
                {pending ? "Redirecting to Google…" : "Continue with WashU Google"}
              </span>
            </a>
          </div>
        </div>
      </main>
    </div>
  )
}

// useSearchParams needs a Suspense boundary for static rendering
const LoginPage: React.FC = () => (
  <Suspense>
    <Login />
  </Suspense>
)

export default LoginPage
