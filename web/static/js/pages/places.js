// Sites (with departments inside them) and categories (with their own fields).
import { h, clear, icon, field, select, fmtQty, toast, modal, emptyState, confirmDialog, badge } from '../ui.js';
import { api } from '../api.js';
import { can, refreshMeta, P, L, kindLabel, KINDS, KIND_HELP } from '../app.js';

const KIND_BADGE = { asset: 'blue', stock: '', consumable: 'warn' };

export async function renderLocations(page) {
  const { locations } = await api.get(P('/locations'));
  const manage = can('setup.manage');
  const sites = locations.filter((l) => !l.parent_id || !locations.some((p) => p.id === l.parent_id));
  const depts = (id) => locations.filter((l) => l.parent_id === id);
  const redraw = async () => { await refreshMeta(); clear(page); await renderLocations(page); };

  function edit(loc, parent) {
    const name = h('input', { value: loc?.name || '', required: true, autofocus: true });
    const desc = h('input', { value: loc?.description || '', placeholder: parent || loc?.parent_id ? 'e.g. 2nd floor, room 204' : 'e.g. Address or short note' });
    const archived = h('input', { type: 'checkbox', checked: loc?.archived });
    const parentId = loc ? loc.parent_id : parent?.id;
    const kind = parentId ? 'department' : 'site';
    modal({ title: (loc ? 'Edit ' : 'Add a ') + kind + (parent ? ` in ${parent.name}` : ''),
      body: h('div', null, field('Name', name), field('Description', desc),
        loc ? h('label', { class: 'check' }, archived, ' No longer in use (hide it from forms)') : null),
      actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
        try {
          const body = { name: name.value, description: desc.value, archived: archived.checked, parent_id: parentId || null };
          if (loc) await api.put(P(`/locations/${loc.id}`), body); else await api.post(P('/locations'), body);
          toast('Saved.');
          await redraw();
        } catch (e) { toast(e.message, 'error'); return false; }
      } }] });
  }

  const counts = (l) => h('div', { class: 'tile-stats' },
    h('a', { href: L(`/items?location=${l.id}`), 'data-link': true }, h('b', null, fmtQty(l.items)), ' items'),
    h('span', null, h('b', null, fmtQty(l.units)), ' units'));

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Sites & locations'), h('p', { class: 'muted' }, 'Sites are offices, branches or warehouses. Inside each you can add departments, rooms or shelves.')),
      manage ? h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add site')) : null),
    sites.length === 0 ? emptyState('pin', 'No sites yet', manage ? 'Add the office, branch or warehouse where you keep things.' : null,
      manage ? h('button', { class: 'btn', onclick: () => edit(null) }, icon('plus'), 'Add site') : null) :
      h('div', { class: 'tiles' }, sites.map((s) => h('div', { class: 'tile' + (s.archived ? ' dim' : '') },
        h('div', { class: 'tile-head' }, h('h3', null, s.name), s.archived ? badge('Not in use', 'gray') : null,
          manage ? h('button', { class: 'icon-btn', 'aria-label': 'Edit ' + s.name, onclick: () => edit(s) }, icon('edit', 16)) : null),
        s.description ? h('p', { class: 'muted small' }, s.description) : null,
        counts(s),
        depts(s.id).length ? h('ul', { class: 'dept-list' }, depts(s.id).map((d) => h('li', { class: d.archived ? 'dim' : '' },
          h('a', { href: L(`/items?location=${d.id}`), 'data-link': true }, d.name),
          h('span', { class: 'muted small' }, fmtQty(d.items)),
          manage ? h('button', { class: 'icon-btn sm', 'aria-label': 'Edit ' + d.name, onclick: () => edit(d) }, icon('edit', 14)) : null))) : null,
        manage && !s.archived ? h('button', { class: 'btn ghost small', onclick: () => edit(null, s) }, icon('plus', 14), 'Add department') : null))));
}

const TYPES = [['text', 'Text'], ['number', 'Number'], ['date', 'Date'], ['choice', 'Pick from a list']];

