// pattern: Imperative Shell

import {describe, expect, it, vi} from 'vitest';
import {consumeLaunchSession, LAUNCH_STORAGE_KEY, type LaunchDeps} from './frontend-launch';

function makeDeps(hash: string, initial?: string) {
  const store = new Map<string, string>();
  if (initial !== undefined) store.set(LAUNCH_STORAGE_KEY, initial);
  const replaceState = vi.fn();
  const deps: LaunchDeps = {
    hash,
    pathname: '/',
    search: '',
    storage: {getItem: key => store.get(key) ?? null, setItem: (key, value) => { store.set(key, value); }},
    replaceState,
  };
  return {deps, store, replaceState};
}

describe('consumeLaunchSession', () => {
  it('takes the token and company from the fragment, stores them and clears the address bar', () => {
    const {deps, store, replaceState} = makeDeps('#desktop_token=tok%2B1&company=polis-evolution');
    expect(consumeLaunchSession(deps)).toEqual({token: 'tok+1', companyId: 'polis-evolution'});
    expect(replaceState).toHaveBeenCalledTimes(1);
    expect(replaceState).toHaveBeenCalledWith('/');
    expect(JSON.parse(store.get(LAUNCH_STORAGE_KEY) ?? '{}')).toEqual({token: 'tok+1', companyId: 'polis-evolution'});
  });

  it('keeps the session after the fragment is gone (reload)', () => {
    const {deps} = makeDeps('#desktop_token=tok&company=c1');
    consumeLaunchSession(deps);
    const reloaded = {...deps, hash: ''};
    expect(consumeLaunchSession(reloaded)).toEqual({token: 'tok', companyId: 'c1'});
  });

  it('does nothing without launch parameters', () => {
    const {deps, store, replaceState} = makeDeps('');
    expect(consumeLaunchSession(deps)).toBeNull();
    expect(replaceState).not.toHaveBeenCalled();
    expect(store.size).toBe(0);
    const other = makeDeps('#section-2');
    expect(consumeLaunchSession(other.deps)).toBeNull();
    expect(other.replaceState).not.toHaveBeenCalled();
  });

  it('ignores an empty token and an invalid company id', () => {
    const empty = makeDeps('#desktop_token=&company=c1');
    expect(consumeLaunchSession(empty.deps)).toBeNull();
    expect(empty.replaceState).not.toHaveBeenCalled();
    const badCompany = makeDeps('#desktop_token=tok&company=..%2Fevil');
    expect(consumeLaunchSession(badCompany.deps)).toEqual({token: 'tok', companyId: null});
    const noCompany = makeDeps('#desktop_token=tok');
    expect(consumeLaunchSession(noCompany.deps)).toEqual({token: 'tok', companyId: null});
  });

  it('ignores corrupted stored data', () => {
    expect(consumeLaunchSession(makeDeps('', 'not json').deps)).toBeNull();
    expect(consumeLaunchSession(makeDeps('', JSON.stringify({token: ''})).deps)).toBeNull();
  });

  it('still returns the session when storage rejects writes', () => {
    const replaceState = vi.fn();
    const deps: LaunchDeps = {hash: '#desktop_token=tok&company=c1', pathname: '/companies/c1/overview', search: '?a=1', storage: {getItem: () => null, setItem: () => { throw new Error('denied'); }}, replaceState};
    expect(consumeLaunchSession(deps)).toEqual({token: 'tok', companyId: 'c1'});
    expect(replaceState).toHaveBeenCalledWith('/companies/c1/overview?a=1');
  });
});
