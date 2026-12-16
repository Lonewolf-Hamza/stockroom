import { h, clear, icon, field, select, fmtQty, fmtMoney, fmtDate, emptyState, badge, debounce, confirmDialog, toast, modal, fieldError, focusSearch, MOVE_LABEL } from '../ui.js';
import { api, download } from '../api.js';
import { state, can, level, isFull, hides, go, actionResult, refreshMeta, P, L, on, kindLabel, KINDS, KIND_HELP, seesHolders } from '../app.js';
import { moveQty, placeText } from './dashboard.js';
import { holderPicker, loadEmployees } from './holder.js';

const PAGE = 100;
const STATUS_KIND = { in_stock: 'blue', deployed: 'ok', repair: 'warn', reserved: 'gray', disposed: 'gray' };
const COND_KIND = { working: 'ok', partial: 'warn', not_working: 'danger', not_tested: 'gray' };
export const statusBadge = (s) => (s ? badge(state.meta.statuses[s] || s, STATUS_KIND[s] || '') : null);
export const condBadge = (c) => (c ? badge(state.meta.conditions[c] || c, COND_KIND[c] || '') : null);
const catOf = (id) => state.meta.categories.find((c) => c.id === Number(id));

export async function renderList(page, _params, query, place) {
  const keys = ['q', 'category', 'location', 'status', 'condition', 'kind', 'assigned', 'employee', 'user'];
  const f = Object.fromEntries(keys.map((k) => [k, query.get(k) || '']));
  ['low', 'archived', 'faulty', 'mine'].forEach((k) => { f[k] = query.get(k) === '1'; });
  const tbody = h('tbody');
  const thead = h('thead');
  const countEl = h('span', { class: 'muted' });
  const more = h('button', { class: 'btn', hidden: true, onclick: () => load(true) }, 'Show more');
  let offset = 0, seq = 0;
  let first = Math.min(500, Math.max(PAGE, place?.rows || 0)); // coming back: load as many rows as were showing

  // Asset view when looking at equipment; stock view otherwise.
  const assetMode = () => (f.category ? catOf(f.category)?.kind === 'asset' : f.kind === 'asset' || !!(f.status || f.condition || f.faulty || f.mine || f.assigned || f.employee || f.user));
  const customCols = () => (f.category ? (catOf(f.category)?.fields || []).filter((x) => !x.hidden).slice(0, 4) : []);

  function head() {
    const a = assetMode();
    clear(thead).append(h('tr', null,
      h('th', null, a ? 'Asset' : 'Item'),
      !f.category ? h('th', { class: 'hide-sm' }, 'Category') : null,
      a ? h('th', { class: 'hide-sm' }, 'Where') : h('th', { class: 'num' }, 'In stock'),
      a ? h('th', null, 'Status') : h('th', { class: 'num hide-sm' }, 'Reorder at'),
      a && !hides('assigned_to') ? h('th', { class: 'hide-md' }, 'Assigned to') : null,
      a ? customCols().map((c) => h('th', { class: 'hide-md' }, c.label)) : null,
      !a && !hides('price') ? h('th', { class: 'num hide-sm' }, 'Price') : null,
      !a && !hides('cost') ? h('th', { class: 'num hide-md' }, 'Value') : null));
  }

  async function load(append = false) {
    const my = ++seq;
    if (!append) { offset = 0; head(); }
    const p = new URLSearchParams({ limit: append ? PAGE : first, offset });
    for (const [k, v] of Object.entries(f)) if (v) p.set(k, v === true ? '1' : v);
    const r = await api.get(P('/items?' + p));
    if (my !== seq) return;
    if (!append) { clear(tbody); first = PAGE; }
    r.items.forEach((it) => tbody.appendChild(row(it)));
    offset += r.items.length;
    more.hidden = offset >= r.total;
    countEl.textContent = `${fmtQty(r.total)} ${assetMode() ? 'asset' : 'item'}${r.total === 1 ? '' : 's'}`;
    const filtered = Object.entries(f).some(([k, v]) => v && k !== 'archived');
    if (r.total === 0) tbody.appendChild(h('tr', null, h('td', { colspan: 9 }, emptyState('box',
      filtered ? 'Nothing matches' : f.archived ? 'No deleted items' : state.ownOnly ? 'Nothing is assigned to you' : 'No items yet',
      f.q ? 'Try part of the name or code, or clear the search and filters.' : filtered || f.archived ? null : state.ownOnly ? 'Equipment assigned to you will show up here.' : level('items.create') !== 'none' ? 'Add the first one, or bring in a list from Excel.' : null,
      filtered ? h('a', { class: 'btn', href: L('/items'), 'data-link': true }, 'Clear search and filters')
        : f.archived || state.ownOnly ? null
          : h('div', { class: 'btn-row center' },
            level('items.create') !== 'none' ? h('a', { class: 'btn', href: L('/items/new'), 'data-link': true }, icon('plus'), 'Add an item') : null,
            level('data.import') !== 'none' ? h('a', { class: 'btn', href: L('/import'), 'data-link': true }, icon('upload'), 'Import from Excel') : null)))));
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v) qs.set(k, v === true ? '1' : v);
    if ((f.employee || f.user) && query.get('name')) qs.set('name', query.get('name'));
    history.replaceState(null, '', L('/items') + (qs.toString() ? '?' + qs : ''));
  }

  function row(it) {
    const a = assetMode();
    const code = [it.sku, it.is_asset && it.serial ? 'S/N ' + it.serial : null].filter(Boolean).join(' · ');
    return h('tr', { class: 'clickable', onclick: (e) => { if (!e.target.closest('a')) go(L(`/items/${it.id}`)); } },
      h('td', null, h('a', { href: L(`/items/${it.id}`), 'data-link': true, class: 'strong' }, it.name), code ? h('div', { class: 'muted small mono' }, code) : null),
      !f.category ? h('td', { class: 'hide-sm' }, it.category || h('span', { class: 'muted' }, '–'), it.category_id ? h('div', { class: 'muted small' }, kindLabel(it.kind)) : null) : null,
      a ? h('td', { class: 'hide-sm small' }, it.location || h('span', { class: 'muted' }, '–'))
        : h('td', { class: 'num' }, it.is_asset ? h('span', { class: 'small' }, it.location || '–', it.assigned_to ? h('div', { class: 'muted' }, 'with ' + it.assigned_to) : null)
          : [h('span', { class: 'qty' + (it.qty <= 0 ? ' out' : it.low ? ' low' : '') }, fmtQty(it.qty)), ' ', h('span', { class: 'muted small' }, it.unit)]),
      a ? h('td', null, h('div', { class: 'badges' }, statusBadge(it.status), it.condition !== 'working' ? condBadge(it.condition) : null))
        : h('td', { class: 'num hide-sm' }, it.is_asset ? statusBadge(it.status) : it.reorder_level ? fmtQty(it.reorder_level) : h('span', { class: 'muted' }, '–')),
      a && !hides('assigned_to') ? h('td', { class: 'hide-md small' }, it.assigned_to || h('span', { class: 'muted' }, '–')) : null,
      a ? customCols().map((c) => h('td', { class: 'hide-md small' }, it.custom[c.key] || '')) : null,
      !a && !hides('price') ? h('td', { class: 'num hide-sm' }, it.price ? fmtMoney(it.price) : h('span', { class: 'muted' }, '–')) : null,
      !a && !hides('cost') ? h('td', { class: 'num hide-md' }, it.value != null ? fmtMoney(it.value) : '') : null);
  }

  const set = (k) => (e) => { f[k] = e.target.type === 'checkbox' ? e.target.checked : e.target.value; load(); };
  const search = h('input', { type: 'search', placeholder: seesHolders() ? 'Search name, code, serial, category, or a person\'s name, employee ID, phone, email…' : 'Search name, code, serial, brand, category…', value: f.q, 'aria-label': 'Search items',
    oninput: debounce((e) => { f.q = e.target.value.trim(); load(); }, 200) });
  const cats = state.meta.categories;
  const catSel = select([['', 'All categories'], ...cats.map((c) => [c.id, c.name])], f.category, { 'aria-label': 'Category', onchange: set('category') });
  const locSel = on('locations') ? select([['', 'All places'], ...state.meta.locations.map((l) => [l.id, l.path])], f.location, { 'aria-label': 'Location', onchange: set('location') }) : null;
  const kindSel = select([['', 'All kinds'], ...KINDS.map((k) => [k, kindLabel(k)])], f.kind, { 'aria-label': 'Kind', onchange: set('kind') });
  const hasAssets = cats.some((c) => c.kind === 'asset');
  const statusSel = hasAssets ? select([['', 'Any status'], ...Object.entries(state.meta.statuses)], f.status, { 'aria-label': 'Status', onchange: set('status') }) : null;
  const condSel = hasAssets ? select([['', 'Any condition'], ...Object.entries(state.meta.conditions)], f.condition, { 'aria-label': 'Condition', onchange: set('condition') }) : null;
  const assignedSel = hasAssets && seesHolders() ? select([['', 'Given out or not'], ['1', 'Given to someone (in use)'], ['0', 'Not given to anyone']], f.assigned, { 'aria-label': 'Given out', onchange: set('assigned') }) : null;
  // Looking at one person's things (from the Employees page): say whose, and offer to see everything again.
  const whose = f.employee || f.user ? h('div', { class: 'notice info' }, icon('badge'),
    h('span', null, 'Showing what ', h('b', null, query.get('name') || 'this person'), ' has.'),
    h('a', { href: L('/items'), 'data-link': true, class: 'go' }, 'Show everything')) : null;
  const chip = (k, label) => h('label', { class: 'chip' }, h('input', { type: 'checkbox', checked: f[k], onchange: set(k) }), label);

  // On a phone the filters are folded away behind a button, unless one is in use.
  const bar = h('div', { class: 'toolbar filters' + (['category', 'location', 'status', 'condition', 'kind', 'assigned', 'low', 'archived', 'faulty', 'mine'].some((k) => f[k]) ? ' open' : '') },
    h('div', { class: 'search' }, icon('search', 16), search),
    h('button', { type: 'button', class: 'btn filter-btn', onclick: (e) => e.currentTarget.setAttribute('aria-expanded', String(bar.classList.toggle('open'))) }, 'Filters', icon('chevron', 16)),
    kindSel, catSel, locSel, assignedSel, statusSel, condSel,
    hasAssets ? chip('faulty', 'Faulty') : null,
    !state.ownOnly && state.meta.people.some((p) => p.id === state.me.id) ? chip('mine', 'Mine') : null,
    cats.some((c) => c.kind !== 'asset') || !cats.length ? chip('low', 'Low stock') : null,
    isFull() ? chip('archived', 'Deleted') : null);
  bar.querySelector('.filter-btn').setAttribute('aria-expanded', String(bar.classList.contains('open')));

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, state.ownOnly ? 'My equipment' : 'Items & assets'), countEl),
      h('div', { class: 'actions' },
        can('data.export') ? h('button', { class: 'btn', onclick: () => download(P('/export/items.xlsx')).catch((e) => toast(e.message, 'error')) }, icon('download'), 'Export to Excel') : null,
        level('items.create') !== 'none' ? h('a', { class: 'btn primary', href: L('/items/new' + (f.category ? '?category=' + f.category : '')), 'data-link': true }, icon('plus'), 'Add') : null)),
    bar,     whose,
    h('div', { class: 'card flush' }, h('div', { class: 'scroll-x' }, h('table', { class: 'table' }, thead, tbody))),
    h('div', { class: 'center pad' }, more),
  );
  await load();
  if (!place) focusSearch(search);
}

