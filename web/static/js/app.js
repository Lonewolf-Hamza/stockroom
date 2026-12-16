import { h, clear, icon, setCurrency, spinner, toast, closeDialogs, unsavedDialog, confirmDialog } from './ui.js';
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
import * as faults from './pages/faults.js';
import * as invoices from './pages/invoices.js';
import * as admin from './pages/admin.js';
import * as employees from './pages/employees.js';
import * as phone from './pages/phone.js';

// Shared state: who is signed in, the current project, and lookup lists for it.
export const state = {
  me: null, projects: [], version: '',
  pid: null, project: null, levels: {}, full: false, role: '', ownOnly: false, hidden: [],
  meta: { locations: [], all_locations: [], categories: [], units: [], people: [], pending: 0, statuses: {}, conditions: {} },
};

export const can = (perm) => state.levels[perm] === 'allow';
export const level = (perm) => state.levels[perm] || 'none';
export const isFull = () => state.full;
export const isAdmin = () => !!state.me?.is_admin;
export const hides = (field) => (field === 'cost' ? state.hidesCost : state.hidden.includes(field));
// on: whether the project uses a feature (invoices, faults, locations); the manager can switch them off.
export const on = (feature) => !(state.project?.features_off || []).includes(feature);
// kindLabel: what this project calls a kind of item (asset, stock, consumable).
const KIND_DEFAULTS = { asset: 'Assets', stock: 'Stock / spares', consumable: 'Accessories' };
export const kindLabel = (kind) => state.project?.kind_labels?.[kind] || KIND_DEFAULTS[kind] || kind;
export const KINDS = ['asset', 'stock', 'consumable'];
export const KIND_HELP = {
  asset: 'Tracked one by one and given to people: laptops, printers, servers.',
  stock: 'Counted, kept as spares or for sale.',
  consumable: 'Counted and used up: paper, connectors, clips.',
};

// seesHolders: whether this person may see who has what (and so the employees list).
export const seesHolders = () => can('items.view') && !hides('assigned_to') && !state.ownOnly;

// P builds an API path in the current project; L builds an app link in it.
export const P = (path) => `/api/p/${state.pid}${path}`;
export const L = (path = '') => `/p/${state.pid}${path}`;

export async function refreshMeta() {
  state.meta = await api.get(P('/meta'));
  updatePendingBadge();
}

async function loadProject(pid) {
  const r = await api.get(`/api/p/${pid}/project`);
  state.pid = pid;
  state.project = r.project;
  state.levels = r.levels;
  state.full = r.full;
  state.role = r.role;
  state.ownOnly = r.own_only;
  state.hidden = r.hidden || [];
  state.hidesCost = r.hides_cost;
  state.projectFeatures = r.features || [];
  setCurrency(r.project.currency);
  await refreshMeta();
  document.title = r.project.name + ' · Stockroom';
}

export async function reloadProject() {
  await loadProject(state.pid);
  main = null;
}

// ---- Routing ----
const projectRoutes = [
  ['', dashboard.render],
  ['/items', items.renderList],
  ['/items/new', items.renderForm],
  ['/items/:id', items.renderDetail],
  ['/items/:id/edit', items.renderForm],
  ['/stock', stock.render],
  ['/stock/:mode', stock.render],
  ['/faults', faults.render],
  ['/employees', employees.render],
  ['/invoices', invoices.renderList],
  ['/invoices/new', invoices.renderForm],
  ['/invoices/:id', invoices.renderView],
  ['/invoices/:id/edit', invoices.renderForm],
  ['/contacts', invoices.renderContacts],
  ['/locations', places.renderLocations],
  ['/categories', places.renderCategories],
  ['/import', importer.render],
  ['/approvals', approvals.render],
  ['/team', team.render],
  ['/history', history.render],
  ['/settings', settings.render],
];
const globalRoutes = [
  ['/', admin.renderHome],
  ['/projects', admin.renderProjects],
  ['/people', admin.renderPeople],
  ['/log', admin.renderLog],
  ['/account', settings.renderAccount],
  ['/phone', phone.render],
];

function match(routes, path) {
  for (const [pattern, fn] of routes) {
    const pp = pattern.split('/'), xp = path.split('/');
    if (pp.length !== xp.length) continue;
    const params = {};
    if (pp.every((p, i) => (p.startsWith(':') ? ((params[p.slice(1)] = decodeURIComponent(xp[i])), true) : p === xp[i]))) return [fn, params];
  }
  return null;
}

