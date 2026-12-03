// pattern: Imperative Shell

/*
 * Demo mode lives at `/?demo`. It needs no backend, database or model provider,
 * so it also works from `npm run dev` on any laptop.
 */

const DEMO_PARAM = 'demo';

export function isDemoRequested(): boolean {
  return new URLSearchParams(window.location.search).has(DEMO_PARAM);
}

export function enterDemo(): void {
  window.location.assign(`/?${DEMO_PARAM}`);
}

export function exitDemo(): void {
  window.location.assign('/');
}