export async function renderDetail(page, { id }) {
  const r = await api.get(P(`/items/${id}`));
  const it = r.item;
  const cat = catOf(it.category_id);
  const back = h('a', { class: 'back', href: L('/items' + (it.category_id ? '?category=' + it.category_id : '')), 'data-link': true }, '← ' + (it.category || 'Items'));
  const reload = () => go(L(`/items/${it.id}`), { replace: true });

  async function del() {
    const ok = await confirmDialog('Delete this item?', `${it.name} will be hidden from the list. Its history is kept and a manager can restore it.`, { ok: 'Delete', danger: true });
    if (!ok) return;
    try {
      const res = await api.del(P(`/items/${it.id}`));
      if (actionResult(res, 'Deleted.') === 'done') go(L('/items'));
    } catch (e) { toast(e.message, 'error'); }
  }
  async function restore() {
    try { await api.post(P(`/items/${it.id}/restore`)); toast('Restored.'); reload(); } catch (e) { toast(e.message, 'error'); }
  }

  const details = [];
  const add = (k, v, show = true) => { if (show) details.push([k, v || '–']); };
  if (it.is_asset) {
    add('Asset ID', it.sku); add('Brand', it.brand); add('Model', it.model); add('Serial number', it.serial, !hides('serial'));
    add('Barcode', it.barcode, !hides('barcode') && !!it.barcode);
    add('Purchase date', it.purchase_date, !hides('purchase')); add('Warranty until', warranty(it.warranty_expiry), !hides('purchase'));
    add('Cost', it.cost ? fmtMoney(it.cost) : '', !hides('cost'));
  } else {
    add('Code', it.sku); add('Barcode', it.barcode, !hides('barcode')); add('Category', it.category); add('Unit', it.unit);
    add('Selling price', it.price ? fmtMoney(it.price) : '', !hides('price'));
    add('Cost', it.cost ? fmtMoney(it.cost) : '', !hides('cost'));
    add('Stock value', it.value != null ? fmtMoney(it.value) : '', !hides('cost'));
    add('Reorder level', it.reorder_level ? fmtQty(it.reorder_level) + ' ' + it.unit : 'Not set');
  }
  const shown = new Set();
  (cat?.fields || []).forEach((fd) => { shown.add(fd.key); if (!fd.hidden) details.push([fd.label, it.custom[fd.key] || '–']); });
  Object.entries(it.custom).forEach(([k, v]) => { if (!shown.has(k) && v) details.push([k.replace(/_/g, ' '), v]); });

  const editBtn = level('items.edit') !== 'none' && !it.archived ? h('a', { class: 'btn', href: L(`/items/${it.id}/edit`), 'data-link': true }, icon('edit'), 'Edit') : null;
  const delBtn = level('items.delete') !== 'none' && !it.archived ? h('button', { class: 'btn ghost danger-text', onclick: del }, icon('trash'), 'Delete') : null;
  page.append(back,
    h('div', { class: 'page-head' },
      h('div', null,
        h('h1', null, it.name, ' ', it.archived ? badge('Deleted', 'gray') : null),
        h('p', { class: 'muted' }, [it.sku, it.category, it.category_id ? kindLabel(it.kind) : null].filter(Boolean).join(' · ') || ' ')),
      h('div', { class: 'actions' }, editBtn, delBtn, it.archived && isFull() ? h('button', { class: 'btn primary', onclick: restore }, 'Restore') : null)));

  const left = it.is_asset ? assetCard(it, r, reload) : stockCard(it, r);
  page.append(h('div', { class: 'grid-detail' }, left,
    h('section', { class: 'card' },
      h('div', { class: 'card-head' }, h('h2', null, 'Details')),
      h('dl', { class: 'details' }, details.map(([k, v]) => [h('dt', null, k), h('dd', null, v)])),
      it.description ? h('p', { class: 'desc' }, it.description) : null)));

  if (on('faults') && it.is_asset && (r.tickets.length || can('tickets.create'))) {
    page.append(h('section', { class: 'card flush' },
      h('div', { class: 'card-head pad' }, h('h2', null, 'Faults & repairs'),
        can('tickets.create') && !it.archived ? h('button', { class: 'btn small', onclick: () => reportFault(it, reload) }, icon('alert', 14), 'Report a fault') : null),
      r.tickets.length === 0 ? h('p', { class: 'muted pad' }, 'No faults reported.') :
        h('table', { class: 'table' }, h('tbody', null, r.tickets.map((t) => h('tr', null,
          h('td', { class: 'nowrap mono small' }, '#' + t.number),
          h('td', null, t.description, t.action_taken ? h('div', { class: 'muted small' }, 'Action: ' + t.action_taken) : null),
          h('td', { class: 'hide-sm small' }, t.reported_by, h('div', { class: 'muted small' }, fmtDate(t.reported_at, false))),
          h('td', null, ticketBadge(t.status))))))));
  }

  page.append(h('section', { class: 'card flush' },
    h('div', { class: 'card-head pad' }, h('h2', null, 'History')),
    r.movements.length === 0 ? h('p', { class: 'muted pad' }, 'No changes yet.') :
      h('table', { class: 'table' },
        h('thead', null, h('tr', null, h('th', null, 'When'), h('th', null, 'What'), it.is_asset ? null : h('th', { class: 'num' }, 'Qty'), h('th', { class: 'hide-sm' }, 'Who'), h('th', { class: 'hide-sm' }, 'Note'))),
        h('tbody', null, r.movements.map((m) => h('tr', null,
          h('td', { class: 'nowrap' }, fmtDate(m.created_at)),
          h('td', null, MOVE_LABEL[m.type] || m.type, h('span', { class: 'muted' }, placeText(m))),
          it.is_asset ? null : h('td', { class: 'num' }, moveQty(m)),
          h('td', { class: 'hide-sm' }, m.user || '–', m.approved_by ? h('div', { class: 'muted small' }, 'approved by ' + m.approved_by) : null),
          h('td', { class: 'hide-sm muted' }, [m.reference, m.note].filter(Boolean).join(' · ') || '')))))));
}

