// Sales invoices (stock goes out) and supplier bills (stock comes in), plus customers & suppliers.
import { h, clear, icon, field, select, fmtQty, fmtMoney, fmtDate, toast, modal, emptyState, badge, confirmDialog, debounce, once } from '../ui.js';
import { api } from '../api.js';
import { state, can, level, go, actionResult, P, L, on } from '../app.js';

const KINDS = { sale: { title: 'Sales invoices', one: 'invoice', who: 'Customer', perm: 'sales.create', loc: 'Stock goes out of' },
  purchase: { title: 'Supplier bills', one: 'bill', who: 'Supplier', perm: 'purchases.create', loc: 'Stock comes into' } };
const STATUS = { draft: ['Draft', 'gray'], issued: ['Unpaid', 'warn'], paid: ['Paid', 'ok'], void: ['Void', 'danger'] };
const today = () => new Date().toISOString().slice(0, 10);
const statusBadge = (s) => badge(...(STATUS[s] || [s, '']));

export async function renderList(page, _p, query) {
  if (!can('sales.view')) throw new Error("You don't have access to invoices.");
  const kind = query.get('kind') === 'purchase' ? 'purchase' : 'sale';
  const K = KINDS[kind];
  const f = { status: query.get('status') || '', q: '' };
  const tbody = h('tbody');
  const unpaid = h('span', { class: 'muted' });

  async function load() {
    const p = new URLSearchParams({ kind });
    if (f.status) p.set('status', f.status);
    if (f.q) p.set('q', f.q);
    const r = await api.get(P('/invoices?' + p));
    clear(tbody);
    unpaid.textContent = r.unpaid ? `${fmtMoney(r.unpaid)} unpaid` : '';
    if (!r.invoices.length) tbody.append(h('tr', null, h('td', { colspan: 6 }, emptyState('receipt', f.q || f.status ? 'Nothing matches' : `No ${K.one}s yet`,
      f.q || f.status ? 'Try a different search or status.' : kind === 'sale' ? 'A sales invoice takes the items out of stock when you issue it.' : 'A supplier bill adds the items to stock and updates their cost when you record it.'))));
    r.invoices.forEach((v) => tbody.append(h('tr', { class: 'clickable', onclick: () => go(L(`/invoices/${v.id}`)) },
      h('td', null, h('a', { href: L(`/invoices/${v.id}`), 'data-link': true, class: 'strong mono' }, v.number || 'Draft')),
      h('td', null, v.contact?.name || h('span', { class: 'muted' }, '–'), v.reference ? h('div', { class: 'muted small' }, v.reference) : null),
      h('td', { class: 'hide-sm nowrap' }, v.date),
      h('td', { class: 'hide-sm nowrap' }, v.due_date || ''),
      h('td', null, statusBadge(v.status)),
      h('td', { class: 'num' }, fmtMoney(v.total)))));
  }

  const tabs = h('div', { class: 'tabs' }, Object.entries(KINDS).map(([k, x]) =>
    h('a', { class: 'tab' + (k === kind ? ' active' : ''), href: L('/invoices?kind=' + k), 'data-link': true }, x.title)),
    h('a', { class: 'tab', href: L('/contacts'), 'data-link': true }, 'Customers & suppliers'));
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Invoices & bills'), unpaid),
      level(K.perm) !== 'none' ? h('div', { class: 'actions' }, h('a', { class: 'btn primary', href: L('/invoices/new?kind=' + kind), 'data-link': true }, icon('plus'), 'New ' + K.one)) : null),
    tabs,
    h('div', { class: 'toolbar' },
      h('div', { class: 'search' }, icon('search', 16), h('input', { type: 'search', placeholder: 'Number, name or reference', 'aria-label': 'Search', oninput: debounce((e) => { f.q = e.target.value.trim(); load(); }, 200) })),
      select([['', 'Any status'], ...Object.entries(STATUS).map(([k, [l]]) => [k, l])], f.status, { 'aria-label': 'Status', onchange: (e) => { f.status = e.target.value; load(); } })),
    h('div', { class: 'card flush' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'Number'), h('th', null, K.who), h('th', { class: 'hide-sm' }, 'Date'), h('th', { class: 'hide-sm' }, 'Due'), h('th', null, 'Status'), h('th', { class: 'num' }, 'Total'))),
      tbody)));
  await load();
}

