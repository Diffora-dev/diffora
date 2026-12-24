type Layer = { root: HTMLElement; close: () => void; busy?: () => boolean; trap?: boolean; back: HTMLElement | null };

const stack: Layer[] = [];
const FOCUSABLE = "a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])";

export function openLayer(o: { root: HTMLElement; close: () => void; busy?: () => boolean; trap?: boolean }): () => void {
  const layer: Layer = { ...o, back: document.activeElement as HTMLElement | null };
  stack.push(layer);
  return () => {
    const i = stack.indexOf(layer);
    if (i < 0) return;
    stack.splice(i, 1);
    if (i === stack.length && layer.back?.isConnected) layer.back.focus();
  };
}

export function onKey(e: KeyboardEvent): void {
  while (stack.length && !stack[stack.length - 1]!.root.isConnected) stack.pop();
  const top = stack[stack.length - 1];
  if (!top) return;
  if (e.key === "Escape") {
    if ((e.target as Element | null)?.closest?.(".cm-comp") || top.busy?.()) return;
    e.preventDefault();
    top.close();
  } else if (e.key === "Tab" && top.trap) {
    const els = Array.from(top.root.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((x) => x.getClientRects().length > 0);
    const i = els.indexOf(document.activeElement as HTMLElement);
    if (!els.length) { e.preventDefault(); return; }
    if (e.shiftKey ? i <= 0 : i < 0 || i === els.length - 1) {
      e.preventDefault();
      els[e.shiftKey ? els.length - 1 : 0]!.focus();
    }
  }
}

if (typeof window !== "undefined") window.addEventListener("keydown", onKey);
