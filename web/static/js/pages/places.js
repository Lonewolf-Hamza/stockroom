// Locations and categories (with custom fields).
import { h, clear, icon, field, select, fmtQty, toast, modal, emptyState, confirmDialog, badge } from '../ui.js';
import { api } from '../api.js';
import { can, refreshMeta } from '../app.js';

export async function renderLocations(page) {
  const { locations } = await api.get('/api/locations');
  const manage = can('setup.manage');

  function edit(loc) {
    const name = h('input', { value: loc?.name || '', required: true, autofocus: true });
    const desc = h('input', { value: loc?.description || '', placeholder: 'e.g. Back room, shelf A–D' });
    const archived = h('input', { type: 'checkbox', checked: loc?.archived });
    modal({ title: loc ? 'Edit location' : 'Add a location',
      body: h('div', null, field('Name', name), field('Description', desc),
        loc ? h('label', { class: 'check' }, archived, ' No longer in use (hide it from stock forms)') : null),
      actions: [{ label: 'Cancel' }, { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
        try {
          const body = { name: name.value, description: desc.value, archived: archived.checked };
          if (loc) await api.put(`/api/locations/${loc.id}`, body); else await api.post('/api/locations', body);
          toast('Location saved.');
          await refreshMeta();
          clear(page); await renderLocations(page);
        } catch (e) { toast(e.message, 'error'); return false; }
      } }] });
  }

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Locations'), h('p', { class: 'muted' }, 'Everywhere you keep stock: warehouses, shops, rooms, shelves, vans.')),
      manage ? h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add location')) : null),
    locations.length === 0 ? emptyState('pin', 'No locations yet', null) :
      h('div', { class: 'tiles' }, locations.map((l) => h('div', { class: 'tile' + (l.archived ? ' dim' : '') },
        h('div', { class: 'tile-head' }, h('h3', null, l.name), l.archived ? badge('Not in use', 'gray') : null,
          manage ? h('button', { class: 'icon-btn', 'aria-label': 'Edit ' + l.name, onclick: () => edit(l) }, icon('edit', 16)) : null),
        l.description ? h('p', { class: 'muted small' }, l.description) : null,
        h('div', { class: 'tile-stats' },
          h('a', { href: `/items?location=${l.id}`, 'data-link': true }, h('b', null, fmtQty(l.items)), ' items'),
          h('span', null, h('b', null, fmtQty(l.units)), ' units'))))));
}

const TYPES = [['text', 'Text'], ['number', 'Number'], ['date', 'Date'], ['choice', 'Pick from a list']];

export async function renderCategories(page) {
  if (!can('setup.manage')) throw new Error("You don't have permission to manage categories.");
  const { categories } = await api.get('/api/categories');

  function edit(cat) {
    const name = h('input', { value: cat?.name || '', required: true, autofocus: true });
    const rows = h('div', { class: 'field-rows' });
    const addRow = (f = { label: '', type: 'text', choices: [] }) => {
      const label = h('input', { value: f.label, placeholder: 'e.g. Size, Colour, Expiry date, Serial number' });
      const type = select(TYPES, f.type);
      const choices = h('input', { value: (f.choices || []).join(', '), placeholder: 'Small, Medium, Large', hidden: f.type !== 'choice' });
      type.addEventListener('change', () => { choices.hidden = type.value !== 'choice'; });
      const row = h('div', { class: 'field-row' }, label, type, choices,
        h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Remove field', onclick: () => row.remove() }, icon('x', 16)));
      row._get = () => ({ key: f.key, label: label.value.trim(), type: type.value, choices: choices.value.split(',').map((s) => s.trim()).filter(Boolean) });
      rows.append(row);
    };
    (cat?.fields || []).forEach(addRow);
    modal({ title: cat ? 'Edit category' : 'Add a category', wide: true,
      body: h('div', null, field('Name', name),
        h('h3', null, 'Custom fields'),
        h('p', { class: 'muted small' }, 'Extra details for items in this category. A clothes shop might add Size and Colour; a pharmacy, Batch and Expiry date.'),
        rows,
        h('button', { type: 'button', class: 'btn small', onclick: () => addRow() }, icon('plus', 14), 'Add field')),
      actions: [
        cat ? { label: 'Delete', kind: 'ghost danger-text', onClick: async () => {
          if (!(await confirmDialog('Delete this category?', `Items in ${cat.name} are kept, just without a category.`, { ok: 'Delete', danger: true }))) return false;
          await api.del(`/api/categories/${cat.id}`); toast('Category deleted.'); await refreshMeta(); clear(page); await renderCategories(page);
        } } : null,
        { label: 'Cancel' },
        { label: 'Save', kind: 'primary', submit: true, onClick: async () => {
          const fields = [...rows.children].map((r) => r._get()).filter((f) => f.label);
          try {
            const body = { name: name.value, fields };
            if (cat) await api.put(`/api/categories/${cat.id}`, body); else await api.post('/api/categories', body);
            toast('Category saved.');
            await refreshMeta();
            clear(page); await renderCategories(page);
          } catch (e) { toast(e.message, 'error'); return false; }
        } }].filter(Boolean) });
  }

  page.append(
    h('div', { class: 'page-head' },
      h('div', null, h('h1', null, 'Categories & fields'), h('p', { class: 'muted' }, 'Group your items, and add the extra details your business tracks.')),
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: () => edit(null) }, icon('plus'), 'Add category'))),
    categories.length === 0 ? emptyState('tag', 'No categories yet', 'Categories are optional. They help you filter items and add custom fields.') :
      h('div', { class: 'card flush' }, h('table', { class: 'table' },
        h('thead', null, h('tr', null, h('th', null, 'Category'), h('th', null, 'Custom fields'), h('th', { class: 'num' }, 'Items'), h('th'))),
        h('tbody', null, categories.map((c) => h('tr', null,
          h('td', { class: 'strong' }, c.name),
          h('td', null, c.fields.length ? c.fields.map((f) => badge(f.label)) : h('span', { class: 'muted' }, '–')),
          h('td', { class: 'num' }, h('a', { href: `/items?category=${c.id}`, 'data-link': true }, fmtQty(c.items))),
          h('td', { class: 'num' }, h('button', { class: 'btn ghost small', onclick: () => edit(c) }, 'Edit'))))))));
}