export async function renderForm(page, { id }, query) {
  const editing = !!id;
  const inv = editing ? (await api.get(P(`/invoices/${id}`))).invoice
    : { kind: query.get('kind') === 'purchase' ? 'purchase' : 'sale', contact_id: null, date: today(), due_date: '', location_id: state.meta.locations[0]?.id || null,
      reference: '', notes: '', discount: 0, tax_rate: state.project.tax_rate || 0, lines: [] };
  if (editing && inv.status !== 'draft') throw new Error('Only drafts can be edited.');
  const K = KINDS[inv.kind];
  if (level(K.perm) === 'none') throw new Error("You don't have permission to do this.");
  const { contacts } = await api.get(P('/contacts?kind=' + (inv.kind === 'sale' ? 'customer' : 'supplier')));

  const contactSel = select([['', '– Choose –'], ...contacts.map((c) => [c.id, c.name])], inv.contact_id || '');
  const addContact = h('button', { type: 'button', class: 'btn small ghost', onclick: () => contactDialog(null, inv.kind === 'sale' ? 'customer' : 'supplier', (c) => {
    contactSel.append(h('option', { value: c.id }, c.name)); contactSel.value = c.id;
  }) }, icon('plus', 14), 'New ' + K.who.toLowerCase());
  const date = h('input', { type: 'date', value: inv.date, required: true });
  const due = h('input', { type: 'date', value: inv.due_date });
  const locSel = select([['', '– None –'], ...state.meta.locations.map((l) => [l.id, l.path])], inv.location_id || '');
  const ref = h('input', { value: inv.reference, placeholder: inv.kind === 'sale' ? 'Order / PO number' : "Supplier's bill number" });
  const notes = h('textarea', { rows: 2 }, inv.notes);
  const discount = h('input', { type: 'number', min: 0, step: 'any', value: inv.discount || '', placeholder: '0' });
  const tax = h('input', { type: 'number', min: 0, max: 100, step: 'any', value: inv.tax_rate || '', placeholder: '0' });
  const totalsBox = h('div', { class: 'totals' });
  const footTotal = h('div', { class: 'foot-total' });
  const linesBody = h('tbody');
  const lines = [];

  function addLine(l = { item_id: null, description: '', qty: 1, unit_price: 0 }) {
    const line = { ...l };
    const desc = h('input', { value: l.description, placeholder: 'Description, or pick an item', 'aria-label': 'Description', oninput: () => { line.description = desc.value; } });
    const qty = h('input', { type: 'number', min: 0, step: 'any', value: l.qty, class: 'num', 'aria-label': 'Quantity', oninput: () => { line.qty = Number(qty.value); calc(); } });
    const price = h('input', { type: 'number', min: 0, step: 'any', value: l.unit_price || '', placeholder: '0', class: 'num', 'aria-label': 'Unit price', oninput: () => { line.unit_price = Number(price.value); calc(); } });
    const amount = h('td', { class: 'num mono', 'data-label': 'Amount' });
    const itemTag = h('div', { class: 'muted small' });
    const setTag = () => { itemTag.textContent = line.item_id ? '↳ stock item' + (l.item_sku || line.sku ? ' ' + (l.item_sku || line.sku) : '') : ''; };
    setTag();
    const pickBtn = h('button', { type: 'button', class: 'icon-btn', title: 'Pick an item from stock', 'aria-label': 'Pick an item', onclick: () => pickItem((it) => {
      line.item_id = it.id; line.sku = it.sku; desc.value = line.description = it.name;
      const p = inv.kind === 'sale' ? it.price : (it.cost ?? 0);
      if (p && !Number(price.value)) { price.value = p; line.unit_price = p; }
      if (it.is_asset) { qty.value = 1; line.qty = 1; }
      setTag(); calc();
    }) }, icon('box', 16));
    const tr = h('tr', null,
      h('td', null, h('div', { class: 'line-desc' }, desc, pickBtn), itemTag),
      h('td', { class: 'w-qty', 'data-label': 'Qty' }, qty), h('td', { class: 'w-price', 'data-label': 'Unit price' }, price), amount,
      h('td', null, h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Remove line', onclick: () => { tr.remove(); lines.splice(lines.indexOf(line), 1); calc(); } }, icon('x', 16))));
    line._amount = amount;
    lines.push(line);
    linesBody.append(tr);
    calc();
  }
  function calc() {
    let sub = 0;
    for (const l of lines) { const a = Math.round((Number(l.qty) || 0) * (Number(l.unit_price) || 0) * 100) / 100; l._amount.textContent = fmtMoney(a); sub += a; }
    const taxable = Math.max(0, sub - Number(discount.value || 0));
    const t = Math.round(taxable * Number(tax.value || 0)) / 100;
    clear(totalsBox).append(...[
      row('Subtotal', fmtMoney(sub)), Number(discount.value) ? row('Discount', '−' + fmtMoney(Number(discount.value))) : null,
      Number(tax.value) ? row(`Tax ${tax.value}%`, fmtMoney(t)) : null, row('Total', fmtMoney(taxable + t), 'grand')].filter(Boolean));
    clear(footTotal).append('Total ', h('b', null, fmtMoney(taxable + t)));
  }
  [discount, tax].forEach((x) => x.addEventListener('input', calc));
  (inv.lines.length ? inv.lines : [undefined]).forEach((l) => addLine(l));

  // Shared by both buttons, so only one save runs at a time.
  let saving = false;
  async function save(issue, btn) {
    if (saving) return;
    saving = true;
    btn?.setAttribute('aria-busy', 'true');
    const body = { kind: inv.kind, contact_id: contactSel.value ? Number(contactSel.value) : null, date: date.value, due_date: due.value,
      location_id: on('locations') && locSel.value ? Number(locSel.value) : null, reference: ref.value, notes: notes.value,
      discount: Number(discount.value || 0), tax_rate: Number(tax.value || 0),
      lines: lines.map((l) => ({ item_id: l.item_id, description: l.description, qty: Number(l.qty), unit_price: Number(l.unit_price) })) };
    try {
      const r = editing ? await api.put(P(`/invoices/${id}`), body) : await api.post(P('/invoices'), body);
      const vid = editing ? Number(id) : r.id;
      if (issue) {
        const res = await api.post(P(`/invoices/${vid}/issue`));
        actionResult(res, `${K.one[0].toUpperCase() + K.one.slice(1)} ${res.result?.number || ''} issued.`);
      } else toast('Draft saved.');
      go(L(`/invoices/${vid}`), { replace: true });
    } catch (e) { toast(e.message, 'error'); }
    finally { saving = false; btn?.removeAttribute('aria-busy'); }
  }

  page.append(
    h('a', { class: 'back', href: editing ? L(`/invoices/${id}`) : L('/invoices?kind=' + inv.kind), 'data-link': true }, '← ' + K.title),
    h('div', { class: 'page-head' }, h('h1', null, (editing ? 'Edit draft ' : 'New ') + K.one)),
    h('form', { class: 'card form', onsubmit: (e) => { e.preventDefault(); save(false, e.currentTarget.querySelector('.form-foot [type=submit]')); } },
      h('div', { class: 'grid3' },
        h('div', { class: 'field' }, h('label', { for: contactSel.id = 'f-contact' }, K.who), contactSel, addContact),
        field('Date', date), field('Due date', due, 'Optional')),
      h('div', { class: 'grid3' }, on('locations') ? field(K.loc, locSel, 'Used for lines that are stock items.') : null, field('Reference', ref)),
      h('table', { class: 'table lines' },
        h('thead', null, h('tr', null, h('th', null, 'Item / description'), h('th', { class: 'num' }, 'Qty'), h('th', { class: 'num' }, 'Unit price'), h('th', { class: 'num' }, 'Amount'), h('th'))),
        linesBody),
      h('button', { type: 'button', class: 'btn small', onclick: () => addLine() }, icon('plus', 14), 'Add line'),
      h('div', { class: 'grid2 top' },
        h('div', null, field('Notes (printed on the ' + K.one + ')', notes)),
        h('div', null, h('div', { class: 'grid2' }, field('Discount', discount), field('Tax %', tax)), totalsBox)),
      h('div', { class: 'notice info' }, icon('inbox'), h('span', null, inv.kind === 'sale'
        ? 'Saving keeps it as a draft. Stock only leaves when you issue the invoice.'
        : 'Saving keeps it as a draft. Stock is only added when you record the bill.')),
      h('div', { class: 'form-foot' }, footTotal,
        h('a', { class: 'btn ghost', href: editing ? L(`/invoices/${id}`) : L('/invoices?kind=' + inv.kind), 'data-link': true }, 'Cancel'),
        h('button', { class: 'btn', type: 'submit' }, 'Save draft'),
        h('button', { class: 'btn primary', type: 'button', onclick: (e) => save(true, e.currentTarget) }, inv.kind === 'sale' ? 'Save & issue' : 'Save & record'))));
}

function row(label, value, cls = '') { return h('div', { class: 'total-row ' + cls }, h('span', null, label), h('span', { class: 'mono' }, value)); }

function pickItem(onPick) {
  const input = h('input', { type: 'search', placeholder: 'Search by name, code or serial', autofocus: true });
  const list = h('ul', { class: 'pick-list' });
  const search = debounce(async () => {
    const r = await api.get(P('/items?limit=20&q=' + encodeURIComponent(input.value.trim()))).catch(() => ({ items: [] }));
    clear(list).append(...r.items.map((it) => h('li', null, h('button', { type: 'button', onclick: () => { m.close(); onPick(it); } },
      h('span', null, it.name, it.sku ? h('span', { class: 'muted mono small' }, '  ' + it.sku) : null),
      h('span', { class: 'muted small' }, it.is_asset ? (it.status ? state.meta.statuses[it.status] : '') : `${fmtQty(it.qty)} ${it.unit}`)))));
    if (!r.items.length) list.append(h('li', { class: 'muted pad' }, 'No items found.'));
  }, 150);
  input.addEventListener('input', search);
  const m = modal({ title: 'Pick an item', body: h('div', null, input, list) });
  search();
}

export async function renderView(page, { id }) {
  const { invoice: v } = await api.get(P(`/invoices/${id}`));
  const K = KINDS[v.kind];
  const reload = () => go(L(`/invoices/${id}`), { replace: true });
  const act = async (fn, msg) => { try { const r = await fn(); if (msg) actionResult(r, msg); reload(); } catch (e) { toast(e.message, 'error'); } };
  const canDo = level(K.perm) !== 'none';
  const btns = [h('a', { class: 'btn', href: L(`/invoices/${id}/print`), target: '_blank', rel: 'noopener' }, icon('print'), 'Print / PDF')];
  if (canDo && v.status === 'draft') {
    btns.push(h('a', { class: 'btn', href: L(`/invoices/${id}/edit`), 'data-link': true }, icon('edit'), 'Edit'),
      h('button', { class: 'btn primary', onclick: once(() => act(() => api.post(P(`/invoices/${id}/issue`)), v.kind === 'sale' ? 'Invoice issued.' : 'Bill recorded.')) }, icon('check'), v.kind === 'sale' ? 'Issue invoice' : 'Record bill'),
      h('button', { class: 'btn ghost danger-text', onclick: async () => {
        if (await confirmDialog('Delete this draft?', 'It has not been issued, so no stock is affected.', { ok: 'Delete', danger: true })) {
          try { await api.del(P(`/invoices/${id}`)); toast('Draft deleted.'); go(L('/invoices?kind=' + v.kind)); } catch (e) { toast(e.message, 'error'); }
        }
      } }, icon('trash'), 'Delete'));
  }
  if (can(K.perm) && (v.status === 'issued' || v.status === 'paid')) {
    btns.push(h('button', { class: 'btn', onclick: once(() => act(() => api.post(P(`/invoices/${id}/paid`), { paid: v.status !== 'paid' }), v.status === 'paid' ? 'Marked unpaid.' : 'Marked paid.')) },
      v.status === 'paid' ? 'Mark unpaid' : 'Mark paid'));
  }
  if (canDo && (v.status === 'issued' || v.status === 'paid')) {
    btns.push(h('button', { class: 'btn ghost danger-text', onclick: async () => {
      if (await confirmDialog(`Void ${v.number}?`, v.kind === 'sale' ? 'The items go back into stock. The invoice stays on record, marked void.' : 'The items are taken back out of stock. The bill stays on record, marked void.', { ok: 'Void', danger: true }))
        act(() => api.post(P(`/invoices/${id}/void`)), 'Voided.');
    } }, 'Void'));
  }
  page.append(
    h('a', { class: 'back', href: L('/invoices?kind=' + v.kind), 'data-link': true }, '← ' + K.title),
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, (v.number || 'Draft ' + K.one), ' ', statusBadge(v.status)),
        h('p', { class: 'muted' }, [v.contact?.name, v.date, v.created_by ? 'by ' + v.created_by : null].filter(Boolean).join(' · '))),
      h('div', { class: 'actions' }, btns)),
    h('div', { class: 'card' }, invoiceDoc(v, state.project)));
}

