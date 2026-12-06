import { h, clear, icon, field, select, fmtQty, fmtMoney, fmtDate, emptyState, badge, debounce, confirmDialog, toast, MOVE_LABEL } from '../ui.js';
import { api, download } from '../api.js';
import { state, can, level, isOwner, go, actionResult, refreshMeta } from '../app.js';
import { moveQty, placeText } from './dashboard.js';

const PAGE = 100;

export async function renderList(page, _params, query) {
  const f = {
    q: query.get('q') || '', category: query.get('category') || '', location: query.get('location') || '',
    low: query.get('low') === '1', archived: query.get('archived') === '1',
  };
  const showCost = can('costs.view');
  const tbody = h('tbody');
  const countEl = h('span', { class: 'muted' });
  const more = h('button', { class: 'btn', hidden: true, onclick: () => load(true) }, 'Show more');
  let offset = 0, seq = 0;

  async function load(append = false) {
    const my = ++seq;
    if (!append) offset = 0;
    const p = new URLSearchParams({ limit: PAGE, offset });
    if (f.q) p.set('q', f.q);
    if (f.category) p.set('category', f.category);
    if (f.location) p.set('location', f.location);
    if (f.low) p.set('low', '1');
    if (f.archived) p.set('archived', '1');
    const r = await api.get('/api/items?' + p);
    if (my !== seq) return;
    if (!append) clear(tbody);
    r.items.forEach((it) => tbody.appendChild(row(it)));
    offset += r.items.length;
    more.hidden = offset >= r.total;
    countEl.textContent = `${fmtQty(r.total)} item${r.total === 1 ? '' : 's'}`;
    if (r.total === 0) tbody.appendChild(h('tr', null, h('td', { colspan: 9 }, emptyState('box',
      f.q || f.category || f.location || f.low ? 'No items match' : f.archived ? 'No deleted items' : 'No items yet',
      f.q ? 'Try a different search, or clear the filters.' : null))));
    // Keep the address in sync so the view can be bookmarked or shared.
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v) qs.set(k, v === true ? '1' : v);
    history.replaceState(null, '', '/items' + (qs.toString() ? '?' + qs : ''));
  }

  function row(it) {
    return h('tr', { class: 'clickable', onclick: (e) => { if (!e.target.closest('a')) go(`/items/${it.id}`); } },
      h('td', null, h('a', { href: `/items/${it.id}`, 'data-link': true, class: 'strong' }, it.name), it.sku ? h('div', { class: 'muted small mono' }, it.sku) : null),
      h('td', { class: 'hide-sm' }, it.category || h('span', { class: 'muted' }, '–')),
      h('td', { class: 'num' }, h('span', { class: 'qty' + (it.qty <= 0 ? ' out' : it.low ? ' low' : '') }, fmtQty(it.qty)), ' ', h('span', { class: 'muted small' }, it.unit)),
      h('td', { class: 'num hide-sm' }, it.reorder_level ? fmtQty(it.reorder_level) : h('span', { class: 'muted' }, '–')),
      h('td', { class: 'num hide-sm' }, it.price ? fmtMoney(it.price) : h('span', { class: 'muted' }, '–')),
      showCost ? h('td', { class: 'num hide-md' }, it.cost ? fmtMoney(it.cost) : h('span', { class: 'muted' }, '–')) : null,
      showCost ? h('td', { class: 'num hide-md' }, fmtMoney(it.value)) : null,
    );
  }

  const search = h('input', { type: 'search', placeholder: 'Search name, SKU, barcode…', value: f.q, 'aria-label': 'Search items',
    oninput: debounce((e) => { f.q = e.target.value.trim(); load(); }, 200) });
  const catSel = select([['', 'All categories'], ...state.meta.categories.map((c) => [c.id, c.name])], f.category, { 'aria-label': 'Category', onchange: (e) => { f.category = e.target.value; load(); } });
  const locSel = select([['', 'All locations'], ...state.meta.locations.map((l) => [l.id, l.name])], f.location, { 'aria-label': 'Location', onchange: (e) => { f.location = e.target.value; load(); } });
  const lowChk = h('label', { class: 'chip' }, h('input', { type: 'checkbox', checked: f.low, onchange: (e) => { f.low = e.target.checked; load(); } }), 'Low stock only');
  const archChk = isOwner() ? h('label', { class: 'chip' }, h('input', { type: 'checkbox', checked: f.archived, onchange: (e) => { f.archived = e.target.checked; load(); } }), 'Deleted items') : null;

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Items'), countEl),
      h('div', { class: 'actions' },
        can('data.export') ? h('button', { class: 'btn', onclick: () => download('/api/export/items.xlsx').catch((e) => toast(e.message, 'error')) }, icon('download'), 'Export to Excel') : null,
        level('items.create') !== 'none' ? h('a', { class: 'btn primary', href: '/items/new', 'data-link': true }, icon('plus'), 'Add item') : null)),
    h('div', { class: 'toolbar' }, h('div', { class: 'search' }, icon('search', 16), search), catSel, locSel, lowChk, archChk),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null,
        h('th', null, 'Item'), h('th', { class: 'hide-sm' }, 'Category'), h('th', { class: 'num' }, 'In stock'), h('th', { class: 'num hide-sm' }, 'Reorder at'),
        h('th', { class: 'num hide-sm' }, 'Price'), showCost ? h('th', { class: 'num hide-md' }, 'Cost') : null, showCost ? h('th', { class: 'num hide-md' }, 'Value') : null)),
      tbody)),
    h('div', { class: 'center pad' }, more),
  );
  await load();
  setTimeout(() => search.focus(), 0);
}