function warranty(d) {
  if (!d) return '';
  const days = Math.round((new Date(d) - new Date()) / 86400000);
  if (isNaN(days)) return d;
  return d + (days < 0 ? ' (expired)' : days < 60 ? ` (${days} days left)` : '');
}

export function ticketBadge(s) {
  const k = { open: 'danger', in_progress: 'warn', waiting_parts: 'warn', resolved: 'ok', unrepairable: 'gray' }[s] || '';
  const l = { open: 'Open', in_progress: 'In progress', waiting_parts: 'Waiting for parts', resolved: 'Resolved', unrepairable: 'Unrepairable' }[s] || s;
  return badge(l, k);
}

// Quantities already seen, so a changed one can light up briefly.
const seenQty = new Map();

function stockCard(it, r) {
  const changed = seenQty.has(it.id) && seenQty.get(it.id) !== it.qty;
  seenQty.set(it.id, it.qty);
  const used = it.kind === 'consumable';
  const stockBtns = [
    ['receive', 'in', 'Receive', 'stock.receive'], ['issue', 'out', used ? 'Use' : 'Take out', 'stock.issue'],
    on('locations') ? ['transfer', 'arrows', 'Move', 'stock.transfer'] : null, ['count', 'count', 'Count', 'stock.adjust'],
  ].filter((b) => b && level(b[3]) !== 'none' && !it.archived)
    .map(([mode, ic, label], i, all) => h('a', { class: 'btn' + (mode === (all.some((b) => b[0] === 'issue') ? 'issue' : all[0][0]) ? ' primary' : ''), href: L(`/stock/${mode}?item=${it.id}`), 'data-link': true }, icon(ic), label));
  return h('section', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'In stock'), h('div', { class: 'big-qty' + (it.qty <= 0 ? ' out' : it.low ? ' low' : '') + (changed ? ' changed' : '') }, fmtQty(it.qty), h('span', null, ' ' + it.unit))),
    it.low ? h('div', { class: 'notice warn' }, icon('alert'), h('span', null, `At or below the reorder level (${fmtQty(it.reorder_level)}). Time to order more.`)) : null,
    !on('locations') ? (r.stock.length ? null : h('p', { class: 'muted pad' }, 'None in stock.')) :
    r.stock.length ? h('table', { class: 'table' }, h('tbody', null, r.stock.map((s) => h('tr', null, h('td', null, s.location), h('td', { class: 'num mono' }, fmtQty(s.qty)))))) :
      h('p', { class: 'muted pad' }, 'None in stock.'),
    stockBtns.length ? h('div', { class: 'btn-row' }, stockBtns) : null);
}