// The invoice itself, used on screen and when printing.
function invoiceDoc(v, p) {
  const K = KINDS[v.kind];
  return h('div', { class: 'invoice-doc' },
    h('div', { class: 'inv-top' },
      h('div', { class: 'inv-from' },
        p.has_logo ? h('img', { class: 'inv-logo', src: `/api/p/${p.id}/logo`, alt: '' }) : null,
        h('div', { class: 'strong' }, p.name),
        p.address ? h('div', { class: 'pre small' }, p.address) : null,
        h('div', { class: 'small' }, [p.phone, p.email].filter(Boolean).join(' · ')),
        p.tax_id ? h('div', { class: 'small' }, 'Tax no. ' + p.tax_id) : null),
      h('div', { class: 'inv-meta' },
        h('div', { class: 'inv-title' }, v.kind === 'sale' ? 'INVOICE' : 'BILL'),
        h('table', null, h('tbody', null,
          [['Number', v.number || 'Draft'], ['Date', v.date], v.due_date ? ['Due', v.due_date] : null, v.reference ? ['Reference', v.reference] : null,
            v.status === 'void' ? ['Status', 'VOID'] : v.status === 'paid' ? ['Status', 'Paid'] : null]
            .filter(Boolean).map(([a, b]) => h('tr', null, h('th', null, a), h('td', null, b))))))),
    v.contact ? h('div', { class: 'inv-to' },
      h('div', { class: 'muted small' }, v.kind === 'sale' ? 'Bill to' : 'From supplier'),
      h('div', { class: 'strong' }, v.contact.name),
      v.contact.address ? h('div', { class: 'pre small' }, v.contact.address) : null,
      h('div', { class: 'small' }, [v.contact.phone, v.contact.email].filter(Boolean).join(' · ')),
      v.contact.tax_id ? h('div', { class: 'small' }, 'Tax no. ' + v.contact.tax_id) : null) : null,
    h('table', { class: 'table inv-lines' },
      h('thead', null, h('tr', null, h('th', null, '#'), h('th', null, 'Description'), h('th', { class: 'num' }, 'Qty'), h('th', { class: 'num' }, 'Unit price'), h('th', { class: 'num' }, 'Amount'))),
      h('tbody', null, v.lines.map((l, i) => h('tr', null,
        h('td', { class: 'muted' }, i + 1),
        h('td', null, l.description, l.item_sku ? h('span', { class: 'muted small mono' }, '  ' + l.item_sku) : null),
        h('td', { class: 'num' }, fmtQty(l.qty), l.unit && l.unit !== 'unit' ? h('span', { class: 'muted small' }, ' ' + l.unit) : null),
        h('td', { class: 'num' }, fmtMoney(l.unit_price)),
        h('td', { class: 'num' }, fmtMoney(l.amount)))))),
    h('div', { class: 'inv-bottom' },
      h('div', { class: 'inv-notes' }, v.notes ? h('div', { class: 'pre small' }, v.notes) : null, v.location && v.lines.some((l) => l.item_id) ? h('div', { class: 'muted small no-print' }, K.loc + ': ' + v.location) : null),
      h('div', { class: 'totals' }, row('Subtotal', fmtMoney(v.subtotal)), v.discount ? row('Discount', '−' + fmtMoney(v.discount)) : null,
        v.tax_rate ? row(`Tax ${v.tax_rate}%`, fmtMoney(v.tax)) : null, row('Total', fmtMoney(v.total), 'grand'))),
    p.invoice_footer && v.kind === 'sale' ? h('div', { class: 'inv-footer pre small' }, p.invoice_footer) : null);
}

