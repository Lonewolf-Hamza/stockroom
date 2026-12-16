// Faults & repairs: something breaks, someone reports it, someone fixes it.
import { h, clear, icon, field, select, fmtDate, fmtMoney, toast, modal, fieldError, emptyState } from '../ui.js';
import { api } from '../api.js';
import { state, can, hides, P, L } from '../app.js';
import { ticketBadge } from './items.js';
import { itemPicker } from './stock.js';

export async function render(page, _p, query) {
  const tab = query.get('status') || 'open';
  const list = h('div', { class: 'card flush' });
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Faults & repairs'), h('p', { class: 'muted' }, 'Report a problem with a device and follow it until it is fixed. The device\'s condition updates by itself.')),
      can('tickets.create') ? h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => newTicket(load) }, icon('plus'), 'Report a fault')) : null),
    h('div', { class: 'tabs' }, [['open', 'Open'], ['resolved', 'Resolved'], ['all', 'All']].map(([k, l]) =>
      h('a', { class: 'tab' + (tab === k ? ' active' : ''), href: L('/faults?status=' + k), 'data-link': true }, l))),
    list);

  async function load() {
    const { tickets, statuses } = await api.get(P('/tickets?status=' + tab));
    clear(list);
    if (!tickets.length) {
      list.append(emptyState('check', tab === 'open' ? 'No open faults' : 'Nothing here', tab === 'open' ? 'Everything reported has been dealt with.' : null,
        tab !== 'resolved' && can('tickets.create') ? h('button', { class: 'btn', onclick: () => newTicket(load) }, icon('plus'), 'Report a fault') : null));
      return;
    }
    list.append(h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, '#'), h('th', null, 'Device'), h('th', null, 'Fault'), h('th', { class: 'hide-sm' }, 'Reported'), h('th', null, 'Status'), h('th'))),
      h('tbody', null, tickets.map((t) => h('tr', null,
        h('td', { class: 'mono small' }, t.number),
        h('td', null, t.item_id ? h('a', { href: L(`/items/${t.item_id}`), 'data-link': true }, t.item_name) : h('span', { class: 'muted' }, 'General'),
          t.category ? h('div', { class: 'muted small' }, [t.category, t.item_sku].filter(Boolean).join(' · ')) : null),
        h('td', null, t.description,
          t.action_taken ? h('div', { class: 'muted small' }, 'Action: ' + t.action_taken) : null,
          t.vendor ? h('div', { class: 'muted small' }, 'Repaired by: ' + t.vendor) : null),
        h('td', { class: 'hide-sm small' }, t.reported_by, h('div', { class: 'muted small' }, fmtDate(t.reported_at))),
        h('td', null, ticketBadge(t.status), t.cost ? h('div', { class: 'muted small' }, fmtMoney(t.cost)) : null),
        h('td', { class: 'num' }, can('tickets.manage') ? h('button', { class: 'btn ghost small', onclick: () => update(t, statuses, load) }, 'Update') : null))))));
  }
  await load();
  if (query.get('new') === '1' && can('tickets.create')) newTicket(load);
}

function newTicket(done) {
  let item = null;
  const picked = h('div', { class: 'muted small' }, 'No device chosen: the fault will be logged without one.');
  const picker = itemPicker(async (id) => {
    try { item = (await api.get(P(`/items/${id}`))).item; picked.textContent = 'Device: ' + item.name + (item.sku ? ' (' + item.sku + ')' : ''); } catch (e) { toast(e.message, 'error'); }
  });
  const desc = h('textarea', { rows: 3, required: true, placeholder: 'What is wrong? e.g. Won\'t power on, port 4 dead' });
  const by = h('input', { value: state.me.name, placeholder: 'Your name, or who reported it' });
  modal({ title: 'Report a fault', wide: true,
    body: h('div', null, h('div', { class: 'field' }, h('label', { for: picker.id }, 'Which device?'), picker.el, picked), field('What is wrong?', desc), field('Reported by', by)),
    actions: [{ label: 'Cancel' }, { label: 'Report fault', kind: 'primary', submit: true, onClick: async () => {
      if (!desc.value.trim()) { fieldError(desc, 'Say what is wrong.'); desc.focus(); return false; }
      try {
        const r = await api.post(P('/tickets'), { item_id: item?.id || 0, description: desc.value, reported_by: by.value });
        toast(`Fault #${r.number} reported.`); await done();
      } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}

function update(t, statuses, done) {
  const status = select(Object.entries(statuses), t.status);
  const action = h('textarea', { rows: 2, placeholder: 'What was done' }, t.action_taken);
  const vendor = h('input', { value: t.vendor, placeholder: 'Who is repairing it (in-house, vendor name)' });
  const cost = h('input', { type: 'number', min: 0, step: 'any', value: t.cost || '', placeholder: '0' });
  modal({ title: `Fault #${t.number}` + (t.item_name ? ': ' + t.item_name : ''), wide: true,
    body: h('div', null,
      h('p', null, t.description),
      h('div', { class: 'grid2' }, field('Status', status, 'Resolved marks the device as working again. In progress marks it under repair.'), field('Repaired by', vendor)),
      field('Action taken', action),
      hides('cost') ? null : h('div', { class: 'grid2' }, field('Repair cost', cost))),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
      try {
        const body = { status: status.value, action_taken: action.value, vendor: vendor.value };
        if (!hides('cost')) body.cost = Number(cost.value || 0);
        await api.put(P(`/tickets/${t.id}`), body);
        toast('Fault updated.'); await done();
      } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}
