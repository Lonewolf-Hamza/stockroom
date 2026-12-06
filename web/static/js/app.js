import { h, clear, icon, setCurrency, spinner, toast } from './ui.js';
import { api, setUnauthorizedHandler } from './api.js';
import * as auth from './pages/auth.js';
import * as dashboard from './pages/dashboard.js';
import * as items from './pages/items.js';
import * as stock from './pages/stock.js';
import * as places from './pages/places.js';
import * as importer from './pages/import.js';
import * as approvals from './pages/approvals.js';
import * as team from './pages/team.js';
import * as history from './pages/history.js';
import * as settings from './pages/settings.js';

// Shared state for pages: the signed-in user and lookup lists.
export const state = { me: null, levels: {}, meta: { locations: [], all_locations: [], categories: [], units: [], pending: 0 } };

export const can = (perm) => state.levels[perm] === 'allow';
export const level = (perm) => state.levels[perm] || 'none';
export const isOwner = () => !!state.me?.is_owner;

export async function refreshMeta() {
  state.meta = await api.get('/api/meta');
  updatePendingBadge();
}

// ---- Routing ----
const routes = [
  ['/', dashboard.render],
  ['/items', items.renderList],
  ['/items/new', items.renderForm],
  ['/items/:id', items.renderDetail],
  ['/items/:id/edit', items.renderForm],
  ['/stock', stock.render],
  ['/stock/:mode', stock.render],
  ['/locations', places.renderLocations],
  ['/categories', places.renderCategories],
  ['/import', importer.render],
  ['/approvals', approvals.render],
  ['/team', team.render],
  ['/history', history.render],
  ['/settings', settings.render],
];

function match(path) {
  for (const [pattern, fn] of routes) {
    const pp = pattern.split('/'), xp = path.split('/');
    if (pp.length !== xp.length) continue;
    const params = {};
    if (pp.every((p, i) => (p.startsWith(':') ? ((params[p.slice(1)] = decodeURIComponent(xp[i])), true) : p === xp[i]))) return [fn, params];
  }
  return null;
}

export function go(path, { replace = false } = {}) {
  if (replace) history_.replaceState(null, '', path);
  else history_.pushState(null, '', path);
  route();
}
const history_ = window.history;

let main, renderSeq = 0;

async function route() {
  const path = location.pathname.replace(/\/+$/, '') || '/';
  const query = new URLSearchParams(location.search);

  if (path === '/setup' || path === '/login' || !state.me) {
    return renderPublic(path, query);
  }
  if (state.me.must_change_password) {
    return auth.renderForcePassword(document.getElementById('app'));
  }
  if (!main) buildShell();
  highlightNav(path);
  document.body.classList.remove('nav-open');

  const m = match(path);
  const seq = ++renderSeq;
  clear(main).appendChild(spinner());
  window.scrollTo(0, 0);
  if (!m) {
    clear(main).appendChild(h('div', { class: 'page' }, h('h1', null, 'Page not found'), h('p', null, h('a', { href: '/', 'data-link': true }, 'Go to the dashboard'))));
    return;
  }
  const [fn, params] = m;
  const page = h('div', { class: 'page' });
  try {
    await fn(page, params, query);
    if (seq !== renderSeq) return; // the person already went elsewhere
    clear(main).appendChild(page);
  } catch (e) {
    if (seq !== renderSeq || e.status === 401) return;
    clear(main).appendChild(h('div', { class: 'page' }, h('div', { class: 'notice error' }, icon('alert'), h('span', null, e.message))));
  }
}

async function renderPublic(path, query) {
  main = null;
  const root = clear(document.getElementById('app'));
  const status = await api.get('/api/status');
  if (status.needs_setup) return auth.renderSetup(root, query.get('token') || '', status);
  if (path === '/setup') return go('/login', { replace: true });
  return auth.renderLogin(root, status);
}

// ---- Shell: sidebar + content ----
let pendingBadge;

