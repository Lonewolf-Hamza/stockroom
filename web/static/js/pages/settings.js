import { h, icon, field, toast, confirmDialog } from '../ui.js';
import { api } from '../api.js';
import { state, isFull, isAdmin, reloadProject, refreshProjects, bumpLogo, logoEl, go, P, L } from '../app.js';

// Project settings: name, logo, invoice details. For the project's manager and the Admin.
export async function render(page) {
  if (!isFull()) throw new Error('Only the project manager or the Admin can change project settings.');
  const { project: p } = await api.get(P('/project'));
  const inp = (v, attrs = {}) => h('input', { value: v ?? '', ...attrs });
  const name = inp(p.name, { required: true });
  const currency = inp(p.currency, { maxlength: 3, style: 'text-transform:uppercase' });
  const neg = h('input', { type: 'checkbox', checked: p.allow_negative });
  const address = h('textarea', { rows: 3 }, p.address);
  const phone = inp(p.phone), email = inp(p.email, { type: 'email' }), taxId = inp(p.tax_id);
  const taxRate = inp(p.tax_rate || '', { type: 'number', min: 0, max: 100, step: 'any', placeholder: '0' });
  const footer = h('textarea', { rows: 2, placeholder: 'e.g. Thank you for your business. Payment due within 30 days.' }, p.invoice_footer);

  const save = async (extra = {}) => {
    await api.put(P('/project'), { name: name.value, currency: currency.value, allow_negative: neg.checked, address: address.value, phone: phone.value,
      email: email.value, tax_id: taxId.value, tax_rate: Number(taxRate.value || 0), invoice_footer: footer.value, archived: p.archived, ...extra });
  };

  const logoBox = h('div', { class: 'logo-edit' });
  const drawLogo = () => {
    logoBox.replaceChildren(logoEl(state.project, 64),
      h('div', null,
        h('label', { class: 'btn small' }, icon('image', 14), state.project.has_logo ? 'Change logo' : 'Upload logo',
          h('input', { type: 'file', accept: 'image/png,image/jpeg,image/gif,image/webp', hidden: true, onchange: async (e) => {
            const f = e.target.files[0];
            if (!f) return;
            const fd = new FormData(); fd.append('logo', f);
            try { await api.upload(P('/logo'), fd); bumpLogo(); await reloadProject(); toast('Logo updated.'); go(L('/settings'), { replace: true }); } catch (ex) { toast(ex.message, 'error'); }
          } })),
        state.project.has_logo ? h('button', { class: 'btn ghost small', onclick: async () => {
          try { await api.del(P('/logo')); bumpLogo(); await reloadProject(); toast('Logo removed.'); go(L('/settings'), { replace: true }); } catch (ex) { toast(ex.message, 'error'); }
        } }, 'Remove') : null,
        h('div', { class: 'hint' }, 'PNG or JPG under 1 MB. Shown in the menu and on invoices.')));
  };
  drawLogo();

  page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'Project settings'), h('p', { class: 'muted' }, p.name))));
  page.append(h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    try { await save(); await reloadProject(); await refreshProjects(); toast('Settings saved.'); go(L('/settings'), { replace: true }); } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Project'),
  logoBox,
  h('div', { class: 'grid2' }, field('Project name', name), field('Currency', currency, '3-letter code, e.g. PKR, USD, EUR, AED')),
  h('label', { class: 'check' }, neg, ' Allow stock to go below zero (for businesses that sell before stock is booked in)'),
  h('h2', null, 'On invoices and bills'),
  h('div', { class: 'grid2' }, field('Address', address), h('div', null, field('Phone', phone), field('Email', email))),
  h('div', { class: 'grid2' }, field('Tax / registration number', taxId), field('Default tax rate (%)', taxRate)),
  field('Note at the bottom of invoices', footer),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Save'))));

  if (isAdmin()) {
    page.append(h('div', { class: 'card danger-zone' },
      h('h2', null, p.archived ? 'Restore this project' : 'Archive this project'),
      h('p', { class: 'muted' }, p.archived ? 'Bring it back so its team can use it again.' : 'Hides the project from everyone except you. Nothing is deleted, and you can restore it later.'),
      h('button', { class: 'btn ' + (p.archived ? 'primary' : 'danger'), onclick: async () => {
        if (!p.archived && !(await confirmDialog('Archive this project?', `${p.name} will be hidden from its team until you restore it.`, { ok: 'Archive', danger: true }))) return;
        try { await save({ archived: !p.archived }); await refreshProjects(); toast(p.archived ? 'Project restored.' : 'Project archived.'); go('/projects'); } catch (ex) { toast(ex.message, 'error'); }
      } }, p.archived ? 'Restore project' : 'Archive project')));
  }
}

// My account: change password, and how others connect.
export async function renderAccount(page) {
  const cur = h('input', { type: 'password', required: true, autocomplete: 'current-password' });
  const pw = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  const pw2 = h('input', { type: 'password', required: true, autocomplete: 'new-password' });
  page.append(h('div', { class: 'page-head' }, h('div', null, h('h1', null, 'My account'), h('p', { class: 'muted' }, state.me.name + ' · ' + state.me.username))));
  page.append(h('form', { class: 'card form', onsubmit: async (e) => {
    e.preventDefault();
    if (pw.value !== pw2.value) return toast("The two new passwords don't match.", 'error');
    try {
      await api.post('/api/me/password', { current: cur.value, new: pw.value });
      e.target.reset();
      toast('Password changed. Other devices have been signed out.');
    } catch (ex) { toast(ex.message, 'error'); }
  } },
  h('h2', null, 'Change your password'),
  h('div', { class: 'grid3' }, field('Current password', cur), field('New password', pw, 'At least 8 characters.'), field('Repeat new password', pw2)),
  h('div', { class: 'form-foot' }, h('button', { class: 'btn primary', type: 'submit' }, 'Change password'))));

  page.append(h('div', { class: 'card' },
    h('h2', null, 'Connecting other computers and phones'),
    h('p', null, 'Anyone on the same network can open Stockroom in their browser at:'),
    h('div', { class: 'creds mono' }, location.hostname === 'localhost' || location.hostname === '127.0.0.1'
      ? 'This computer\'s network address (shown in the Stockroom window when it starts), e.g. http://192.168.1.20:8080'
      : location.origin),
    h('p', { class: 'muted small' }, `Stockroom ${state.version}`)));
}
