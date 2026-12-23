export function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}

export function button(cls: string, text: string, onClick: () => void): HTMLButtonElement {
  const b = h("button", cls, text);
  b.type = "button";
  b.addEventListener("click", onClick);
  return b;
}

export function prWhere(path = location.pathname): { owner: string; repo: string; number: string } | null {
  const m = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(path);
  return m ? { owner: m[1]!, repo: m[2]!, number: m[3]! } : null;
}