export async function renderCategories(page) {
  if (!can('setup.manage')) throw new Error("You don't have permission to manage categories.");
  const { categories } = await api.get(P('/categories'));
  const redraw = async () => { await refreshMeta(); clear(page); await renderCategories(page); };

  function edit(cat) {
    const name = h('input', { value: cat?.name || '', required: true, autofocus: true });
    // With items in it, an asset category stays one; a counted one can switch between the counted kinds.
    const locked = cat && cat.items > 0;
    const choices = KINDS.filter((k) => !locked || (k === 'asset') === (cat.kind === 'asset'));
    const kind = select(choices.map((k) => [k, `${kindLabel(k)}: ${KIND_HELP[k]}`]), cat?.kind || 'asset', { disabled: choices.length === 1 });
    const rows = h('div', { class: 'field-rows' });
    const addRow = (f = { label: '', type: 'text', choices: [] }) => {
      const label = h('input', { value: f.label, placeholder: 'e.g. RAM, IP Address, Expiry date', 'aria-label': 'Field name' });
      const type = select(TYPES, f.type, { 'aria-label': 'Field type' });
      const choices = h('input', { value: (f.choices || []).join(', '), placeholder: 'Small, Medium, Large', hidden: f.type !== 'choice', 'aria-label': 'Choices' });
      type.addEventListener('change', () => { choices.hidden = type.value !== 'choice'; });
      const row = h('div', { class: 'field-row' }, label, type, choices,
        h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Remove field', onclick: () => row.remove() }, icon('x', 16)));
      row._get = () => ({ key: f.key, label: label.value.trim(), type: type.value, choices: choices.value.split(',').map((s) => s.trim()).filter(Boolean) });
      rows.append(row);
    };
    (cat?.fields || []).forEach(addRow);
    modal({ title: cat ? 'Edit category' : 'Add a category', wide: true,
      body: h('div', null, field('Name', name, 'e.g. Laptops, Switches, Printer toner'),
        field('What kind?', kind, locked ? (cat.kind === 'asset' ? "Can't be changed once the category has items." : `Can switch between ${kindLabel('stock')} and ${kindLabel('consumable')}, not to ${kindLabel('asset')}, once it has items.`) : null),
        h('h3', null, 'Extra fields'),
        h('p', { class: 'muted small' }, 'Details you track for this category only: Processor and RAM for laptops, Ports and IP address for switches.'),
        rows,
        h('button', { type: 'button', class: 'btn small', onclick: () => addRow() }, icon('plus', 14), 'Add field')),
      actions: [
        cat ? { label: 'Delete', kind: 'ghost danger-text', onClick: async () => {
          if (!(await confirmDialog('Delete this category?', `${cat.name} will be removed. This only works when it has no items.`, { ok: 'Delete', danger: true }))) return false;
          try { await api.del(P(`/categories/${cat.id}`)); toast('Category deleted.'); await redraw(); } catch (e) { toast(e.message, 'error'); return false; }
        } } : null,
        { label: 'Cancel' },
        { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
          const fields = [...rows.children].map((r) => r._get()).filter((f) => f.label);
          try {
            const body = { name: name.value, kind: kind.value, fields };
            if (cat) await api.put(P(`/categories/${cat.id}`), body); else await api.post(P('/categories'), body);
            toast('Category saved.');
            await redraw();
          } catch (e) { toast(e.message, 'error'); return false; }
        } }].filter(Boolean) });
  }

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Categories & fields'), h('p', { class: 'muted' }, `Each category is one kind: ${kindLabel('asset')}, ${kindLabel('stock')} or ${kindLabel('consumable')}. Add the details you track for each.`)),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add category'))),
    categories.length === 0 ? emptyState('tag', 'No categories yet', 'Importing an Excel workbook creates one category per sheet.',
      h('button', { class: 'btn', onclick: () => edit(null) }, icon('plus'), 'Add category')) :
      h('div', { class: 'card flush' }, h('table', { class: 'table' },
        h('thead', null, h('tr', null, h('th', null, 'Category'), h('th', null, 'Kind'), h('th', { class: 'hide-sm' }, 'Extra fields'), h('th', { class: 'num' }, 'Items'), h('th'))),
        h('tbody', null, categories.map((c) => h('tr', null,
          h('td', { class: 'strong' }, c.name),
          h('td', null, badge(kindLabel(c.kind), KIND_BADGE[c.kind] || '')),
          h('td', { class: 'hide-sm' }, c.fields.length ? h('div', { class: 'badges' }, c.fields.map((f) => badge(f.label))) : h('span', { class: 'muted' }, '–')),
          h('td', { class: 'num' }, h('a', { href: L(`/items?category=${c.id}`), 'data-link': true }, fmtQty(c.items))),
          h('td', { class: 'num' }, h('button', { class: 'btn ghost small', onclick: () => edit(c) }, 'Edit'))))))));
}
