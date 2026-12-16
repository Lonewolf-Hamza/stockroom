import { h, clear, icon, field, select, fmtQty, toast, debounce } from '../ui.js';
import { api } from '../api.js';
import { state, level, go, actionResult, refreshMeta, P, L, on } from '../app.js';

const MODES = [
  { key: 'receive', label: 'Receive', icon: 'in', perm: 'stock.receive', help: 'Stock coming in: deliveries, returns, production.', btn: 'Receive stock' },
  { key: 'issue', label: 'Take out', icon: 'out', perm: 'stock.issue', help: 'Stock going out: sales, use, damage, samples.', btn: 'Take out stock' },
  { key: 'transfer', label: 'Move', icon: 'arrows', perm: 'stock.transfer', help: 'Move stock from one location to another.', btn: 'Move stock' },
  { key: 'count', label: 'Count', icon: 'count', perm: 'stock.adjust', help: 'Enter what you actually counted. Stockroom records the difference.', btn: 'Save count' },
];

export async function render(page, params, query) {
  await refreshMeta();
  // Without Sites & locations everything is in one place: no locations to pick, nothing to move.
  const places = on('locations');
  const allowed = MODES.filter((m) => level(m.perm) !== 'none' && (places || m.key !== 'transfer'));
  if (!allowed.length) throw new Error("You don't have permission to change stock. Ask your project manager for access.");
  const mode = allowed.find((m) => m.key === params.mode) || allowed[0];
  const locs = state.meta.locations;
  if (places && !locs.length) throw new Error('There are no locations you can use yet. Ask your project manager to add one or give you access.');

  let item = null;
  const lastLoc = localStorage.getItem('stockroom.loc');
  const defLoc = locs.find((l) => String(l.id) === lastLoc)?.id ?? locs[0]?.id;

  const tabs = h('div', { class: 'tabs', role: 'tablist' }, allowed.map((m) =>
    h('a', { class: 'tab' + (m === mode ? ' active' : ''), href: L(`/stock/${m.key}`) + `${query.get('item') ? '?item=' + query.get('item') : ''}`, 'data-link': true, role: 'tab', 'aria-selected': m === mode ? 'true' : 'false' }, icon(m.icon, 16), m.label)));

  const itemBox = h('div', { class: 'picked' });
  const locOpts = locs.map((l) => [l.id, l.path]);
  const loc = select(locOpts, defLoc);
  const from = select(locOpts, defLoc);
  const to = select(locOpts, locs.find((l) => l.id !== defLoc)?.id ?? defLoc);
  const qty = h('input', { type: 'number', min: 0, step: 'any', inputmode: 'decimal', required: true, placeholder: '0' });
  const ref = h('input', { placeholder: mode.key === 'receive' ? 'Invoice / PO number' : mode.key === 'issue' ? 'Order / customer' : '' });
  const note = h('input', { placeholder: 'Optional' });
  const stockInfo = h('div', { class: 'stock-at muted small', 'aria-live': 'polite' });
  const btn = h('button', { class: 'btn primary', type: 'submit', disabled: true }, mode.btn);
  const why = h('span', { class: 'muted small' }, 'Pick an item first.');
  const fromField = field('From', from);
  const qtyField = field(mode.key === 'count' ? 'Quantity counted' : 'Quantity', qty);

  function qtyAt(id) { return item?.stock?.find((s) => s.location_id === Number(id))?.qty ?? 0; }
  function updateInfo() {
    clear(stockInfo);
    if (!item) return;
    if (item.item.is_asset) { stockInfo.append(`Now at: `, h('b', null, item.item.location || 'nowhere yet')); return; }
    if (!places) {
      stockInfo.append('In stock now: ', h('b', null, `${fmtQty(item.item.qty)} ${item.item.unit}`));
      if (mode.key === 'count') qty.placeholder = String(item.item.qty);
      after(item.item.qty);
      return;
    }
    const where = mode.key === 'transfer' ? from.value : loc.value;
    const locName = locs.find((l) => String(l.id) === String(where))?.path;
    stockInfo.append(`Now at ${locName}: `, h('b', null, `${fmtQty(qtyAt(where))} ${item.item.unit}`));
    if (mode.key === 'count') qty.placeholder = String(qtyAt(where));
    if (mode.key === 'transfer' && from.value === to.value) warn('From and To are the same place.');
    else after(qtyAt(where));
  }
  const warn = (msg) => stockInfo.append(h('div', { class: 'warn-text' }, msg));
  // What the stock will be once this is saved. Only a preview: the server still decides.
  function after(now) {
    if (qty.value === '') return;
    const n = Number(qty.value), unit = item.item.unit;
    if (mode.key === 'count') {
      const diff = n - now;
      stockInfo.append(' · Difference: ', h('b', null, `${diff > 0 ? '+' : ''}${fmtQty(diff)} ${unit}`));
      return;
    }
    const left = mode.key === 'receive' ? now + n : now - n;
    stockInfo.append(' · After this: ', h('b', null, `${fmtQty(left)} ${unit}`));
    if (mode.key !== 'receive' && left < -1e-9) warn(state.project.allow_negative ? 'This takes the stock below zero.' : `That's more than the ${fmtQty(now)} ${unit} there.`);
  }
  qty.addEventListener('input', updateInfo);
  [loc, from, to].forEach((s) => s.addEventListener('change', () => { localStorage.setItem('stockroom.loc', s === to ? from.value : s.value); updateInfo(); }));

  function setItem(r) {
    item = r;
    clear(itemBox);
    if (!r) { btn.disabled = true; why.hidden = false; fromField.hidden = false; qtyField.hidden = false; qty.required = true; picker.show(); updateInfo(); return; }
    picker.hide();
    const it = r.item;
    const asset = it.is_asset;
    if (asset && mode.key !== 'transfer') { toast(`${it.name} is a single piece of equipment. Use Move, or Assign on its page.`, 'error'); item = null; picker.show(); return; }
    fromField.hidden = asset; qtyField.hidden = asset; qty.required = !asset;
    if (mode.key === 'issue') btn.textContent = it.kind === 'consumable' ? 'Record as used' : mode.btn;
    itemBox.append(h('div', { class: 'picked-item' },
      h('div', null, h('div', { class: 'strong' }, it.name), h('div', { class: 'muted small' }, [it.sku, asset ? (it.location || 'not at any location') : `${fmtQty(it.qty)} ${it.unit} in stock`].filter(Boolean).join(' · '))),
      h('button', { type: 'button', class: 'btn ghost small', onclick: () => { setItem(null); picker.focus(); } }, 'Change')));
    btn.disabled = false; why.hidden = true;
    updateInfo();
    qty.focus();
  }

  const picker = itemPicker(async (id) => { try { setItem(await api.get(P(`/items/${id}`))); } catch (e) { toast(e.message, 'error'); } });

  const form = h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    if (!item) return picker.focus();
    const body = { item_id: item.item.id, note: note.value, reference: ref.value };
    const n = Number(qty.value);
    // Without locations the server uses the one place, so no location is sent.
    if (mode.key === 'count') { if (places) body.location_id = Number(loc.value); body.counted = n; }
    else if (mode.key === 'transfer') { body.to_location_id = Number(to.value); if (!item.item.is_asset) { body.from_location_id = Number(from.value); body.qty = n; } }
    else { if (places) body.location_id = Number(loc.value); body.qty = n; }
    const path = mode.key === 'count' ? 'adjust' : mode.key;
    btn.disabled = true;
    try {
      const res = await api.post(P(`/stock/${path}`), body);
      actionResult(res, res.summary ? res.summary.replace(/^./, (c) => c.toUpperCase()) + '.' : 'Done.');
      // Ready for the next one: keep the location, clear the item. Handy with a barcode scanner.
      qty.value = ''; ref.value = ref.value; note.value = '';
      if (query.get('item')) go(L(`/items/${item.item.id}`));
      else { setItem(null); picker.focus(); }
    } catch (ex) { toast(ex.message, 'error'); btn.disabled = false; }
  } },
  level(mode.perm) === 'request' ? h('div', { class: 'notice info' }, icon('inbox'), h('span', null, 'A manager will need to approve this before the stock changes.')) : null,
  h('p', { class: 'muted' }, mode.help),
  h('div', { class: 'field' }, h('label', { for: picker.id }, 'Item'), picker.el, itemBox),
  mode.key === 'transfer'
    ? h('div', { class: 'grid2' }, fromField, field('To', to))
    : places ? field(mode.key === 'receive' ? 'Into location' : mode.key === 'issue' ? 'From location' : 'Location', loc) : null,
  stockInfo,
  h('div', { class: 'grid2' },
    qtyField,
    mode.key !== 'count' && mode.key !== 'transfer' ? field('Reference', ref) : h('div')),
  field('Note', note),
  h('div', { class: 'form-foot' }, why, btn));

  page.append(h('div', { class: 'page-head' }, h('h1', null, 'Stock in / out')), tabs, form);

  const pre = query.get('item');
  if (pre) { try { setItem(await api.get(P(`/items/${pre}`))); } catch { /* item gone */ } }
  else setTimeout(() => picker.focus(), 50);
}

