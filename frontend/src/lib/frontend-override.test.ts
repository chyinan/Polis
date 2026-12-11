// pattern: Imperative Shell

import {describe, expect, it, vi} from 'vitest';
import {redirectToFrontendOverride, type FrontendOverrideDeps} from './frontend-override';

function makeDeps(health: unknown, options: {ok?: boolean; origin?: string; stored?: boolean} = {}) {
  const store = new Map<string, string>();
  if (options.stored) store.set('polis-frontend-override-redirected', '1');
  const fetchFn = vi.fn().mockResolvedValue({ok: options.ok ?? true, json: async () => health});
  const replace = vi.fn();
  const deps: FrontendOverrideDeps = {
    fetchFn,
    storage: {getItem: key => store.get(key) ?? null, setItem: (key, value) => { store.set(key, value); }},
    currentOrigin: options.origin ?? 'tauri://localhost',
    replace,
  };
  return {deps, fetchFn, replace};
}

describe('redirectToFrontendOverride', () => {
  it('redirects once to the backend frontend when healthz reports an override', async () => {
    const {deps, fetchFn, replace} = makeDeps({frontendOverride: true});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080/', 'tok', deps)).resolves.toBe(true);
    expect(fetchFn).toHaveBeenCalledWith('http://127.0.0.1:8080/healthz', {headers: {Accept: 'application/json', 'X-Polis-Desktop-Token': 'tok'}});
    expect(replace).toHaveBeenCalledWith('http://127.0.0.1:8080/#desktop_token=tok');
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', deps)).resolves.toBe(false);
    expect(replace).toHaveBeenCalledTimes(1);
  });

  it('hands the token and company over in the URL fragment, not the query', async () => {
    const {deps, replace} = makeDeps({frontendOverride: true});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'a+b&c', deps, 'polis-evolution')).resolves.toBe(true);
    const target = new URL(replace.mock.calls[0]?.[0] as string);
    expect(target.search).toBe('');
    const fragment = new URLSearchParams(target.hash.slice(1));
    expect(fragment.get('desktop_token')).toBe('a+b&c');
    expect(fragment.get('company')).toBe('polis-evolution');
  });

  it('omits an invalid company id from the fragment', async () => {
    const {deps, replace} = makeDeps({frontendOverride: true});
    await redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', deps, '../evil');
    expect(replace).toHaveBeenCalledWith('http://127.0.0.1:8080/#desktop_token=tok');
  });

  it('does not redirect when the override is absent or false', async () => {
    const absent = makeDeps({status: 'ready'});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', absent.deps)).resolves.toBe(false);
    const off = makeDeps({frontendOverride: false});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', off.deps)).resolves.toBe(false);
    expect(absent.replace).not.toHaveBeenCalled();
    expect(off.replace).not.toHaveBeenCalled();
  });

  it('does not redirect when already on the backend origin', async () => {
    const {deps, fetchFn, replace} = makeDeps({frontendOverride: true}, {origin: 'http://127.0.0.1:8080'});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', deps)).resolves.toBe(false);
    expect(fetchFn).not.toHaveBeenCalled();
    expect(replace).not.toHaveBeenCalled();
  });

  it('keeps the bundled frontend when healthz fails', async () => {
    const failed = makeDeps({frontendOverride: true}, {ok: false});
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', failed.deps)).resolves.toBe(false);
    const throwing = makeDeps({});
    throwing.fetchFn.mockRejectedValue(new Error('offline'));
    await expect(redirectToFrontendOverride('http://127.0.0.1:8080', 'tok', throwing.deps)).resolves.toBe(false);
    expect(failed.replace).not.toHaveBeenCalled();
    expect(throwing.replace).not.toHaveBeenCalled();
  });
});