export async function renderDetail(page, { id }) {
  const r = await api.get(`/api/items/${id}`);
  const it = r.item;
  const cat = state.meta.categories.find((c) => c.id === it.category_id);
  const showCost = can('costs.view');

  const stockBtns = [
    ['receive', 'in', 'Receive', 'stock.receive'], ['issue', 'out', 'Take out', 'stock.issue'],
    ['transfer', 'arrows', 'Move', 'stock.transfer'], ['count', 'count', 'Count', 'stock.adjust'],
  ].filter((b) => level(b[3]) !== 'none' && !it.archived)
    .map(([mode, ic, label]) => h('a', { class: 'btn', href: `/stock/${mode}?item=${it.id}`, 'data-link': true }, icon(ic), label));

  async function del() {
    const ok = await confirmDialog('Delete this item?', `${it.name} will be hidden from the item list. Its history is kept${isOwner() ? ' and you can restore it later' : ', and the Owner can restore it'}.`, { ok: 'Delete', danger: true });
    if (!ok) return;
    try {
      const res = await api.del(`/api/items/${it.id}`);
      if (actionResult(res, 'Item deleted.') === 'done') go('/items');
    } catch (e) { toast(e.message, 'error'); }
  }
  async function restore() {
    try { await api.post(`/api/items/${it.id}/restore`); toast('Item restored.'); go(`/items/${it.id}`, { replace: true }); } catch (e) { toast(e.message, 'error'); }
  }

  const details = [
    ['SKU / code', it.sku || '–'], ['Barcode', it.barcode || '–'], ['Category', it.category || '–'], ['Unit', it.unit],
    ['Selling price', it.price ? fmtMoney(it.price) : '–'],
    showCost ? ['Cost', it.cost ? fmtMoney(it.cost) : '–'] : null,
    showCost ? ['Stock value', fmtMoney(it.value)] : null,
    ['Reorder level', it.reorder_level ? fmtQty(it.reorder_level) + ' ' + it.unit : 'Not set'],
  ].filter(Boolean);
  // Custom fields: those defined on the category first, then any others the item has.
  const shown = new Set();
  (cat?.fields || []).forEach((fd) => { shown.add(fd.key); details.push([fd.label, it.custom[fd.key] || '–']); });
  Object.entries(it.custom).forEach(([k, v]) => { if (!shown.has(k) && v) details.push([k.replace(/_/g, ' '), v]); });

  page.append(
    h('a', { class: 'back', href: '/items', 'data-link': true }, '← Items'),
    h('div', { class: 'page-head' },
      h('div', null,
        h('h1', null, it.name, it.archived ? badge('Deleted', 'gray') : null),
        h('p', { class: 'muted' }, [it.sku, it.category].filter(Boolean).join(' · ') || ' ')),
      h('div', { class: 'actions' },
        level('items.edit') !== 'none' && !it.archived ? h('a', { class: 'btn', href: `/items/${it.id}/edit`, 'data-link': true }, icon('edit'), 'Edit') : null,
        level('items.delete') !== 'none' && !it.archived ? h('button', { class: 'btn ghost danger-text', onclick: del }, icon('trash'), 'Delete') : null,
        it.archived && isOwner() ? h('button', { class: 'btn primary', onclick: restore }, 'Restore item') : null)),
    h('div', { class: 'grid-detail' },
      h('section', { class: 'card' },
        h('div', { class: 'card-head' }, h('h2', null, 'In stock'), h('div', { class: 'big-qty' + (it.qty <= 0 ? ' out' : it.low ? ' low' : '') }, fmtQty(it.qty), h('span', null, ' ' + it.unit))),
        it.low ? h('div', { class: 'notice warn' }, icon('alert'), h('span', null, `At or below the reorder level (${fmtQty(it.reorder_level)}). Time to order more.`)) : null,
        r.stock.length ? h('table', { class: 'table' }, h('tbody', null, r.stock.map((s) => h('tr', null, h('td', null, s.location), h('td', { class: 'num mono' }, fmtQty(s.qty)))))) :
          h('p', { class: 'muted pad' }, 'None in stock.'),
        stockBtns.length ? h('div', { class: 'btn-row' }, stockBtns) : null),
      h('section', { class: 'card' },
        h('div', { class: 'card-head' }, h('h2', null, 'Details')),
        h('dl', { class: 'details' }, details.map(([k, v]) => [h('dt', null, k), h('dd', null, v)])),
        it.description ? h('p', { class: 'desc' }, it.description) : null)),
    h('section', { class: 'card flush' },
      h('div', { class: 'card-head pad' }, h('h2', null, 'History')),
      r.movements.length === 0 ? h('p', { class: 'muted pad' }, 'No stock changes yet.') :
        h('table', { class: 'table' },
          h('thead', null, h('tr', null, h('th', null, 'When'), h('th', null, 'What'), h('th', { class: 'num' }, 'Qty'), h('th', { class: 'hide-sm' }, 'Who'), h('th', { class: 'hide-sm' }, 'Note'))),
          h('tbody', null, r.movements.map((m) => h('tr', null,
            h('td', { class: 'nowrap' }, fmtDate(m.created_at)),
            h('td', null, MOVE_LABEL[m.type] || m.type, h('span', { class: 'muted' }, placeText(m))),
            h('td', { class: 'num' }, moveQty(m)),
            h('td', { class: 'hide-sm' }, m.user || '–', m.approved_by ? h('div', { class: 'muted small' }, 'approved by ' + m.approved_by) : null),
            h('td', { class: 'hide-sm muted' }, [m.reference, m.note].filter(Boolean).join(' · ') || '')))))),
  );
}

