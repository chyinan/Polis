// pattern: Imperative Shell

const REDIRECT_GUARD_KEY = 'polis-frontend-override-redirected';
const COMPANY_ID_PATTERN = /^[a-zA-Z0-9_-]{1,80}$/;

export type FrontendOverrideDeps = Readonly<{
  fetchFn: (input: string, init: {headers: Record<string, string>}) => Promise<{ok: boolean; json: () => Promise<unknown>}>;
  storage: Pick<Storage, 'getItem' | 'setItem'>;
  currentOrigin: string;
  replace: (url: string) => void;
}>;

/** Builds the redirect target. Token and company travel in the fragment, never in the query. */
export function frontendOverrideUrl(base: string, sessionToken: string, companyId: string | null): string {
  const params = new URLSearchParams();
  params.set('desktop_token', sessionToken);
  if (companyId !== null && COMPANY_ID_PATTERN.test(companyId)) params.set('company', companyId);
  return `${base}/#${params.toString()}`;
}

/**
 * Reads /healthz once at startup. When the backend reports frontendOverride and
 * the page is not already served from the backend origin, navigates to the
 * backend-served frontend and hands over the session token and company in the
 * URL fragment. sessionStorage guarantees a single redirect.
 * Never throws: any failure leaves the bundled frontend in place.
 */
export async function redirectToFrontendOverride(apiBaseUrl: string, sessionToken: string, deps: FrontendOverrideDeps, companyId: string | null = null): Promise<boolean> {
  try {
    const base = apiBaseUrl.replace(/\/+$/, '');
    if (new URL(base).origin === deps.currentOrigin) return false;
    if (deps.storage.getItem(REDIRECT_GUARD_KEY) !== null) return false;
    const response = await deps.fetchFn(`${base}/healthz`, {headers: {Accept: 'application/json', 'X-Polis-Desktop-Token': sessionToken}});
    if (!response.ok) return false;
    const body = await response.json();
    if (typeof body !== 'object' || body === null || (body as {frontendOverride?: unknown}).frontendOverride !== true) return false;
    deps.storage.setItem(REDIRECT_GUARD_KEY, '1');
    deps.replace(frontendOverrideUrl(base, sessionToken, companyId));
    return true;
  } catch {
    return false;
  }
}

export function startFrontendOverrideCheck(apiBaseUrl: string, sessionToken: string, companyId: string | null = null): void {
  try {
    void redirectToFrontendOverride(apiBaseUrl, sessionToken, {
      fetchFn: (input, init) => fetch(input, init),
      storage: window.sessionStorage,
      currentOrigin: window.location.origin,
      replace: url => window.location.replace(url),
    }, companyId);
  } catch {
    // Browser storage can be unavailable; keep the bundled frontend.
  }
}
