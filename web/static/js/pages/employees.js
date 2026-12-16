// Employees: people who have the company's equipment but don't sign in to Stockroom.
import { h, clear, icon, field, toast, modal, emptyState, debounce, confirmDialog, focusSearch } from '../ui.js';
import { api } from '../api.js';
import { can, isFull, seesHolders, go, P, L } from '../app.js';

export async function render(page, _p, query, place) {
  if (!seesHolders()) throw new Error("You don't have access to who has the equipment.");
  const manage = isFull() || can('assets.assign');
  const showGone = query.get('removed') === '1';
  const { employees } = await api.get(P('/employees' + (showGone ? '?archived=1' : '')));
  const redraw = () => go(L('/employees' + (showGone ? '?removed=1' : '')), { replace: true });

  const tbody = h('tbody');
  const search = h('input', { type: 'search', placeholder: 'Search name, employee ID, phone, email, department', 'aria-label': 'Search employees' });
  const draw = () => {
    const q = search.value.trim().toLowerCase();
    const qd = q.replace(/\D/g, '');
    const list = employees.filter((e) => !q || [e.name, e.code, e.phone, e.email, e.department].some((x) => x && x.toLowerCase().includes(q))
      || (qd.length >= 4 && (e.phone || '').replace(/\D/g, '').includes(qd)));
    clear(tbody);
    if (!list.length) tbody.append(h('tr', null, h('td', { colspan: 6 }, emptyState('badge', q ? 'Nobody matches' : showGone ? 'No removed employees' : 'No employees yet',
      q ? 'Try a different search.' : showGone ? null : 'Add them here, or while giving someone a laptop or phone (Assign on the asset\'s page).',
      !q && !showGone && manage ? h('button', { class: 'btn', onclick: () => edit(null) }, icon('plus'), 'Add employee') : null))));
    list.forEach((e) => tbody.append(h('tr', { class: 'clickable', onclick: (ev) => { if (!ev.target.closest('a,button')) see(e, ev.currentTarget); } },
      h('td', null, h('div', { class: 'strong' }, e.name), e.code ? h('div', { class: 'muted small mono' }, e.code) : null),
      h('td', { class: 'hide-sm' }, e.department || h('span', { class: 'muted' }, '–')),
      h('td', { class: 'hide-md small' }, e.phone || h('span', { class: 'muted' }, '–')),
      h('td', { class: 'hide-md small' }, e.email ? h('a', { href: 'mailto:' + e.email }, e.email) : h('span', { class: 'muted' }, '–')),
      h('td', { class: 'num' }, e.assets ? h('a', { href: holdingsLink(e), 'data-link': true }, `${e.assets} asset${e.assets === 1 ? '' : 's'}`) : h('span', { class: 'muted' }, 'nothing')),
      h('td', { class: 'num' }, manage ? h('button', { class: 'btn ghost small', onclick: () => edit(e) }, 'Edit') : null))));
  };
  search.addEventListener('input', debounce(draw, 100));

  let opening = false;
  async function see(e, row) {
    if (opening) return;
    opening = true;
    row?.classList.add('opening'); // shows the tap worked while their equipment loads
    let r;
    try { r = await api.get(P(`/items?kind=asset&limit=200&employee=${e.id}`)); }
    catch (ex) { toast(ex.message, 'error'); return; }
    finally { opening = false; row?.classList.remove('opening'); }
    const m = modal({ title: e.name, wide: true,
      body: h('div', null,
        h('dl', { class: 'details' },
          [['Employee ID', e.code], ['Department', e.department], ['Phone', e.phone], ['Email', e.email], ['Notes', e.notes]]
            .filter(([, v]) => v).map(([k, v]) => [h('dt', null, k), h('dd', null, v)])),
        h('h3', null, r.items.length ? `Has ${r.items.length} asset${r.items.length === 1 ? '' : 's'}` : 'Has nothing at the moment'),
        r.items.length ? h('table', { class: 'table' }, h('tbody', null, r.items.map((x) => h('tr', null,
          h('td', null, h('a', { href: L(`/items/${x.id}`), 'data-link': true, onclick: () => m.close() }, x.name),
            h('div', { class: 'muted small mono' }, [x.sku, x.serial ? 'S/N ' + x.serial : null].filter(Boolean).join(' · '))),
          h('td', { class: 'small' }, x.category || ''),
          h('td', { class: 'small hide-sm' }, x.location || ''))))) : null),
      actions: [manage ? { label: 'Edit', onClick: () => { setTimeout(() => edit(e), 0); } } : null, { label: 'Close', kind: 'primary', submit: true }].filter(Boolean) });
  }

  function edit(e) {
    const inp = (v, a = {}) => h('input', { value: v || '', ...a });
    const name = inp(e?.name, { required: true, maxlength: 200, autofocus: true });
    const code = inp(e?.code, { maxlength: 100, class: 'mono', placeholder: 'Optional' });
    const dept = inp(e?.department, { maxlength: 200, placeholder: 'e.g. HR, Accounts' });
    const phone = inp(e?.phone, { type: 'tel', maxlength: 100 });
    const email = inp(e?.email, { type: 'email', maxlength: 200 });
    const notes = h('textarea', { rows: 2 }, e?.notes || '');
    const body = (archived) => ({ name: name.value, code: code.value, department: dept.value, phone: phone.value, email: email.value, notes: notes.value, archived });
    modal({ title: e ? 'Edit ' + e.name : 'Add an employee', wide: true,
      body: h('div', null,
        h('p', { class: 'muted small' }, 'Employees don\'t sign in to Stockroom. To let someone sign in, add them under Team & access instead.'),
        h('div', { class: 'grid3' }, field('Name', name), field('Employee ID', code), field('Department', dept)),
        h('div', { class: 'grid2' }, field('Phone', phone), field('Email', email)),
        field('Notes', notes)),
      actions: [
        e && !e.archived ? { label: 'Remove', kind: 'ghost danger-text', onClick: async () => {
          if (!(await confirmDialog('Remove this employee?', `${e.name} will be taken off the list. Their history stays, and you can bring them back.`, { ok: 'Remove', danger: true }))) return false;
          try { await api.put(P(`/employees/${e.id}`), body(true)); toast('Removed.'); redraw(); } catch (ex) { toast(ex.message, 'error'); return false; }
        } } : null,
        e?.archived ? { label: 'Bring back', onClick: async () => {
          try { await api.put(P(`/employees/${e.id}`), body(false)); toast('Back on the list.'); redraw(); } catch (ex) { toast(ex.message, 'error'); return false; }
        } } : null,
        { label: 'Cancel' },
        { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
          try {
            if (e) await api.put(P(`/employees/${e.id}`), body(!!e.archived)); else await api.post(P('/employees'), body(false));
            toast(e ? 'Saved.' : 'Employee added.');
            redraw();
          } catch (ex) { toast(ex.message, 'error'); return false; }
        } }].filter(Boolean) });
  }

  const total = employees.reduce((n, e) => n + e.assets, 0);
  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, showGone ? 'Removed employees' : 'Employees'),
        h('p', { class: 'muted' }, showGone ? 'People taken off the list. Open one to bring them back.'
          : `People who have the company's equipment. ${employees.length} employee${employees.length === 1 ? '' : 's'} with ${total} asset${total === 1 ? '' : 's'} between them.`)),
      h('div', { class: 'actions' },
        h('a', { class: 'btn ghost', href: L('/employees' + (showGone ? '' : '?removed=1')), 'data-link': true }, showGone ? '← Employees' : 'Removed'),
        manage && !showGone ? h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add employee') : null)),
    h('div', { class: 'toolbar' }, h('div', { class: 'search' }, icon('search', 16), search)),
    h('div', { class: 'card flush' }, h('div', { class: 'scroll-x' }, h('table', { class: 'table' },
      h('thead', null, h('tr', null, h('th', null, 'Name'), h('th', { class: 'hide-sm' }, 'Department'), h('th', { class: 'hide-md' }, 'Phone'), h('th', { class: 'hide-md' }, 'Email'), h('th', { class: 'num' }, 'Has'), h('th'))),
      tbody))));
  draw();
  if (!place) focusSearch(search);
}

const holdingsLink = (e) => L(`/items?employee=${e.id}&name=${encodeURIComponent(e.name)}`);
