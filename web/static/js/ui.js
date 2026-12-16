// Small UI toolkit: element builder, formatting, toasts, dialogs. No dependencies.

export function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v == null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'style') el.style.cssText = v;
      else if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
      else if (k === 'value') el.value = v;
      else if (k === 'checked' || k === 'disabled' || k === 'selected' || k === 'required' || k === 'autofocus') el[k] = !!v;
      else if (k === 'html') el.innerHTML = v; // only ever used with constant strings (icons)
      else el.setAttribute(k, v === true ? '' : v);
    }
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children) {
    if (c == null || c === false) continue;
    if (Array.isArray(c)) append(el, c);
    else if (c instanceof Node) el.appendChild(c);
    else el.appendChild(document.createTextNode(String(c)));
  }
}

export function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }

// ---- Icons (constant SVG, 20px, stroke) ----
const P = {
  home: 'M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z',
  box: 'M21 8 12 3 3 8v8l9 5 9-5zM3 8l9 5 9-5M12 13v8',
  arrows: 'M7 7h13l-3-3M17 17H4l3 3',
  pin: 'M12 21s-7-6.2-7-11a7 7 0 0 1 14 0c0 4.8-7 11-7 11zM12 12.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z',
  tag: 'M3 12V4a1 1 0 0 1 1-1h8l9 9-9 9zM7.5 8.5h.01',
  upload: 'M12 16V4m0 0-4 4m4-4 4 4M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3',
  download: 'M12 4v12m0 0-4-4m4 4 4-4M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3',
  check: 'M20 6 9 17l-5-5',
  inbox: 'M3 13h5l1.5 3h5L16 13h5M5 5h14l2 8v6a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-6z',
  badge: 'M4 6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2zM9 11a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM5.5 17a3.5 3.5 0 0 1 7 0M14 9h4M14 13h4',
  users: 'M16 19v-1a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v1M9 10a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM22 19v-1a4 4 0 0 0-3-3.9M16 3.1a3.5 3.5 0 0 1 0 6.8',
  clock: 'M12 7v5l3 2M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z',
  gear: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z',
  plus: 'M12 5v14M5 12h14',
  search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM21 21l-4.3-4.3',
  edit: 'M4 20h4L19 9l-4-4L4 16zM14 6l4 4',
  trash: 'M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3',
  alert: 'M12 9v4M12 17h.01M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z',
  menu: 'M4 6h16M4 12h16M4 18h16',
  x: 'M18 6 6 18M6 6l12 12',
  logout: 'M15 4h4a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-4M10 17l5-5-5-5M15 12H3',
  in: 'M12 3v12m0 0-4-4m4 4 4-4M5 21h14',
  out: 'M12 15V3m0 0-4 4m4-4 4 4M5 21h14',
  count: 'M9 5H7a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M9 5a2 2 0 0 0 2 2h2a2 2 0 0 0 2-2M9 5a2 2 0 0 1 2-2h2a2 2 0 0 1 2 2M9 14l2 2 4-4',
  lock: 'M6 11h12v10H6zM8 11V7a4 4 0 0 1 8 0v4',
  barcode: 'M4 5v14M7 5v14M11 5v14M14 5v14M17 5v14M20 5v14',
  receipt: 'M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6M9 16h3',
  grid: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
  chevron: 'M8 10l4 4 4-4',
  print: 'M7 9V3h10v6M7 17H5a1 1 0 0 1-1-1v-5a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v5a1 1 0 0 1-1 1h-2M7 14h10v7H7z',
  phone: 'M8 2h8a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1zM11 18h2',
  image: 'M4 5h16v14H4zM4 15l4-4 5 5M14 13l2-2 4 4M15 8.5h.01',
};

export function icon(name, size = 18) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', '0 0 24 24');
  s.setAttribute('width', size);
  s.setAttribute('height', size);
  s.setAttribute('fill', 'none');
  s.setAttribute('stroke', 'currentColor');
  s.setAttribute('stroke-width', '1.8');
  s.setAttribute('stroke-linecap', 'round');
  s.setAttribute('stroke-linejoin', 'round');
  s.setAttribute('aria-hidden', 'true');
  s.classList.add('icon');
  const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  p.setAttribute('d', P[name] || '');
  s.appendChild(p);
  return s;
}

// ---- Formatting ----
let currency = 'USD';
export function setCurrency(c) { currency = c || 'USD'; }

export function fmtQty(n) {
  if (n == null || isNaN(n)) return '–';
  return Number(n).toLocaleString(undefined, { maximumFractionDigits: 4 });
}

