// Stock history (every movement) and the activity log (every change anyone made).
import { h, clear, icon, select, fmtDate, toast, emptyState, MOVE_LABEL } from '../ui.js';
import { api, download } from '../api.js';
import { state, can, P, L, on } from '../app.js';
import { moveQty, placeText } from './dashboard.js';

export async function render(page, _p, query) {
  const tabs = [];
  if (can('items.view')) tabs.push(['stock', 'Stock history']);
  if (can('reports.view')) tabs.push(['log', 'Activity log']);
  if (!tabs.length) throw new Error("You don't have access to history.");
  const tab = tabs.find((t) => t[0] === query.get('tab'))?.[0] || tabs[0][0];
  page.append(
    h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'History'), h('p', { class: 'muted' }, 'Every change in this project is recorded: what, who, and when.')),
      tab === 'stock' && can('data.export') ? h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => download(P('/export/movements.xlsx')).catch((e) => toast(e.message, 'error')) }, icon('download'), 'Export to Excel')) : null),
    tabs.length > 1 ? h('div', { class: 'tabs' }, tabs.map(([k, l]) => h('a', { class: 'tab' + (k === tab ? ' active' : ''), href: L('/history?tab=' + k), 'data-link': true }, l))) : null);
  if (tab === 'stock') await stockHistory(page); else await activityLog(page);
}

async function stockHistory(page) {
  const f = { type: '', location: '' };
  const tbody = h('tbody');
  const limitNote = h('p', { class: 'muted small center', hidden: true }, 'Showing the latest 300. Choose a kind or location to see older ones' + (can('data.export') ? ', or export to Excel for all of them.' : '.'));
  async function load() {
    const p = new URLSearchParams({ limit: 300 });
    if (f.type) p.set('type', f.type);
    if (f.location) p.set('location', f.location);
    const { movements } = await api.get(P('/movements?' + p));
    clear(tbody);
    limitNote.hidden = movements.length < 300;
    if (!movements.length) tbody.append(h('tr', null, h('td', { colspan: 6 }, emptyState('clock', 'No stock changes found', null))));
    movements.forEach((m) => tbody.append(h('tr', null,
      h('td', { class: 'nowrap' }, fmtDate(m.created_at)),
      h('td', null, h('span', { class: 'dot ' + m.type }), MOVE_LABEL[m.type] || m.type),
      h('td', null, h('a', { href: L(`/items/${m.item_id}`), 'data-link': true }, m.item_name), h('span', { class: 'muted' }, placeText(m))),
      h('td', { class: 'num' }, moveQty(m)),
      h('td', { class: 'hide-sm' }, m.user || '–', m.approved_by ? h('div', { class: 'muted small' }, 'approved by ' + m.approved_by) : null),
      h('td', { class: 'hide-md muted small' }, [m.reference, m.note].filter(Boolean).join(' · ')))));
  }
  page.append(
    h('div', { class: 'toolbar' },
      select([['', 'All kinds'], ...Object.entries(MOVE_LABEL)], '', { 'aria-label': 'Kind', onchange: (e) => { f.type = e.target.value; load(); } }),
      on('locations') ? select([['', 'All locations'], ...state.meta.locations.map((l) => [l.id, l.path])], '', { 'aria-label': 'Location', onchange: (e) => { f.location = e.target.value; load(); } }) : null),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'When'), h('th', null, 'Kind'), h('th', null, 'Item'), h('th', { class: 'num' }, 'Qty'), h('th', { class: 'hide-sm' }, 'Who'), h('th', { class: 'hide-md' }, 'Reference / note'))),
      tbody)), limitNote);
  await load();
}

async function activityLog(page) {
  const tbody = h('tbody');
  const more = h('button', { class: 'btn', onclick: () => load() }, 'Show older');
  let before = 0;
  async function load() {
    const { entries } = await api.get(P('/audit' + (before ? '?before=' + before : '')));
    entries.forEach((e) => tbody.append(h('tr', null,
      h('td', { class: 'nowrap' }, fmtDate(e.created_at)),
      h('td', null, e.user || 'System'),
      h('td', null, e.details || e.action))));
    if (entries.length) before = entries[entries.length - 1].id;
    more.hidden = entries.length < 100;
  }
  page.append(h('div', { class: 'card flush' }, h('table', { class: 'table' },
    h('thead', null, h('tr', null, h('th', null, 'When'), h('th', null, 'Who'), h('th', null, 'What'))), tbody)),
  h('div', { class: 'center pad' }, more));
  await load();
}
