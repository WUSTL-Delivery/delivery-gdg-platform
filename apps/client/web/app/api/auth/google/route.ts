import { NextRequest, NextResponse } from 'next/server';
import { randomBytes } from 'crypto';
import {
  GOOGLE_STATE_COOKIE,
  WASHU_DOMAIN,
  getGoogleClient,
  getGoogleRedirectUri,
} from '@/lib/google-oauth';

export async function GET(request: NextRequest) {
  const { clientId } = getGoogleClient();
  const state = randomBytes(32).toString('hex');

  const authUrl = new URL('https://accounts.google.com/o/oauth2/v2/auth');
  authUrl.searchParams.set('client_id', clientId);
  authUrl.searchParams.set('redirect_uri', getGoogleRedirectUri(request));
  authUrl.searchParams.set('response_type', 'code');
  authUrl.searchParams.set('scope', 'openid email profile');
  authUrl.searchParams.set('state', state);
  authUrl.searchParams.set('prompt', 'select_account');
  // UI hint only — the callback enforces the domain.
  authUrl.searchParams.set('hd', WASHU_DOMAIN);

  const response = NextResponse.redirect(authUrl);

  // CSRF protection: callback must echo back this value.
  // 'lax' so the cookie is sent on Google's top-level redirect back to us.
  response.cookies.set(GOOGLE_STATE_COOKIE, state, {
    httpOnly: true,
    secure: process.env.NODE_ENV === 'production',
    sameSite: 'lax',
    maxAge: 60 * 10, // 10 minutes
    path: '/api/auth/google',
  });

  return response;
}
