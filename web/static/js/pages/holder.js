// "Who has it?": pick an employee or a team member, add a new employee there and then, or type a name.
// When someone is picked it shows what else they already have.
import { h, clear, field, fieldError } from '../ui.js';
import { api } from '../api.js';
import { state, P, L, seesHolders } from '../app.js';

export async function loadEmployees() {
  if (!seesHolders()) return [];
  try { return (await api.get(P('/employees'))).employees; } catch { return []; }
}

export function employeeLabel(e) {
  return [e.name, e.code, e.department].filter(Boolean).join(' · ');
}

// holderPicker(item, employees, { onChange }) → { el, value(), check(), chosen() }
export function holderPicker(it, employees, { onChange } = {}) {
  const people = state.meta.people;
  const initial = it.employee_id ? 'e:' + it.employee_id : it.assigned_user_id ? 'u:' + it.assigned_user_id : it.assigned_to ? 'other' : '';
  const sel = h('select', { 'aria-label': 'Who has it' });
  const filter = h('input', { type: 'search', placeholder: 'Find by name, employee ID, phone or email', 'aria-label': 'Find a person', autocomplete: 'off' });

  function fill() {
    const q = filter.value.trim().toLowerCase();
    const qd = q.replace(/\D/g, '');
    const hit = (...xs) => !q || xs.some((x) => x && String(x).toLowerCase().includes(q)) || (qd.length >= 4 && xs.some((x) => x && String(x).replace(/\D/g, '').includes(qd)));
    const keep = sel.value || initial;
    clear(sel).append(
      h('option', { value: '' }, '– Nobody: it\'s in stock –'),
      h('option', { value: 'new' }, '+ Add a new employee…'),
      employees.length ? h('optgroup', { label: 'Employees' }, employees.filter((e) => hit(e.name, e.code, e.phone, e.email, e.department))
        .map((e) => h('option', { value: 'e:' + e.id }, employeeLabel(e)))) : null,
      people.length ? h('optgroup', { label: 'Team members (sign in to Stockroom)' }, people.filter((p) => hit(p.name))
        .map((p) => h('option', { value: 'u:' + p.id }, p.name))) : null,
      h('option', { value: 'other' }, 'Someone else: just type a name'));
    sel.value = keep;
    if (sel.value !== keep) {
      // The filter hid the current choice: pick the first match instead.
      const first = sel.querySelector('optgroup option');
      sel.value = first ? first.value : '';
    }
  }

  // A new employee: asked once, then they're on the list.
  const nName = h('input', { maxlength: 200, placeholder: 'Full name', autocomplete: 'off' });
  const nCode = h('input', { maxlength: 100, placeholder: 'Optional', class: 'mono', autocomplete: 'off' });
  const nPhone = h('input', { type: 'tel', maxlength: 100, placeholder: 'e.g. 0300 1234567', autocomplete: 'off' });
  const nEmail = h('input', { type: 'email', maxlength: 200, placeholder: 'name@company.com', autocomplete: 'off' });
  const nDept = h('input', { maxlength: 200, placeholder: 'e.g. HR, Accounts', autocomplete: 'off' });
  const newBox = h('fieldset', { class: 'new-employee', hidden: true }, h('legend', null, 'New employee'),
    h('p', { class: 'muted small' }, 'They don\'t need to sign in to Stockroom. Enter them once; next time just pick them from the list.'),
    h('div', { class: 'grid3' }, field('Name', nName), field('Employee ID', nCode), field('Department', nDept)),
    h('div', { class: 'grid2' }, field('Phone', nPhone), field('Email', nEmail)));
  const other = h('input', { value: it.employee_id || it.assigned_user_id ? '' : it.assigned_to || '', placeholder: 'Name, desk or department', hidden: true, 'aria-label': 'Name' });
  const has = h('div', { class: 'holder-has', hidden: true });
  let seq = 0;

  async function showHas() {
    const v = sel.value;
    const my = ++seq;
    clear(has);
    has.hidden = !/^[eu]:/.test(v);
    if (has.hidden) return;
    const [kind, id] = v.split(':');
    const e = kind === 'e' ? employees.find((x) => String(x.id) === id) : null;
    const who = e ? e.name : people.find((p) => String(p.id) === id)?.name || '';
    if (e && (e.phone || e.email)) has.append(h('div', { class: 'small muted' }, [e.phone, e.email].filter(Boolean).join(' · ')));
    const r = await api.get(P(`/items?kind=asset&limit=50&${kind === 'e' ? 'employee' : 'user'}=${id}`)).catch(() => ({ items: [] }));
    if (my !== seq) return;
    const others = r.items.filter((x) => x.id !== it.id);
    has.append(others.length
      ? h('div', null, h('div', { class: 'strong small' }, `${who} already has ${others.length}:`),
        h('ul', { class: 'has-list' }, others.map((x) => h('li', null,
          h('a', { href: L(`/items/${x.id}`), target: '_blank' }, x.name),
          h('span', { class: 'muted small' }, ' ' + [x.category, x.serial ? 'S/N ' + x.serial : x.sku].filter(Boolean).join(' · '))))))
      : h('div', { class: 'small muted' }, `${who} doesn't have anything else yet.`));
  }

  function draw(first = false) {
    newBox.hidden = sel.value !== 'new';
    other.hidden = sel.value !== 'other';
    showHas();
    if (first) return;
    if (!newBox.hidden) setTimeout(() => nName.focus(), 0);
    if (!other.hidden) setTimeout(() => other.focus(), 0);
    onChange?.(chosen());
  }
  // chosen: whether it goes to someone (true) or back in stock (false).
  const chosen = () => (sel.value === 'other' ? !!other.value.trim() : sel.value !== '');

  sel.addEventListener('change', () => draw());
  filter.addEventListener('input', () => { fill(); draw(); });
  other.addEventListener('input', () => onChange?.(chosen()));
  fill();
  sel.value = initial;
  draw(true);

  return {
    el: h('div', { class: 'holder' },
      h('div', { class: 'field' }, h('label', null, 'Who has it?'),
        employees.length + people.length > 8 ? filter : null, sel, other),
      newBox, has),
    chosen,
    // check: false (and says why) when something's missing.
    check() {
      if (sel.value === 'new' && !nName.value.trim()) { fieldError(nName, "Enter the new employee's name."); nName.focus(); return false; }
      return true;
    },
    value() {
      const v = sel.value;
      if (v === 'new') return { new_employee: { name: nName.value, code: nCode.value, phone: nPhone.value, email: nEmail.value, department: nDept.value } };
      if (v.startsWith('e:')) return { employee_id: Number(v.slice(2)), assigned_user_id: 0, assigned_to: '' };
      if (v.startsWith('u:')) return { assigned_user_id: Number(v.slice(2)), employee_id: 0, assigned_to: '' };
      if (v === 'other') return { assigned_to: other.value.trim(), assigned_user_id: 0, employee_id: 0 };
      return { assigned_to: '', assigned_user_id: 0, employee_id: 0 };
    },
  };
}
