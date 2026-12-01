// Opening another PR (from the stack card) without leaving the page: ask the
// server to build it, show a loading screen over the current page while it does,
// and go there when it is ready. If it cannot be built, say why and stay put.

const STATUS = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/;

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.className = cls;
  if (text) e.textContent = text;
  return e;
}

/** Builds the PR at `path` ("/owner/repo/pull/N") and navigates to it when ready. */
export async function openPR(path: string, label: string): Promise<void> {
  const m = STATUS.exec(path);
  if (!m) { location.assign(path); return; }
  const shade = el("div", "openpr");
  shade.setAttribute("role", "status");
  const title = el("div", "rtitle", `Preparing ${label}…`);
  const sub = el("div", "rsub", "Fetching the pull request and building its map.");
  const cancel = el("button", "btn ghost", "Cancel");
  cancel.type = "button";
  let stopped = false;
  const close = () => { stopped = true; shade.remove(); };
  cancel.addEventListener("click", close);
  shade.append(el("div", "ospin"), title, sub, cancel);
  document.body.append(shade);

  const fail = (msg: string) => {
    shade.querySelector(".ospin")?.remove();
    title.textContent = `Could not open ${label}`;
    sub.textContent = msg;
    cancel.textContent = "Close";
  };
  try {
    // The first request starts the build (or serves the page when it already exists).
    await fetch(path, { cache: "no-store" });
    const status = `/api/status/${m[1]}/${m[2]}/${m[3]}`;
    while (!stopped) {
      const s = (await (await fetch(status, { cache: "no-store" })).json()) as { state: string; step?: string; message?: string };
      if (s.state === "done") { location.assign(path); return; }
      if (s.state === "notfound" || s.state === "failed") {
        await fetch(path, { cache: "no-store" }); // the server shows an outcome once; this lets the next try start fresh
        fail(s.state === "notfound" ? "It may not exist, or the repository may be private." : s.message || s.step || "Something went wrong while preparing it.");
        return;
      }
      if (s.step) sub.textContent = s.step;
      await new Promise((r) => setTimeout(r, 1000));
    }
  } catch {
    if (!stopped) fail("The connection to diffora was lost.");
  }
}