function assetCard(it, r, reload) {
  const btns = [];
  if (!it.archived) {
    if (level('assets.assign') !== 'none') btns.push(h('button', { class: 'btn primary', onclick: () => assignDialog(it, reload) }, icon('users'), 'Assign / status'));
    if (on('locations') && level('stock.transfer') !== 'none') btns.push(h('a', { class: 'btn', href: L(`/stock/transfer?item=${it.id}`), 'data-link': true }, icon('arrows'), 'Move'));
  }
  return h('section', { class: 'card' },
    h('div', { class: 'card-head' }, h('h2', null, 'Status')),
    h('div', { class: 'asset-status' }, statusBadge(it.status), condBadge(it.condition)),
    it.fault ? h('div', { class: 'notice warn' }, icon('alert'), h('span', null, it.fault, it.fault_date ? h('span', { class: 'muted' }, ' · since ' + it.fault_date) : null)) : null,
    h('dl', { class: 'details' },
      on('locations') ? [h('dt', null, 'Where'), h('dd', null, it.location || '–')] : null,
      hides('assigned_to') ? null : [h('dt', null, 'Assigned to'), h('dd', null, it.assigned_to || '–',
        (it.employee_id || it.assigned_user_id) && seesHolders() ? h('div', null, h('a', { class: 'small', 'data-link': true,
          href: L(`/items?${it.employee_id ? 'employee=' + it.employee_id : 'user=' + it.assigned_user_id}&name=${encodeURIComponent(it.assigned_to)}`) }, `Everything ${it.assigned_to} has`)) : null)]),
    btns.length ? h('div', { class: 'btn-row' }, btns) : null);
}

