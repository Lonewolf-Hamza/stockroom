// The home screen (pick a project) and the Admin's pages: projects, people, the activity log across everything.
import { h, clear, icon, field, select, fmtDate, fmtQty, timeAgo, toast, modal, emptyState, badge, confirmDialog } from '../ui.js';
import { api, download } from '../api.js';
import { state, isAdmin, logoEl, refreshProjects, go } from '../app.js';
import { showCredentials, setPassword, suggestPassword } from './team.js';

export async function renderHome(page) {
  if (!isAdmin()) {
    page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'Your projects'), h('p', { class: 'muted' }, 'Choose one to open.'))));
    if (!state.projects.length) { page.append(emptyState('lock', "You haven't been added to a project yet", 'Ask the Admin or a project manager to add you.')); return; }
    page.append(h('div', { class: 'tiles' }, state.projects.map((p) => h('a', { class: 'tile project-tile', href: `/p/${p.id}`, 'data-link': true },
      h('div', { class: 'tile-head' }, logoEl(p, 40), h('h3', null, p.name)),
      h('div', { class: 'muted small' }, p.role === 'manager' ? 'You manage this project' : 'Member')))));
    return;
  }
  return renderProjects(page);
}

export async function renderProjects(page) {
  if (!isAdmin()) throw new Error('Only the Admin can see all projects.');
  const { projects } = await api.get('/api/projects');
  const active = projects.filter((p) => !p.archived), archived = projects.filter((p) => p.archived);
  function create() {
    const name = h('input', { required: true, autofocus: true, placeholder: 'e.g. IT Department, Head Office Store, Branch 2' });
    const cur = h('input', { value: 'PKR', maxlength: 3, style: 'text-transform:uppercase' });
    modal({ title: 'New project', body: h('div', null,
      h('p', { class: 'muted small' }, 'A project is a separate inventory with its own sites, items, team and invoices.'),
      h('div', { class: 'grid2' }, field('Name', name), field('Currency', cur))),
    actions: [{ label: 'Cancel' }, { label: 'Create project', kind: 'primary', submit: true, onClick: async () => {
      try { const r = await api.post('/api/projects', { name: name.value, currency: cur.value }); await refreshProjects(); toast('Project created.'); go(`/p/${r.id}`); }
      catch (e) { toast(e.message, 'error'); return false; }
    } }] });
  }
  const tile = (p) => h('a', { class: 'tile project-tile' + (p.archived ? ' dim' : ''), href: `/p/${p.id}`, 'data-link': true },
    h('div', { class: 'tile-head' }, logoEl(p, 40), h('h3', null, p.name), p.archived ? badge('Archived', 'gray') : null),
    h('div', { class: 'tile-stats' }, h('span', null, h('b', null, fmtQty(p.items)), ' items'), h('span', null, h('b', null, fmtQty(p.members)), ' people')),
    h('div', { class: 'muted small' }, p.managers ? 'Managed by ' + p.managers : 'No project manager yet'));
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Projects'), h('p', { class: 'muted' }, 'Each project is its own inventory. You can open all of them; others only see the ones they are added to.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: create }, icon('plus'), 'New project'))),
    active.length ? h('div', { class: 'tiles' }, active.map(tile)) : emptyState('grid', 'No projects yet', 'A project is one inventory: its own items, places and team.', h('button', { class: 'btn', onclick: create }, icon('plus'), 'New project')),
    archived.length ? [h('h2', { class: 'section-title' }, 'Archived'), h('div', { class: 'tiles' }, archived.map(tile))] : null);
}