export async function renderPrint(root, id) {
  try {
    const { invoice: v, project: p } = await api.get(P(`/invoices/${id}`));
    document.title = `${v.number || 'Draft'} · ${p.name}`;
    root.append(h('div', { class: 'print-page' },
      h('div', { class: 'print-bar no-print' }, h('button', { class: 'btn primary', onclick: () => window.print() }, icon('print'), 'Print or save as PDF'),
        h('span', { class: 'muted small' }, 'Choose “Save as PDF” as the printer to get a PDF file.')),
      invoiceDoc(v, p)));
  } catch (e) {
    root.append(h('div', { class: 'page' }, h('div', { class: 'notice error' }, icon('alert'), h('span', null, e.message))));
  }
}

function contactDialog(c, kind, done) {
  const v = c || { name: '', kind, phone: '', email: '', address: '', tax_id: '', notes: '' };
  const name = h('input', { value: v.name, required: true, autofocus: true });
  const k = select([['customer', 'Customer'], ['supplier', 'Supplier'], ['both', 'Both']], v.kind);
  const phone = h('input', { value: v.phone }), email = h('input', { value: v.email, type: 'email' }), tax = h('input', { value: v.tax_id });
  const address = h('textarea', { rows: 2 }, v.address), notes = h('textarea', { rows: 2 }, v.notes);
  modal({ title: c ? 'Edit ' + c.name : 'New ' + (kind || 'contact'), wide: true,
    body: h('div', null, h('div', { class: 'grid2' }, field('Name', name), field('Type', k)),
      h('div', { class: 'grid3' }, field('Phone', phone), field('Email', email), field('Tax number', tax)),
      field('Address', address), field('Notes', notes)),
    actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
      const body = { name: name.value, kind: k.value, phone: phone.value, email: email.value, tax_id: tax.value, address: address.value, notes: notes.value };
      try {
        const r = c ? await api.put(P(`/contacts/${c.id}`), body) : await api.post(P('/contacts'), body);
        toast('Saved.'); done({ ...body, id: c ? c.id : r.id });
      } catch (e) { toast(e.message, 'error'); return false; }
    } }] });
}

