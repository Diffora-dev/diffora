// Keeps the map where the person left it across the reload a save causes.
// The server rebuilds the page after a save and the page reloads; without this
// the map would come back on the landing view (overview, camera fitted).

export interface ViewState {
  scope: "changed" | "full";
  opened: string[];
  step: number;
  ptab: string;
  place: string | null;
  selected: string | null;
  when: "before" | "after";
  showMissing: boolean;
  tab: "map" | "classic";
  cam: { x: number; y: number; k: number } | null;
}

const KEY = "diffora-view-state";
let provider: (() => ViewState) | null = null;

/** The page says how to read its current view; called once the page is built. */
export function setViewStateProvider(fn: () => ViewState): void { provider = fn; }

/** Call just before reloading from a save. */
export function rememberView(): void {
  try { if (provider) sessionStorage.setItem(KEY, JSON.stringify({ path: location.pathname, s: provider() })); } catch { /* a nicety */ }
}

/** The view saved before the last reload of this page, once. */
export function takeView(): ViewState | null {
  try {
    const raw = sessionStorage.getItem(KEY);
    sessionStorage.removeItem(KEY);
    if (!raw) return null;
    const v = JSON.parse(raw) as { path?: string; s?: ViewState };
    return v.path === location.pathname && v.s ? v.s : null;
  } catch { return null; }
}

let reloader: (() => Promise<void>) | null = null;

/** The page says how to swap in a rebuilt report without leaving the page. */
export function setReloader(fn: () => Promise<void>): void { reloader = fn; }

/** After a save: keep the view, then show the rebuilt page in place (a full reload only if that cannot be done). */
export function reloadAfterSave(): void {
  rememberView();
  if (reloader) void reloader().catch(() => location.assign(location.pathname));
  else location.assign(location.pathname);
}