export async function renderPeople(page) {
  if (!isAdmin()) throw new Error('Only the Admin can see everyone.');
  const { users } = await api.get('/api/users');
  const redraw = async () => { clear(page); await renderPeople(page); };
  function create() {
    const name = h('input', { required: true, autofocus: true });
    const username = h('input', { required: true, autocapitalize: 'none' });
    const password = h('input', { value: suggestPassword(), class: 'mono', required: true });
    modal({ title: 'New account', body: h('div', null,
      h('p', { class: 'muted small' }, 'Then add them to a project from that project\'s Team page.'),
      h('div', { class: 'grid3' }, field('Name', name), field('Username', username), field('Temporary password', password))),
    actions: [{ label: 'Cancel' }, { label: 'Create', kind: 'primary', submit: true, onClick: async () => {
      const b = { name: name.value, username: username.value, password: password.value };
      try { await api.post('/api/users', b); showCredentials(b); await redraw(); } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
  }
  async function toggle(u) {
    if (u.active && !(await confirmDialog(`Switch off ${u.name}?`, `${u.name} won't be able to sign in until you switch them back on. Nothing is deleted.`, { ok: 'Switch off', danger: true }))) return;
    try { await api.put(`/api/users/${u.id}`, { active: !u.active }); toast(u.active ? `${u.name} can no longer sign in.` : `${u.name} can sign in again.`); await redraw(); }
    catch (e) { toast(e.message, 'error'); }
  }
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'People'), h('p', { class: 'muted' }, 'Every account, and the projects each person is in. What they can do is set per project, on its Team page.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: create }, icon('plus'), 'New account'))),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'Person'), h('th', null, 'Projects'), h('th', { class: 'hide-sm' }, 'Last signed in'), h('th'))),
      h('tbody', null, users.map((u) => h('tr', { class: u.active ? '' : 'dim' },
        h('td', null, h('div', { class: 'strong' }, u.name, ' ', u.is_admin ? badge('Admin', 'blue') : null, !u.active ? badge('Switched off', 'gray') : null),
          h('div', { class: 'muted small' }, u.username)),
        h('td', { class: 'small' }, u.is_admin ? 'All projects' : u.projects.length ? h('div', { class: 'badges' }, u.projects.map((p) =>
          h('a', { href: `/p/${p.id}/team`, 'data-link': true, class: 'badge ' + (p.role === 'manager' ? 'blue' : '') }, p.name + (p.role === 'manager' ? ' · manager' : '')))) : h('span', { class: 'muted' }, 'None yet')),
        h('td', { class: 'hide-sm muted small' }, timeAgo(u.last_login)),
        h('td', { class: 'num nowrap' },
          h('button', { class: 'btn ghost small', onclick: () => setPassword(u) }, 'Password'),
          u.is_admin ? null : h('button', { class: 'btn ghost small', onclick: () => toggle(u) }, u.active ? 'Switch off' : 'Switch on'))))))));
}

export async function renderLog(page, _p, query) {
  if (!isAdmin()) throw new Error('Only the Admin can see the full activity log.');
  const [{ projects }, { users }] = await Promise.all([api.get('/api/projects'), api.get('/api/users')]);
  const f = { project: query.get('project') || '', user: query.get('user') || '' };
  const tbody = h('tbody');
  const more = h('button', { class: 'btn', onclick: () => load(true) }, 'Show older');
  let before = 0;
  async function load(append = false) {
    if (!append) { before = 0; clear(tbody); }
    const p = new URLSearchParams();
    if (before) p.set('before', before);
    if (f.project) p.set('project', f.project);
    if (f.user) p.set('user', f.user);
    const { entries } = await api.get('/api/audit?' + p);
    entries.forEach((e) => tbody.append(h('tr', null,
      h('td', { class: 'nowrap' }, fmtDate(e.created_at)),
      h('td', null, e.user || 'System'),
      h('td', { class: 'hide-sm' }, e.project ? badge(e.project) : h('span', { class: 'muted small' }, 'Accounts')),
      h('td', null, e.details || e.action))));
    if (!append && !entries.length) tbody.append(h('tr', null, h('td', { colspan: 4 }, emptyState('clock', 'Nothing logged yet', null))));
    if (entries.length) before = entries[entries.length - 1].id;
    more.hidden = entries.length < 100;
  }
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Activity log'), h('p', { class: 'muted' }, 'Everything anyone did, in every project: who, what, and when. Entries can\'t be edited or deleted.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => download('/api/backup').catch((e) => toast(e.message, 'error')) }, icon('download'), 'Download full backup'))),
    h('div', { class: 'toolbar' },
      select([['', 'All projects'], ...projects.map((p) => [p.id, p.name])], f.project, { 'aria-label': 'Project', onchange: (e) => { f.project = e.target.value; load(); } }),
      select([['', 'Everyone'], ...users.map((u) => [u.id, u.name])], f.user, { 'aria-label': 'Person', onchange: (e) => { f.user = e.target.value; load(); } })),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'When'), h('th', null, 'Who'), h('th', { class: 'hide-sm' }, 'Project'), h('th', null, 'What'))), tbody)),
    h('div', { class: 'center pad' }, more));
  await load();
}
