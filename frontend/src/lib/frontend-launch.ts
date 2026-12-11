// pattern: Imperative Shell

/**
 * Launch session handed over by the desktop shell when it navigates the window
 * to the backend-served frontend. The token and company travel in the URL
 * fragment (never sent to a server, never in a query string), are moved into
 * sessionStorage and immediately removed from the address bar.
 */
export const LAUNCH_STORAGE_KEY = 'polis-launch-session';
const COMPANY_ID_PATTERN = /^[a-zA-Z0-9_-]{1,80}$/;

export type LaunchSession = Readonly<{token: string; companyId: string | null}>;

export type LaunchDeps = Readonly<{
  hash: string;
  pathname: string;
  search: string;
  storage: Pick<Storage, 'getItem' | 'setItem'>;
  replaceState: (url: string) => void;
}>;

function validCompany(value: string | null | undefined): string | null {
  return typeof value === 'string' && COMPANY_ID_PATTERN.test(value) ? value : null;
}

function parseHash(hash: string): LaunchSession | null {
  const params = new URLSearchParams(hash.replace(/^#/, ''));
  const token = params.get('desktop_token')?.trim() ?? '';
  if (token === '') return null;
  return {token, companyId: validCompany(params.get('company'))};
}

function readStored(storage: LaunchDeps['storage']): LaunchSession | null {
  try {
    const raw = storage.getItem(LAUNCH_STORAGE_KEY);
    if (raw === null) return null;
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== 'object' || parsed === null) return null;
    const record = parsed as {token?: unknown; companyId?: unknown};
    if (typeof record.token !== 'string' || record.token.trim() === '') return null;
    return {token: record.token, companyId: validCompany(typeof record.companyId === 'string' ? record.companyId : null)};
  } catch {
    return null;
  }
}

/**
 * Reads launch parameters from the URL fragment when present, stores them in
 * sessionStorage and clears the fragment. Without fragment parameters it falls
 * back to a previously stored session; with neither it returns null and the
 * page behaves as before. The token is never logged.
 */
export function consumeLaunchSession(deps: LaunchDeps): LaunchSession | null {
  const fromHash = parseHash(deps.hash);
  if (fromHash !== null) {
    try {
      deps.storage.setItem(LAUNCH_STORAGE_KEY, JSON.stringify(fromHash));
    } catch {
      // Storage can be unavailable; the in-memory session still works for this page load.
    }
    deps.replaceState(`${deps.pathname}${deps.search}`);
    return fromHash;
  }
  return readStored(deps.storage);
}

const noStorage: LaunchDeps['storage'] = {getItem: () => null, setItem: () => undefined};

export function readLaunchSession(): LaunchSession | null {
  try {
    let storage: LaunchDeps['storage'] = noStorage;
    try {
      storage = window.sessionStorage;
    } catch {
      storage = noStorage;
    }
    return consumeLaunchSession({
      hash: window.location.hash,
      pathname: window.location.pathname,
      search: window.location.search,
      storage,
      replaceState: url => window.history.replaceState(window.history.state, '', url),
    });
  } catch {
    return null;
  }
}