export async function renderForm(page, { id }) {
  const editing = !!id;
  const perm = editing ? 'items.edit' : 'items.create';
  if (level(perm) === 'none') throw new Error("You don't have permission to do this.");
  await refreshMeta();
  const it = editing ? (await api.get(`/api/items/${id}`)).item : { name: '', sku: '', barcode: '', unit: 'pcs', cost: 0, price: 0, reorder_level: 0, description: '', custom: {}, category_id: null };
  const showCost = can('costs.view');

  const name = h('input', { value: it.name, required: true, autofocus: true, maxlength: 200 });
  const sku = h('input', { value: it.sku, class: 'mono', placeholder: 'Optional, must be unique' });
  const barcode = h('input', { value: it.barcode, class: 'mono', placeholder: 'Scan or type' });
  const unitList = h('datalist', { id: 'units' }, [...new Set(['pcs', 'box', 'kg', 'g', 'litre', 'ml', 'm', 'pack', 'pair', 'set', 'roll', 'carton', ...state.meta.units])].map((u) => h('option', { value: u })));
  const unit = h('input', { value: it.unit, list: 'units', required: true });
  const num = (v) => h('input', { type: 'number', min: 0, step: 'any', value: v || '', inputmode: 'decimal', placeholder: '0' });
  const cost = num(it.cost), price = num(it.price), reorder = num(it.reorder_level);
  const desc = h('textarea', { rows: 3 }, it.description);
  const catSel = select([['', 'No category'], ...state.meta.categories.map((c) => [c.id, c.name])], it.category_id || '');
  const customBox = h('div', { class: 'custom-fields' });
  const customInputs = {};

  function drawCustom() {
    clear(customBox);
    const c = state.meta.categories.find((x) => String(x.id) === catSel.value);
    const fields = c?.fields || [];
    for (const k of Object.keys(customInputs)) if (!fields.find((f) => f.key === k)) delete customInputs[k];
    if (!fields.length) return;
    customBox.append(h('h3', null, `${c.name} details`));
    const grid = h('div', { class: 'grid2' });
    fields.forEach((fd) => {
      const v = it.custom[fd.key] || '';
      let inp;
      if (fd.type === 'choice') inp = select([['', '–'], ...fd.choices.map((x) => [x, x])], v);
      else inp = h('input', { type: fd.type === 'number' ? 'number' : fd.type === 'date' ? 'date' : 'text', step: 'any', value: v });
      customInputs[fd.key] = inp;
      grid.append(field(fd.label, inp));
    });
    customBox.append(grid);
  }
  catSel.addEventListener('change', drawCustom);
  drawCustom();

  const openQty = num(0);
  const openLoc = select(state.meta.locations.map((l) => [l.id, l.name]), state.meta.locations[0]?.id);
  const btn = h('button', { class: 'btn primary', type: 'submit' }, editing ? 'Save changes' : 'Add item');
  const needsApproval = level(perm) === 'request';

  const form = h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    const custom = { ...it.custom };
    for (const [k, inp] of Object.entries(customInputs)) { if (inp.value.trim()) custom[k] = inp.value.trim(); else delete custom[k]; }
    const body = {
      name: name.value, sku: sku.value, barcode: barcode.value, unit: unit.value, description: desc.value,
      category_id: catSel.value ? Number(catSel.value) : null,
      cost: showCost ? Number(cost.value || 0) : it.cost, price: Number(price.value || 0), reorder_level: Number(reorder.value || 0), custom,
    };
    if (!editing && Number(openQty.value) > 0) { body.opening_qty = Number(openQty.value); body.opening_location_id = Number(openLoc.value); }
    btn.disabled = true;
    try {
      const res = editing ? await api.put(`/api/items/${id}`, body) : await api.post('/api/items', body);
      const out = actionResult(res, editing ? 'Changes saved.' : 'Item added.');
      if (out === 'pending') go(editing ? `/items/${id}` : '/items');
      else go(`/items/${editing ? id : res.result.id}`, { replace: true });
    } catch (ex) { toast(ex.message, 'error'); btn.disabled = false; }
  } },
  needsApproval ? h('div', { class: 'notice info' }, icon('inbox'), h('span', null, 'The Owner will need to approve this before it takes effect.')) : null,
  field('Name', name),
  h('div', { class: 'grid3' }, field('SKU / item code', sku), field('Barcode', barcode), field('Unit', unit, 'How you count it: pcs, box, kg…')),
  unitList,
  h('div', { class: 'grid3' }, field('Category', catSel), field('Selling price', price), showCost ? field('Cost', cost, 'What you pay per unit') : h('div')),
  h('div', { class: 'grid3' }, field('Reorder level', reorder, "Warn me when stock gets this low. Leave empty for no warning.")),
  customBox,
  field('Description', desc),
  !editing && state.meta.locations.length ? h('fieldset', null, h('legend', null, 'Opening stock (optional)'),
    h('div', { class: 'grid3' }, field('Quantity you have now', openQty), field('At location', openLoc))) : null,
  h('div', { class: 'form-foot' }, h('a', { class: 'btn ghost', href: editing ? `/items/${id}` : '/items', 'data-link': true }, 'Cancel'), btn));

  page.append(
    h('a', { class: 'back', href: editing ? `/items/${id}` : '/items', 'data-link': true }, editing ? '← ' + it.name : '← Items'),
    h('div', { class: 'page-head' }, h('h1', null, editing ? 'Edit item' : 'Add an item')),
    form);
}