export function fmtMoney(n) {
  if (n == null || isNaN(n)) return '–';
  try {
    return Number(n).toLocaleString(undefined, { style: 'currency', currency, maximumFractionDigits: 2 });
  } catch {
    return currency + ' ' + Number(n).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }
}

export function fmtDate(s, withTime = true) {
  if (!s) return '–';
  const d = new Date(s);
  const opts = { month: 'short', day: 'numeric' };
  if (d.getFullYear() !== new Date().getFullYear()) opts.year = 'numeric';
  if (withTime) { opts.hour = 'numeric'; opts.minute = '2-digit'; }
  return d.toLocaleString(undefined, opts);
}

export function timeAgo(s) {
  if (!s) return 'never';
  const sec = (Date.now() - new Date(s).getTime()) / 1000;
  if (sec < 60) return 'just now';
  if (sec < 3600) return Math.floor(sec / 60) + ' min ago';
  if (sec < 86400) return Math.floor(sec / 3600) + ' h ago';
  if (sec < 86400 * 7) return Math.floor(sec / 86400) + ' d ago';
  return fmtDate(s, false);
}

export const MOVE_LABEL = { receive: 'Received', issue: 'Taken out', transfer: 'Moved', adjust: 'Count correction', import: 'Imported', status: 'Update' };

// ---- Toasts ----
export function toast(msg, kind = 'ok') {
  let box = document.getElementById('toasts');
  if (!box) { box = h('div', { id: 'toasts', role: 'status', 'aria-live': 'polite' }); document.body.appendChild(box); }
  const t = h('div', { class: 'toast toast-' + kind }, icon(kind === 'error' ? 'alert' : kind === 'pending' ? 'clock' : 'check', 16), h('span', null, msg));
  const hide = () => { t.classList.add('out'); setTimeout(() => t.remove(), 300); };
  // Errors stay longer, are read out at once, and can be dismissed.
  if (kind === 'error') { t.setAttribute('role', 'alert'); t.append(h('button', { type: 'button', class: 'toast-x', 'aria-label': 'Dismiss', onclick: hide }, icon('x', 16))); }
  box.appendChild(t);
  setTimeout(hide, kind === 'error' ? 10000 : 3500);
}

// ---- Dialogs ----
export function modal({ title, body, actions = [], wide = false, onClose }) {
  const prev = document.activeElement;
  let closed = false, busy = false, typed = false;
  const onTop = () => [...document.querySelectorAll('.overlay')].at(-1) === overlay;
  const close = (v) => {
    if (closed) return;
    closed = true;
    const top = onTop();
    open.delete(close);
    leave(overlay);
    document.removeEventListener('keydown', onKey);
    if (top) prev?.focus?.();
    onClose?.(v);
  };
  // Escape or a click outside: easy to do by accident, so ask first if they've typed something.
  const dismiss = async () => {
    if (busy) return;
    if (!typed || await confirmDialog('Discard what you typed?', "It hasn't been saved.", { ok: 'Discard', danger: true })) close(null);
  };
  const onKey = (e) => {
    if (!onTop()) return; // another dialog is open over this one
    if (e.key === 'Escape' && !e.defaultPrevented) dismiss();
    // Tab stays inside the dialog.
    if (e.key !== 'Tab') return;
    const all = [...form.querySelectorAll('a[href], button, input, select, textarea, summary')].filter((x) => !x.disabled && x.offsetParent);
    const first = all[0], last = all.at(-1), now = document.activeElement;
    if (!first) return;
    if (!form.contains(now) || now === form || now === (e.shiftKey ? first : last)) { e.preventDefault(); (e.shiftKey ? last : first).focus(); }
  };
  // While one is being saved, pressing again does nothing.
  const run = async (a, btn) => {
    if (!a.onClick) return close(a.value);
    if (busy) return;
    busy = true;
    btn.setAttribute('aria-busy', 'true');
    try { const r = await a.onClick(); if (r !== false) close(r); }
    finally { busy = false; btn.removeAttribute('aria-busy'); }
  };
  const btns = actions.map((a) => h('button', {
    class: 'btn ' + (a.kind || ''), type: a.submit ? 'submit' : 'button',
    onclick: a.submit ? null : (e) => run(a, e.currentTarget),
  }, a.label));
  const form = h('form', { class: 'modal' + (wide ? ' wide' : ''), role: 'dialog', 'aria-modal': 'true', 'aria-label': title, tabindex: -1, oninput: (e) => { if (e.target.type !== 'search') typed = true; }, onsubmit: (e) => {
    e.preventDefault();
    const i = actions.findIndex((x) => x.submit);
    if (i >= 0) run(actions[i], btns[i]);
  } },
    h('div', { class: 'modal-head' }, h('h2', null, title), h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Close', onclick: () => close(null) }, icon('x'))),
    h('div', { class: 'modal-body' }, body),
    actions.length ? h('div', { class: 'modal-foot' }, btns) : null,
  );
  const overlay = h('div', { class: 'overlay', onmousedown: (e) => { if (e.target === overlay) { e.preventDefault(); dismiss(); } } }, form);
  document.body.appendChild(overlay);
  open.set(close, () => typed);
  document.addEventListener('keydown', onKey);
  setTimeout(() => (form.querySelector('[autofocus], input, select, textarea, .btn.primary') || form).focus(), 30);
  return { close, el: form };
}

// closeDialogs: the page under them is going away (the Back button), so they go too.
const open = new Map();
export function closeDialogs() { [...open.keys()].reverse().forEach((close) => close(null)); }
// unsavedDialog: whether an open dialog has something typed in it.
export function unsavedDialog() { return [...open.values()].some((typed) => typed()); }

// leave: a closing dialog fades out. It stops counting as a dialog at once, so nothing waits for it.
function leave(overlay) {
  overlay.className = 'overlay-out';
  overlay.inert = true;
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) overlay.remove();
  else setTimeout(() => overlay.remove(), 110);
}

