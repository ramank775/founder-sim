// icons.js — the mockup's own line-icon set (scratchpad/mockups/home/home.html),
// as htm components so every screen shares one copy instead of six.
import { html } from "./dom.js";

const stroke = "none";
export const IconBack = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 6l-6 6 6 6" /></svg>`;
export const IconClose = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>`;
export const IconPause = () => html`<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="6" y="5" width="4" height="14" rx="1" /><rect x="14" y="5" width="4" height="14" rx="1" /></svg>`;
export const IconPlay = () => html`<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 5l12 7-12 7z" /></svg>`;
export const IconPortrait = () => html`<svg viewBox="0 0 24 24" fill="${stroke}" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="8.5" r="3.4" /><path d="M5 19.5c1.6-3.4 4.2-5 7-5s5.4 1.6 7 5" /></svg>`;
export const IconGrid = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><rect x="4" y="4" width="7" height="7" rx="1.5" /><rect x="13" y="4" width="7" height="7" rx="1.5" /><rect x="4" y="13" width="7" height="7" rx="1.5" /><rect x="13" y="13" width="7" height="7" rx="1.5" /></svg>`;
export const IconWork = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><rect x="3.5" y="8" width="17" height="11" rx="1.8" /><path d="M8.5 8V6.5A2 2 0 0110.5 4.5h3A2 2 0 0115.5 6.5V8" /></svg>`;
export const IconPencil = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 20l1-4.2L16.2 4.6a1.5 1.5 0 012.1 0l1.1 1.1a1.5 1.5 0 010 2.1L8.2 19 4 20z" /></svg>`;
export const IconCoffee = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 9h11v6a4 4 0 01-4 4H9a4 4 0 01-4-4V9z" /><path d="M16 10.5h1.5a2 2 0 010 4H16" /><path d="M8 5.5c0 .8-1 .8-1 1.8M11.5 5.5c0 .8-1 .8-1 1.8" /></svg>`;
export const IconSleep = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 14.5A8 8 0 1110 4a6.3 6.3 0 0010 10.5z" /></svg>`;
export const IconEnvelope = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><rect x="3.5" y="5.5" width="17" height="13" rx="1.6" /><path d="M4 6.5l8 6.5 8-6.5" /></svg>`;
export const IconBubble = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M4 5.5h16v10.5H10l-4 3.5v-3.5H4z" /></svg>`;
export const IconPhone = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 4.5c1 0 2.2.3 2.5 1.4l.7 2.4c.2.7 0 1.4-.5 1.9l-1 1a11 11 0 005 5l1-1c.5-.5 1.2-.7 1.9-.5l2.4.7c1.1.3 1.4 1.5 1.4 2.5 0 1.7-1.4 2.6-3 2.6C9.8 20.5 3.5 14.2 3.4 7.5c0-1.6.9-3 2.6-3z" /></svg>`;
export const IconBank = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M4 10l8-5 8 5" /><rect x="5" y="10.5" width="14" height="7.5" /><path d="M3.5 19.5h17" /></svg>`;
export const IconSearch = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="10.5" cy="10.5" r="5.5" /><path d="M19 19l-4.3-4.3" /></svg>`;
export const IconFolder = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M4 6.5h5l1.8 2H20v9.5H4z" /></svg>`;
export const IconCalendar = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="5.5" width="16" height="14" rx="1.6" /><path d="M4 9.5h16M8 4v3M16 4v3" /></svg>`;
export const IconDie = () => html`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true" class="stamp-die" title="rolled"><rect x="4" y="4" width="16" height="16" rx="3" /><circle cx="8.5" cy="8.5" r="1.2" fill="currentColor" stroke="none" /><circle cx="15.5" cy="15.5" r="1.2" fill="currentColor" stroke="none" /><circle cx="12" cy="12" r="1.2" fill="currentColor" stroke="none" /></svg>`;

// APP_DEFS mirrors the mockup's drawer tile list, mapped onto the message
// channels the engine actually deals (§4.2) plus the four "app" keys §13
// opens specially (bank, phone, calendar, docs).
export const APP_DEFS = [
  { id: "email", label: "Mail", color: "var(--mail)", icon: IconEnvelope },
  { id: "whatsapp", label: "WhatsApp", color: "var(--wa)", icon: IconBubble },
  { id: "linkedin", label: "LinkedIn", color: "var(--li)", mono: "in" },
  { id: "instagram", label: "Instagram", color: "var(--ig)", mono: "ig" },
  { id: "x", label: "X", color: "var(--x)", mono: "x" },
  { id: "sms", label: "Messages", color: "var(--amber)", icon: IconBubble },
  { id: "phone", label: "Phone", color: "var(--good)", icon: IconPhone },
  { id: "bank", label: "Bank", color: "var(--clay)", icon: IconBank },
  { id: "search", label: "Search", color: "var(--ink-soft)", icon: IconSearch },
  { id: "docs", label: "Documents", color: "var(--amber)", icon: IconFolder },
  { id: "calendar", label: "Calendar", color: "var(--teal)", icon: IconCalendar },
];