export async function renderContacts(page) {
  const { contacts } = await api.get(P('/contacts'));
  const canEdit = level('sales.create') !== 'none' || level('purchases.create') !== 'none';
  const redraw = async () => { clear(page); await renderContacts(page); };
  const kindLabel = { customer: 'Customer', supplier: 'Supplier', both: 'Customer & supplier' };
  page.append(
    h('a', { class: 'back', href: L('/invoices'), 'data-link': true }, '← Invoices & bills'),
    h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'Customers & suppliers')),
      canEdit ? h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => contactDialog(null, 'customer', redraw) }, icon('plus'), 'Add')) : null),
    contacts.length === 0 ? emptyState('users', 'No customers or suppliers yet', 'Add them here, or while making an invoice.',
      canEdit ? h('button', { class: 'btn', onclick: () => contactDialog(null, 'customer', redraw) }, icon('plus'), 'Add a customer or supplier') : null) :
      h('div', { class: 'card flush' }, h('table', { class: 'table' },
        h('thead', null, h('tr', null, h('th', null, 'Name'), h('th', null, 'Type'), h('th', { class: 'hide-sm' }, 'Phone'), h('th', { class: 'hide-sm' }, 'Email'), h('th'))),
        h('tbody', null, contacts.map((c) => h('tr', null,
          h('td', { class: 'strong' }, c.name), h('td', null, kindLabel[c.kind]), h('td', { class: 'hide-sm' }, c.phone), h('td', { class: 'hide-sm' }, c.email),
          h('td', { class: 'num' }, canEdit ? h('button', { class: 'btn ghost small', onclick: () => contactDialog(c, c.kind, redraw) }, 'Edit') : null)))))));
}
