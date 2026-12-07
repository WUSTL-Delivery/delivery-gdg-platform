import { NextRequest, NextResponse } from 'next/server';
import { createRemoteJWKSet, jwtVerify } from 'jose';
import jwt from 'jsonwebtoken';
import supabase from '@/components/supabase';
import { getJwtSecret } from '@/lib/jwt-secret';
import {
  GOOGLE_STATE_COOKIE,
  WASHU_DOMAIN,
  getGoogleClient,
  getGoogleRedirectUri,
} from '@/lib/google-oauth';

const GOOGLE_JWKS = createRemoteJWKSet(
  new URL('https://www.googleapis.com/oauth2/v3/certs')
);

type AppUser = { id: string; name: string; email: string };

function loginError(request: NextRequest, code: string) {
  const response = NextResponse.redirect(new URL(`/login?error=${code}`, request.url));
  response.cookies.delete({ name: GOOGLE_STATE_COOKIE, path: '/api/auth/google' });
  return response;
}

// Find or create the user row for this Google account.
async function findOrCreateUser(email: string, name: string, googleSub: string): Promise<AppUser> {
  // Local dev without Supabase credentials: skip the DB and key the session
  // on the Google account id so the OAuth flow can still be tested end to end.
  if (!process.env.NEXT_PUBLIC_SUPABASE_URL || !process.env.SUPABASE_SECRET_KEY) {
    console.warn('Supabase env not set — issuing Google session without a users row');
    return { id: `google:${googleSub}`, name, email };
  }

  const { data: existingUser } = await supabase
    .from('users')
    .select('id, name, email')
    .eq('email', email)
    .single();

  if (existingUser) {
    return existingUser;
  }

  // Requires users.password to be nullable — Google users have no password.
  const { data: newUser, error } = await supabase
    .from('users')
    .insert([{ name, email, created_at: new Date().toISOString() }])
    .select('id, name, email')
    .single();

  if (error || !newUser) {
    throw new Error(`Error creating Google user: ${error?.message}`);
  }
  return newUser;
}

export async function GET(request: NextRequest) {
  const params = request.nextUrl.searchParams;
  const code = params.get('code');
  const state = params.get('state');
  const expectedState = request.cookies.get(GOOGLE_STATE_COOKIE)?.value;

  // User cancelled on Google's screen, or state mismatch (possible CSRF)
  if (params.get('error') || !code || !state || state !== expectedState) {
    return loginError(request, 'google_failed');
  }

  try {
    const { clientId, clientSecret } = getGoogleClient();

    // Exchange the authorization code for tokens
    const tokenResponse = await fetch('https://oauth2.googleapis.com/token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({
        code,
        client_id: clientId,
        client_secret: clientSecret,
        redirect_uri: getGoogleRedirectUri(request),
        grant_type: 'authorization_code',
      }),
    });

    if (!tokenResponse.ok) {
      console.error('Google token exchange failed:', await tokenResponse.text());
      return loginError(request, 'google_failed');
    }

    const { id_token } = await tokenResponse.json();

    // Verify the ID token signature, issuer and audience
    const { payload } = await jwtVerify(id_token, GOOGLE_JWKS, {
      issuer: ['https://accounts.google.com', 'accounts.google.com'],
      audience: clientId,
    });

    // Only verified @wustl.edu addresses. `hd` is only present for Google
    // Workspace accounts, so the email domain is the check that matters.
    const email = String(payload.email ?? '').toLowerCase();
    if (payload.email_verified !== true || !email.endsWith(`@${WASHU_DOMAIN}`)) {
      return loginError(request, 'washu_only');
    }

    const name = String(payload.name ?? email.split('@')[0]);
    const user = await findOrCreateUser(email, name, String(payload.sub));

    // Session token checked by proxy.ts
    const token = jwt.sign(
      {
        userId: user.id,
        email: user.email,
        name: user.name
      },
      getJwtSecret(),
      { expiresIn: '7d' }
    );

    const response = NextResponse.redirect(new URL('/dashboard', request.url));
    response.cookies.delete({ name: GOOGLE_STATE_COOKIE, path: '/api/auth/google' });

    // 'lax' rather than 'strict': this redirect chain started on accounts.google.com,
    // and browsers withhold strict cookies on it, so /dashboard would bounce to /login.
    response.cookies.set('auth-token', token, {
      httpOnly: true,
      secure: process.env.NODE_ENV === 'production',
      sameSite: 'lax',
      maxAge: 60 * 60 * 24 * 7, // 7 days
      path: '/',
    });

    return response;
  } catch (error) {
    console.error('Google callback error:', error);
    return loginError(request, 'google_failed');
  }
}