async function assignDialog(it, reload) {
  const status = select(Object.entries(state.meta.statuses), it.status);
  // Given to someone it's in use; back to nobody it's in stock. (Can still be changed by hand.)
  const holder = holderPicker(it, await loadEmployees(), { onChange: (someone) => {
    if (someone && status.value === 'in_stock') status.value = 'deployed';
    if (!someone && status.value === 'deployed') status.value = 'in_stock';
  } });
  const cond = select(Object.entries(state.meta.conditions), it.condition);
  const fault = h('input', { value: it.fault, placeholder: 'What is wrong (if anything)' });
  const loc = select([['', '– Keep where it is –'], ...state.meta.locations.map((l) => [l.id, l.path])], '');
  const note = h('input', { placeholder: 'Optional' });
  modal({ title: `${it.name}`, wide: true,
    body: h('div', null,
      level('assets.assign') === 'request' ? h('div', { class: 'notice info' }, icon('inbox'), h('span', null, 'This will need approval before it takes effect.')) : null,
      holder.el,
      h('div', { class: 'grid2' }, field('Status', status), field('Condition', cond)),
      field('Fault', fault),
      h('div', { class: 'grid2' }, on('locations') ? field('Move to', loc) : null, field('Note', note))),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
      if (!holder.check()) return false;
      const body = { status: status.value, condition: cond.value, fault: fault.value, note: note.value, ...holder.value() };
      if (loc.value) body.location_id = Number(loc.value);
      try { actionResult(await api.post(P(`/items/${it.id}/assign`), body), 'Saved.'); reload(); } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}

export function reportFault(it, done) {
  const desc = h('textarea', { rows: 3, required: true, autofocus: true, placeholder: 'What happened? e.g. Screen flickers, won\'t power on' });
  const by = h('input', { value: state.me.name });
  modal({ title: it ? `Report a fault: ${it.name}` : 'Report a fault',
    body: h('div', null, field('What is wrong?', desc), field('Reported by', by)),
    actions: [{ label: 'Cancel' }, { label: 'Report fault', kind: 'primary', submit: true, onClick: async () => {
      if (!desc.value.trim()) { fieldError(desc, 'Say what is wrong.'); desc.focus(); return false; }
      try {
        const r = await api.post(P('/tickets'), { item_id: it?.id || 0, description: desc.value, reported_by: by.value });
        toast(`Fault #${r.number} reported.`); done?.();
      } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}

export async function renderForm(page, { id }, query) {
  const editing = !!id;
  const perm = editing ? 'items.edit' : 'items.create';
  if (level(perm) === 'none') throw new Error("You don't have permission to do this.");
  await refreshMeta();
  const blank = { name: '', sku: '', barcode: '', unit: 'pcs', cost: 0, price: 0, reorder_level: 0, description: '', custom: {}, category_id: query?.get('category') ? Number(query.get('category')) : null,
    brand: '', model: '', serial: '', status: 'in_stock', condition: 'working', fault: '', assigned_to: '', assigned_user_id: null, purchase_date: '', warranty_expiry: '' };
  const it = editing ? (await api.get(P(`/items/${id}`))).item : blank;

  const inp = (v, attrs = {}) => h('input', { value: v || '', ...attrs });
  const num = (v) => h('input', { type: 'number', min: 0, step: 'any', value: v || '', inputmode: 'decimal', placeholder: '0' });
  const name = inp(it.name, { maxlength: 200 });
  const sku = inp(it.sku, { class: 'mono', placeholder: 'Optional, must be unique' });
  const barcode = inp(it.barcode, { class: 'mono', placeholder: 'Scan or type' });
  const unitList = h('datalist', { id: 'units' }, [...new Set(['pcs', 'box', 'kg', 'g', 'litre', 'ml', 'm', 'pack', 'pair', 'set', 'roll', 'carton', ...state.meta.units])].map((u) => h('option', { value: u })));
  const unit = inp(it.unit, { list: 'units' });
  const cost = num(it.cost), price = num(it.price), reorder = num(it.reorder_level);
  const desc = h('textarea', { rows: 3 }, it.description);
  const catSel = select([['', 'No category'], ...state.meta.categories.map((c) => [c.id, `${c.name} (${kindLabel(c.kind)})`])], it.category_id || '');
  const brand = inp(it.brand), model = inp(it.model), serial = inp(it.serial, { class: 'mono' });
  const status = select(Object.entries(state.meta.statuses), it.status || 'in_stock');
  const cond = select(Object.entries(state.meta.conditions), it.condition || 'working');
  const fault = inp(it.fault);
  const holder = hides('assigned_to') ? null : holderPicker(it, await loadEmployees(), { onChange: (someone) => {
    if (someone && status.value === 'in_stock') status.value = 'deployed';
    if (!someone && status.value === 'deployed') status.value = 'in_stock';
  } });
  const purchase = inp(it.purchase_date, { type: 'date' }), warrantyIn = inp(it.warranty_expiry, { type: 'date' });
  const customBox = h('div', { class: 'custom-fields' });
  const customInputs = {};
  const openQty = num(0);
  const openLoc = select(state.meta.locations.map((l) => [l.id, l.path]), state.meta.locations[0]?.id);

  const stockCost = field('Cost', cost, 'What you pay per unit'), assetCost = field('Cost', cost);
  const stockPart = h('div', null,
    h('div', { class: 'grid3' }, field('Code / SKU', sku), field('Barcode', barcode, null), field('Unit', unit, 'How you count it: pcs, box, kg…')), unitList,
    h('div', { class: 'grid3' }, hides('price') ? h('div') : field('Selling price', price), hides('cost') ? h('div') : stockCost,
      field('Reorder level', reorder, 'Warn me when stock gets this low.')));
  const assetPart = h('div', null,
    h('div', { class: 'grid3' }, field('Asset ID', sku), field('Brand', brand), field('Model', model)),
    h('div', { class: 'grid3' }, hides('serial') ? h('div') : field('Serial number', serial), field('Status', status), field('Condition', cond)),
    field('Fault (if any)', fault),
    holder?.el,
    h('div', { class: 'grid3' }, hides('purchase') ? h('div') : field('Purchase date', purchase), hides('purchase') ? h('div') : field('Warranty until', warrantyIn),
      hides('cost') ? h('div') : assetCost));
  const places = on('locations');
  const openLocField = field('At location', openLoc);
  const openPart = h('fieldset', null, h('legend', null, 'Opening stock (optional)'),
    h('div', { class: 'grid3' }, field('Quantity you have now', openQty), places ? openLocField : null));
  const assetLocPart = field('Where is it?', openLoc);
  const nameHint = h('div', { class: 'hint' });
  const kindHint = h('div', { class: 'hint' });
  const isAsset = () => catOf(catSel.value)?.kind === 'asset';

  function drawKind() {
    const a = isAsset();
    const c = catOf(catSel.value);
    kindHint.textContent = c ? `${kindLabel(c.kind)}: ${KIND_HELP[c.kind]}` : 'The category decides how the item is tracked: one by one, or counted.';
    stockPart.hidden = a; assetPart.hidden = !a;
    openPart.hidden = editing || a || !state.meta.locations.length;
    assetLocPart.hidden = editing || !a || !state.meta.locations.length || !places;
    // Asset ID and code share an input, and so do the two costs and the two places: move each one into the visible part.
    (a ? assetPart.querySelector('.grid3') : stockPart.querySelector('.grid3')).firstChild.append(sku);
    if (!hides('cost')) (a ? assetCost : stockCost).querySelector('label').after(cost);
    if (places) (a ? assetLocPart : openLocField).querySelector('label').after(openLoc);
    nameHint.textContent = a ? 'Optional: leave empty to use brand and model.' : '';
    name.required = !a;
  }
  function drawCustom() {
    clear(customBox);
    const c = catOf(catSel.value);
    const fields = (c?.fields || []).filter((fd) => !fd.hidden);
    for (const k of Object.keys(customInputs)) delete customInputs[k];
    if (!fields.length) return;
    customBox.append(h('h3', null, `${c.name} details`));
    const grid = h('div', { class: 'grid3' });
    fields.forEach((fd) => {
      const v = it.custom[fd.key] || '';
      const el = fd.type === 'choice' ? select([['', '–'], ...fd.choices.map((x) => [x, x])], v)
        : h('input', { type: fd.type === 'number' ? 'number' : fd.type === 'date' ? 'date' : 'text', step: 'any', value: v });
      customInputs[fd.key] = el;
      grid.append(field(fd.label, el));
    });
    customBox.append(grid);
  }
  catSel.addEventListener('change', () => { drawKind(); drawCustom(); });

  const btn = h('button', { class: 'btn primary', type: 'submit' }, editing ? 'Save changes' : 'Add');
  const cancelHref = editing ? L(`/items/${id}`) : L('/items');
  const form = h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    const custom = { ...it.custom };
    for (const [k, el] of Object.entries(customInputs)) { if (el.value.trim()) custom[k] = el.value.trim(); else delete custom[k]; }
    const a = isAsset();
    const body = {
      name: name.value, sku: sku.value, barcode: barcode.value, unit: unit.value, description: desc.value,
      category_id: catSel.value ? Number(catSel.value) : null,
      cost: Number(cost.value || 0), price: Number(price.value || 0), reorder_level: Number(reorder.value || 0), custom,
    };
    if (a && holder && !holder.check()) return;
    if (a) Object.assign(body, { brand: brand.value, model: model.value, serial: serial.value, status: status.value, condition: cond.value, fault: fault.value,
      purchase_date: purchase.value, warranty_expiry: warrantyIn.value }, holder ? holder.value() : {});
    // With Sites & locations off, the server puts it in the one place.
    if (!editing && a && places && openLoc.value) body.opening_location_id = Number(openLoc.value);
    if (!editing && !a && Number(openQty.value) > 0) { body.opening_qty = Number(openQty.value); if (places) body.opening_location_id = Number(openLoc.value); }
    btn.disabled = true;
    try {
      const res = editing ? await api.put(P(`/items/${id}`), body) : await api.post(P('/items'), body);
      const out = actionResult(res, editing ? 'Changes saved.' : 'Added.');
      if (out === 'pending') go(editing ? L(`/items/${id}`) : L('/items'));
      else go(L(`/items/${editing ? id : res.result.id}`), { replace: true });
    } catch (ex) { toast(ex.message, 'error'); btn.disabled = false; }
  } },
  level(perm) === 'request' ? h('div', { class: 'notice info' }, icon('inbox'), h('span', null, 'A manager will need to approve this before it takes effect.')) : null,
  h('div', { class: 'grid2' }, h('div', { class: 'field' }, h('label', { for: catSel.id || (catSel.id = 'f-cat') }, 'Category'), catSel, kindHint), h('div', { class: 'field' }, h('label', { for: name.id || (name.id = 'f-name') }, 'Name'), name, nameHint)),
  stockPart, assetPart, customBox,
  field('Description / remarks', desc),
  openPart, assetLocPart,
  h('div', { class: 'form-foot' }, h('a', { class: 'btn ghost', href: cancelHref, 'data-link': true }, 'Cancel'), btn));
  drawKind();
  drawCustom();

  page.append(
    h('a', { class: 'back', href: cancelHref, 'data-link': true }, editing ? '← ' + it.name : '← Items'),
    h('div', { class: 'page-head' }, h('h1', null, editing ? 'Edit ' + it.name : 'Add an item')),
    form);
  setTimeout(() => (catSel.value ? name : catSel).focus(), 0);
}
