// sheet.js — the one <dialog> wrapper every drawer/sheet in the game uses
// (the drawer, own words, work, edit home, while-away, exit): native
// <dialog>.showModal()/close() gives focus trapping, Esc-to-close and
// backdrop-click for free, which is what "keyboard operable" and "<dialog>
// for sheets/drawer" are asking for.
import { html, useLayoutEffect, useRef } from "./dom.js";
import { IconClose } from "./icons.js";

export function Sheet({ open, onClose, title, children, className, closeText }) {
  const ref = useRef(null);
  // openRef holds the latest `open` prop for the native close/cancel
  // handlers below, which can fire well after this render (some browsers
  // defer a <dialog>'s own "close" event behind a closing transition). If
  // another sheet has taken over in the meantime, `open` has already gone
  // false on a later render, and openRef reflects that — so the guarded
  // handler below no-ops instead of nulling ctx.dialog out from under
  // whatever opened after it (finding).
  const openRef = useRef(open);
  openRef.current = open;
  const guardedClose = () => {
    if (openRef.current) onClose();
  };
  // useLayoutEffect, not useEffect: showModal()/close() are synchronising an
  // imperative DOM API with `open`, and must run in the same commit — a
  // passive effect defers behind a requestAnimationFrame (or its ~35ms
  // setTimeout fallback), which a backgrounded/unfocused tab throttles
  // heavily, so opening a dialog would visibly lag or land on the wrong one
  // if two opened in quick succession (finding, headless smoke test).
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    else if (!open && el.open) el.close();
  }, [open]);
  return html`<dialog
    ref=${ref}
    class=${className || ""}
    onClose=${guardedClose}
    onCancel=${(e) => {
      e.preventDefault();
      guardedClose();
    }}
  >
    <div class="sheet-frame">
      <div class="sheet-panel">
        <div class="sheet-header">
          <h2 class="sheet-title">${title}</h2>
          ${closeText
            ? html`<button type="button" class="sheet-close text" onClick=${onClose}>${closeText}</button>`
            : html`<button type="button" class="sheet-close" onClick=${onClose} aria-label="Close"><${IconClose} /></button>`}
        </div>
        ${open ? children : null}
      </div>
    </div>
  </dialog>`;
}