const history_ = window.history;
export function go(path, { replace = false } = {}) {
  if (replace) history_.replaceState(null, '', path);
  else {
    places_.set(location.href, { y: window.scrollY, rows: document.querySelectorAll('#main tr.clickable').length });
    history_.pushState(null, '', path);
  }
  route();
}
// Where they were on each page they left, so Back returns to the same spot in a long list.
const places_ = new Map();

let main, shellFor, renderSeq = 0, shown;

// place: set when coming back with the Back button.
async function route(place) {
  shown = location.href;
  const path = location.pathname.replace(/\/+$/, '') || '/';
  const query = new URLSearchParams(location.search);
  if (path === '/android') { main = null; return phone.renderLanding(document.getElementById('app')); }
  if (path === '/setup' || path === '/login' || !state.me) return renderPublic(path, query);
  if (state.me.must_change_password) return auth.renderForcePassword(document.getElementById('app'));

  let fn, params, pid = null;
  const pm = path.match(/^\/p\/(\d+)(\/.*)?$/);
  if (pm) {
    pid = Number(pm[1]);
    const m = match(projectRoutes, pm[2] || '');
    if (m) [fn, params] = m;
  } else {
    const m = match(globalRoutes, path);
    if (m) [fn, params] = m;
  }
  const seq = ++renderSeq;

  // Printable invoice: no app chrome.
  if (pid && /^\/invoices\/\d+\/print$/.test(pm[2] || '')) {
    main = null;
    if (state.pid !== pid) await loadProject(pid);
    return invoices.renderPrint(clear(document.getElementById('app')), Number(pm[2].split('/')[2]));
  }

  try {
    if (pid && state.pid !== pid) { await loadProject(pid); main = null; }
    if (!pid && state.pid && shellFor !== 'global') main = null;
  } catch (e) {
    state.pid = null;
    main = null;
    buildShell(null);
    clear(main).append(h('div', { class: 'page' }, h('div', { class: 'notice error' }, icon('alert'), h('span', null, e.message)), h('a', { href: '/', 'data-link': true }, 'Go to your projects')));
    return;
  }
  if (!pid) state.pid = null;
  if (!main) buildShell(pid);
  highlightNav(path);
  document.body.classList.remove('nav-open');
  clear(main).appendChild(spinner());
  window.scrollTo(0, 0);
  if (!fn) {
    clear(main).appendChild(h('div', { class: 'page' }, h('h1', null, 'Page not found'), h('p', null, h('a', { href: '/', 'data-link': true }, 'Go home'))));
    return;
  }
  const page = h('div', { class: 'page' });
  // Pages pass optional parts as null or arrays; skip the empties instead of printing them.
  page.append = (...kids) => { for (const k of kids.flat(Infinity)) if (k != null && k !== false) Element.prototype.append.call(page, k); };
  try {
    await fn(page, params, query, place);
    if (seq !== renderSeq) return;
    clear(main).appendChild(page);
    page.querySelectorAll('.tab.active').forEach((t) => t.setAttribute('aria-current', 'page'));
    if (place) window.scrollTo(0, place.y);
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

function projectNav() {
  const n = [
    ['', 'home', 'Dashboard', true],
    ['/items', 'box', state.ownOnly ? 'My equipment' : 'Items & assets', can('items.view')],
    ['/stock', 'arrows', 'Stock in / out', ['stock.receive', 'stock.issue', 'stock.transfer', 'stock.adjust'].some((p) => level(p) !== 'none')],
    ['/employees', 'badge', 'Employees', seesHolders()],
    ['/faults', 'alert', 'Faults & repairs', on('faults') && (can('items.view') || can('tickets.create') || can('tickets.manage'))],
    ['/invoices', 'receipt', 'Invoices & bills', on('invoices') && can('sales.view')],
    ['/history', 'clock', 'History', can('items.view') || can('reports.view')],
    ['/locations', 'pin', 'Sites & locations', on('locations') && (can('items.view') || can('setup.manage'))],
    ['/categories', 'tag', 'Categories & fields', can('setup.manage')],
    ['/import', 'upload', 'Import from Excel', level('data.import') !== 'none'],
    ['/approvals', 'inbox', isFull() ? 'Approvals' : 'My requests', true],
    ['/team', 'users', 'Team & access', isFull()],
    ['/settings', 'gear', 'Project settings', isFull()],
  ];
  return n.filter((x) => x[3]).map(([p, ic, label]) => [L(p), ic, label]);
}

// Inside the Android app, the Phone app page is where you connect to a different Stockroom.
const phoneLabel = () => (phone.inApp() ? 'Switch Stockroom' : 'Phone app');

function globalNav() {
  const n = [['/', 'grid', 'Projects']];
  if (isAdmin()) n.push(['/people', 'users', 'People'], ['/log', 'clock', 'Activity log (all)']);
  n.push(['/phone', 'phone', phoneLabel()]);
  n.push(['/account', 'lock', 'My password']);
  return n;
}

export function logoEl(p, size = 34) {
  if (p?.has_logo) return h('img', { class: 'logo-img', src: `/api/p/${p.id}/logo?v=${logoVersion}`, alt: '', width: size, height: size });
  return h('div', { class: 'logo', style: `width:${size}px;height:${size}px` }, (p?.name || 'S').slice(0, 1).toUpperCase());
}
let logoVersion = 1;
export function bumpLogo() { logoVersion++; }

function buildShell(pid) {
  shellFor = pid ? 'project' : 'global';
  const root = clear(document.getElementById('app'));
  const links = (pid ? projectNav() : globalNav()).map(([href, ic, label]) => {
    const a = h('a', { href, 'data-link': true, class: 'nav-link' }, icon(ic), h('span', null, label));
    if (href.endsWith('/approvals')) { pendingBadge = h('span', { class: 'nav-count', hidden: true }); a.appendChild(pendingBadge); }
    return a;
  });
  if (!pid) pendingBadge = null;

  const switcherMenu = h('div', { class: 'switch-menu', hidden: true },
    state.projects.map((p) => h('a', { href: `/p/${p.id}`, 'data-link': true, class: 'switch-item' + (p.id === pid ? ' on' : '') }, logoEl(p, 22), h('span', null, p.name))),
    h('a', { href: '/', 'data-link': true, class: 'switch-item all' }, icon('grid', 16), h('span', null, isAdmin() ? 'All projects & admin' : 'All my projects')));
  const openSwitcher = (open) => { switcherMenu.hidden = !open; switcher.setAttribute('aria-expanded', String(open)); };
  const switcher = h('button', { class: 'brand switch', type: 'button', 'aria-haspopup': 'true', 'aria-expanded': 'false', onclick: (e) => { e.stopPropagation(); openSwitcher(switcherMenu.hidden); } },
    pid ? logoEl(state.project) : h('div', { class: 'logo' }, icon('box', 20)),
    h('div', { class: 'brand-text' }, h('div', { class: 'brand-name' }, pid ? state.project.name : 'Stockroom'),
      h('div', { class: 'brand-co' }, pid ? roleLabel() : (isAdmin() ? 'Admin' : 'Your projects'))),
    icon('chevron', 16));
  document.addEventListener('click', () => openSwitcher(false));

  // Search from anywhere: names, codes, serials, categories, and who has it (name, employee ID, phone, email).
  const findBox = h('input', { type: 'search', placeholder: 'Search everything…', 'aria-label': 'Search everything', enterkeyhint: 'search' });
  const finder = pid && can('items.view') ? h('form', { class: 'nav-search', role: 'search', onsubmit: (e) => {
    e.preventDefault();
    const q = findBox.value.trim();
    if (q) { findBox.value = ''; findBox.blur(); go(L('/items?q=' + encodeURIComponent(q))); }
  } }, icon('search', 16), findBox) : null;
  if (finder) {
    document.onkeydown = (e) => {
      if (e.key === '/' && !e.ctrlKey && !e.metaKey && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName)) { e.preventDefault(); findBox.focus(); }
    };
  }

  const sidebar = h('nav', { class: 'sidebar', 'aria-label': 'Main', onkeydown: (e) => {
    if (e.key === 'Escape' && !switcherMenu.hidden) { openSwitcher(false); switcher.focus(); }
  } },
    h('div', { class: 'switch-wrap' }, switcher, switcherMenu),
    finder,
    h('div', { class: 'nav' }, links,
      pid && isAdmin() ? [h('div', { class: 'nav-sep' }, 'Admin'), ...globalNav().slice(0, 3).map(([href, ic, label]) => h('a', { href, 'data-link': true, class: 'nav-link' }, icon(ic), h('span', null, label)))] : null),
    h('div', { class: 'me' },
      h('div', { class: 'avatar' }, (state.me.name || '?').slice(0, 1).toUpperCase()),
      h('a', { class: 'me-text', href: '/account', 'data-link': true }, h('div', { class: 'me-name' }, state.me.name), h('div', { class: 'me-role' }, state.me.is_admin ? 'Admin' : state.me.username)),
      h('a', { class: 'icon-btn', href: '/phone', 'data-link': true, title: phoneLabel(), 'aria-label': phoneLabel() }, icon('phone')),
      h('button', { class: 'icon-btn', title: 'Sign out', 'aria-label': 'Sign out', onclick: logout }, icon('logout'))));
  const topbar = h('header', { class: 'topbar' },
    h('button', { class: 'icon-btn', 'aria-label': 'Menu', onclick: () => document.body.classList.toggle('nav-open') }, icon('menu')),
    h('div', { class: 'brand-name' }, pid ? state.project.name : 'Stockroom'));
  main = h('main', { class: 'content', id: 'main' });
  root.append(sidebar, h('div', { class: 'scrim', onclick: () => document.body.classList.remove('nav-open') }), h('div', { class: 'main-col' }, topbar, main));
  updatePendingBadge();
}

function roleLabel() {
  if (isAdmin()) return 'Admin';
  if (state.role === 'manager') return 'Project manager';
  return 'Member';
}

function highlightNav(path) {
  const links = [...document.querySelectorAll('.nav-link')];
  let best = null;
  for (const a of links) {
    const href = a.getAttribute('href');
    const hit = path === href || (href !== '/' && !/^\/p\/\d+$/.test(href) && path.startsWith(href + '/'));
    if (hit && (!best || href.length > best.getAttribute('href').length)) best = a;
  }
  links.forEach((a) => { a.classList.toggle('active', a === best); if (a === best) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current'); });
}

export function updatePendingBadge() {
  if (!pendingBadge) return;
  const n = state.meta.pending || 0;
  pendingBadge.hidden = !(isFull() && n > 0);
  pendingBadge.textContent = n;
}

async function logout() {
  await api.post('/api/logout').catch(() => {});
  state.me = null; state.pid = null; main = null;
  go('/login');
}

export async function loadMe() {
  try {
    const r = await api.get('/api/me');
    state.me = r.user;
    state.projects = r.projects;
    state.version = r.version;
    state.securitySet = r.security_set;
    return true;
  } catch {
    state.me = null;
    return false;
  }
}

// After signing in or setup.
export async function enterApp(to = '/') {
  main = null; state.pid = null;
  await loadMe();
  if (to === '/' && state.projects.length === 1 && !isAdmin()) to = `/p/${state.projects[0].id}`;
  go(to, { replace: true });
  if (state.me && !state.me.must_change_password && !state.securitySet) {
    toast('Tip: set up security questions under My password, so you can reset it yourself if you forget it.', 'pending');
  } else if (state.me) {
    phone.tip();
  }
}

export async function refreshProjects() {
  await loadMe();
  main = null;
}

// Shared by pages: show the result of an action that may need approval.
export function actionResult(res, doneMsg) {
  if (res._status === 202 || res.pending) {
    toast('Sent for approval. Nothing changes until a manager approves it.', 'pending');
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
let asking = false;
window.addEventListener('popstate', async () => {
  // Back with something typed in a dialog: stay on the page and ask first.
  if (asking || unsavedDialog()) {
    history_.pushState(null, '', shown);
    if (asking) return;
    asking = true;
    const discard = await confirmDialog('Discard what you typed?', "It hasn't been saved.", { ok: 'Discard', danger: true });
    asking = false;
    if (!discard) return;
    closeDialogs();
    return history_.back();
  }
  closeDialogs();
  route(places_.get(location.href));
});
setUnauthorizedHandler(() => {
  if (state.me) { state.me = null; main = null; toast('Your session ended. Please sign in again.', 'error'); go('/login', { replace: true }); }
});

(async () => {
  await loadMe();
  if (state.me && location.pathname === '/' && state.projects.length === 1 && !isAdmin()) history_.replaceState(null, '', `/p/${state.projects[0].id}`);
  route();
})();