let pickers = 0;

// itemPicker: type to search, or scan a barcode (scanners type the code and press Enter).
export function itemPicker(onPick) {
  const input = h('input', { type: 'search', placeholder: 'Search by name, code or serial, or scan a barcode', autocomplete: 'off', 'aria-label': 'Find item', role: 'combobox', 'aria-autocomplete': 'list', 'aria-expanded': 'false' });
  const list = h('ul', { class: 'picker-list', role: 'listbox', id: 'picker-' + ++pickers, hidden: true });
  input.setAttribute('aria-controls', list.id);
  input.id = list.id + '-find';
  let results = [], active = 0, seq = 0, none = '';

  function draw() {
    clear(list);
    list.hidden = results.length === 0 && !none;
    input.setAttribute('aria-expanded', String(results.length > 0));
    if (results.length) input.setAttribute('aria-activedescendant', `${list.id}-${active}`); else input.removeAttribute('aria-activedescendant');
    if (none) list.append(h('li', { class: 'none muted', role: 'status' }, `Nothing matches "${none}". Try part of the name or code.`));
    results.forEach((it, i) => list.appendChild(h('li', {
      class: i === active ? 'active' : '', role: 'option', id: `${list.id}-${i}`, 'aria-selected': String(i === active),
      onmousedown: (e) => { e.preventDefault(); pick(it.id); },
    }, h('span', null, it.name, it.sku ? h('span', { class: 'muted mono small' }, '  ' + it.sku) : null), h('span', { class: 'muted small' }, it.is_asset ? (it.serial || it.location || '') : `${fmtQty(it.qty)} ${it.unit}`))));
  }
  function pick(id) { results = []; none = ''; draw(); input.value = ''; onPick(id); }
  const search = debounce(async () => {
    const q = input.value.trim();
    const my = ++seq;
    if (!q) { results = []; none = ''; draw(); return; }
    const r = await api.get(P('/items?limit=8&q=' + encodeURIComponent(q))).catch(() => null);
    if (my !== seq) return;
    results = r ? r.items : []; none = r && !r.items.length ? q : ''; active = 0; draw();
  }, 150);

  input.addEventListener('input', search);
  input.addEventListener('blur', () => setTimeout(() => { list.hidden = true; }, 150));
  input.addEventListener('focus', () => { if (results.length || none) list.hidden = false; });
  input.addEventListener('keydown', async (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); active = Math.min(active + 1, results.length - 1); draw(); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); active = Math.max(active - 1, 0); draw(); }
    else if (e.key === 'Enter') {
      e.preventDefault();
      const code = input.value.trim();
      if (!code) return;
      // Exact barcode/SKU wins, so scanning always picks the right item.
      try { const r = await api.get(P('/items/lookup?code=' + encodeURIComponent(code))); return pick(r.item.id); } catch { /* not a code */ }
      if (results[active]) pick(results[active].id);
      else toast(`No item found for "${code}".`, 'error');
    }
  });
  const el = h('div', { class: 'picker' }, h('div', { class: 'search' }, icon('barcode', 16), input), list);
  return { el, id: input.id, focus: () => input.focus(), show: () => { el.hidden = false; }, hide: () => { el.hidden = true; } };
}