function navItems() {
  const n = [
    ['/', 'home', 'Dashboard', true],
    ['/items', 'box', 'Items', can('items.view')],
    ['/stock', 'arrows', 'Stock in / out', ['stock.receive', 'stock.issue', 'stock.transfer', 'stock.adjust'].some((p) => level(p) !== 'none')],
    ['/history', 'clock', 'History', can('items.view') || can('reports.view')],
    ['/locations', 'pin', 'Locations', can('items.view') || can('setup.manage')],
    ['/categories', 'tag', 'Categories & fields', can('setup.manage')],
    ['/import', 'upload', 'Import from Excel', level('data.import') !== 'none'],
    ['/approvals', 'inbox', isOwner() ? 'Approvals' : 'My requests', true],
    ['/team', 'users', 'Team & access', isOwner()],
    ['/settings', 'gear', 'Settings', true],
  ];
  return n.filter((x) => x[3]);
}

function buildShell() {
  const root = clear(document.getElementById('app'));
  const links = navItems().map(([href, ic, label]) => {
    const a = h('a', { href, 'data-link': true, class: 'nav-link' }, icon(ic), h('span', null, label));
    if (href === '/approvals') { pendingBadge = h('span', { class: 'nav-count', hidden: true }); a.appendChild(pendingBadge); }
    return a;
  });
  const sidebar = h('nav', { class: 'sidebar', 'aria-label': 'Main' },
    h('div', { class: 'brand' }, h('div', { class: 'logo' }, icon('box', 20)), h('div', null, h('div', { class: 'brand-name' }, 'Stockroom'), h('div', { class: 'brand-co' }, state.company || ''))),
    h('div', { class: 'nav' }, links),
    h('div', { class: 'me' },
      h('div', { class: 'avatar' }, (state.me.name || '?').slice(0, 1).toUpperCase()),
      h('div', { class: 'me-text' }, h('div', { class: 'me-name' }, state.me.name), h('div', { class: 'me-role' }, state.me.is_owner ? 'Owner' : state.me.username)),
      h('button', { class: 'icon-btn', title: 'Sign out', 'aria-label': 'Sign out', onclick: logout }, icon('logout')),
    ),
  );
  const topbar = h('header', { class: 'topbar' },
    h('button', { class: 'icon-btn', 'aria-label': 'Menu', onclick: () => document.body.classList.toggle('nav-open') }, icon('menu')),
    h('div', { class: 'brand-name' }, 'Stockroom'));
  main = h('main', { class: 'content', id: 'main' });
  root.append(sidebar, h('div', { class: 'scrim', onclick: () => document.body.classList.remove('nav-open') }), h('div', { class: 'main-col' }, topbar, main));
  updatePendingBadge();
}

function highlightNav(path) {
  document.querySelectorAll('.nav-link').forEach((a) => {
    const href = a.getAttribute('href');
    a.classList.toggle('active', href === '/' ? path === '/' : path === href || path.startsWith(href + '/'));
  });
}

export function updatePendingBadge() {
  if (!pendingBadge) return;
  const n = state.meta.pending || 0;
  pendingBadge.hidden = !(isOwner() && n > 0);
  pendingBadge.textContent = n;
}

async function logout() {
  await api.post('/api/logout').catch(() => {});
  state.me = null;
  main = null;
  go('/login');
}

export async function loadMe() {
  try {
    const r = await api.get('/api/me');
    state.me = r.user;
    state.levels = r.levels;
    state.company = r.company;
    state.version = r.version;
    setCurrency(r.currency);
    document.title = (r.company ? r.company + ' · ' : '') + 'Stockroom';
    await refreshMeta();
    return true;
  } catch {
    state.me = null;
    return false;
  }
}

// After signing in or setup.
export async function enterApp(to = '/') {
  main = null;
  await loadMe();
  go(to, { replace: true });
}

// Shared by pages: show the result of an action that may need approval.
export function actionResult(res, doneMsg) {
  if (res._status === 202 || res.pending) {
    toast('Sent to the Owner for approval.', 'pending');
    return 'pending';
  }
  toast(doneMsg || 'Saved.');
  return 'done';
}

// ---- Start ----
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[data-link]');
  if (!a || e.metaKey || e.ctrlKey || e.shiftKey || a.target) return;
  e.preventDefault();
  go(a.getAttribute('href'));
});
window.addEventListener('popstate', route);
setUnauthorizedHandler(() => {
  if (state.me) { state.me = null; main = null; toast('Your session ended. Please sign in again.', 'error'); go('/login', { replace: true }); }
});

(async () => {
  await loadMe();
  route();
})();
