import type { NextRequest } from 'next/server';

export const GOOGLE_STATE_COOKIE = 'google-oauth-state';
export const WASHU_DOMAIN = 'wustl.edu';

// Read lazily for the same reason as getJwtSecret: env isn't present at build time.
export function getGoogleClient(): { clientId: string; clientSecret: string } {
  const clientId = process.env.GOOGLE_CLIENT_ID;
  const clientSecret = process.env.GOOGLE_CLIENT_SECRET;
  if (!clientId || !clientSecret) {
    throw new Error('GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET must be set');
  }
  return { clientId, clientSecret };
}

// Must exactly match a redirect URI registered in Google Cloud Console.
// GOOGLE_REDIRECT_URI overrides the request origin when running behind a proxy.
export function getGoogleRedirectUri(request: NextRequest): string {
  return (
    process.env.GOOGLE_REDIRECT_URI ||
    new URL('/api/auth/google/callback', request.nextUrl.origin).toString()
  );
}