export function confirmDialog(title, message, { ok = 'OK', danger = false } = {}) {
  return new Promise((resolve) => {
    modal({ title, body: h('p', null, message), onClose: (v) => resolve(!!v),
      actions: [{ label: 'Cancel', value: false }, { label: ok, kind: danger ? 'danger' : 'primary', value: true, submit: true }] });
  });
}

export function promptDialog(title, label, { ok = 'OK', placeholder = '', required = false } = {}) {
  return new Promise((resolve) => {
    const input = h('textarea', { rows: 3, placeholder, autofocus: true });
    modal({ title, body: field(label, input), onClose: (v) => resolve(v),
      actions: [{ label: 'Cancel', value: null }, { label: ok, kind: 'primary', submit: true, onClick: () => {
        if (required && !input.value.trim()) { fieldError(input, 'Please fill this in.'); input.focus(); return false; }
        return input.value.trim();
      } }] });
  });
}

// ---- Form helpers ----
let fid = 0;
export function field(label, input, hint) {
  const id = input.id || ('f' + ++fid);
  input.id = id;
  return h('div', { class: 'field' }, h('label', { for: id }, label), input, hint ? h('div', { class: 'hint' }, hint) : null);
}

// fieldError: say what's wrong right under the field. It goes away as soon as they type. An empty message clears it.
export function fieldError(input, msg) {
  const box = input.closest('.field, .scope') || input.parentElement;
  box.querySelector('.field-error')?.remove();
  input.removeAttribute('aria-invalid');
  if (!msg) return;
  box.append(h('div', { class: 'field-error', role: 'alert' }, msg));
  input.setAttribute('aria-invalid', 'true');
  input.addEventListener('input', () => fieldError(input, ''), { once: true });
}

// samePasswords: compares as soon as the second one is filled in. Returns a check to run before saving.
export function samePasswords(first, second) {
  const ok = () => {
    const same = first.value === second.value;
    fieldError(second, same ? '' : "The two passwords don't match.");
    return same;
  };
  [first, second].forEach((x) => x.addEventListener('change', () => { if (second.value) ok(); }));
  return () => { if (ok()) return true; second.focus(); return false; };
}

export function select(options, value, attrs = {}) {
  return h('select', attrs, options.map(([v, l]) => h('option', { value: v, selected: String(v) === String(value ?? '') }, l)));
}

export function emptyState(iconName, title, text, action) {
  return h('div', { class: 'empty' }, icon(iconName, 32), h('h3', null, title), text ? h('p', null, text) : null, action || null);
}

// focusSearch: ready to type straight away. Not on phones and tablets, where the keyboard would cover the list.
export function focusSearch(input) {
  if (!matchMedia('(pointer: coarse)').matches) setTimeout(() => input.focus({ preventScroll: true }), 0);
}

// once: while the action is running, pressing the button again does nothing.
export function once(fn) {
  let busy = false;
  return async (e) => {
    if (busy) return;
    const btn = e?.currentTarget;
    busy = true;
    btn?.setAttribute?.('aria-busy', 'true');
    try { return await fn(e); } finally { busy = false; btn?.removeAttribute?.('aria-busy'); }
  };
}

export function badge(text, kind = '') { return h('span', { class: 'badge ' + kind }, text); }

export function debounce(fn, ms = 250) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

export function spinner() { return h('div', { class: 'loading' }, h('div', { class: 'spin' })); }
